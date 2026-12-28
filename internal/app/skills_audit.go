package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// AuditStatus represents the content security audit verdict for a skill.
// Source trust (user authorizing a skill/source for sync) is strictly separate
// from content security audit (verifying the upstream skill revision is safe).
type AuditStatus string

const (
	AuditSafe        AuditStatus = "safe"
	AuditWarn        AuditStatus = "warn"
	AuditFlagged     AuditStatus = "flagged"
	AuditUnverified  AuditStatus = "unverified"
	AuditUnavailable AuditStatus = "unavailable"
)

type partnerAudit struct {
	Risk       string   `json:"risk"`
	Alerts     *int     `json:"alerts,omitempty"`
	Score      float64  `json:"score"`
	AnalyzedAt string   `json:"analyzedAt"`
	Provider   string   `json:"provider"`
	Status     string   `json:"status"`
	Summary    string   `json:"summary"`
	RiskLevel  string   `json:"riskLevel"`
	Categories []string `json:"categories"`
}

// AuditFinding describes a single security finding from an audit provider.
type AuditFinding struct {
	Provider   string   `json:"provider"`
	Status     string   `json:"status"`
	Severity   string   `json:"severity"`
	Summary    string   `json:"summary"`
	Categories []string `json:"categories,omitempty"`
	ReviewURL  string   `json:"reviewUrl,omitempty"`
}

// SkillAuditResult summarizes the security audit gate decision for one skill.
type SkillAuditResult struct {
	Status    AuditStatus    `json:"status"`
	Source    string         `json:"source,omitempty"`
	Slug      string         `json:"slug,omitempty"`
	ReviewURL string         `json:"reviewUrl,omitempty"`
	Reason    string         `json:"reason,omitempty"`
	Findings  []AuditFinding `json:"findings,omitempty"`
}

var (
	skillsAuditSummaryURL = "https://www.skills.sh/tele/audit"
	skillsAuditDetailURL  = "https://skills.sh/api/v1/skills/audit"
	skillsGitHubAPIBase   = "https://api.github.com"
	skillsAuditClient     = &http.Client{
		Timeout: 8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
)

type auditProviderMeta struct {
	key   string
	label string
	slug  string
}

var auditProviders = []auditProviderMeta{
	{key: "ath", label: "Gen Agent Trust Hub", slug: "agent-trust-hub"},
	{key: "socket", label: "Socket", slug: "socket"},
	{key: "snyk", label: "Snyk", slug: "snyk"},
}

func isBlockingPartnerAudit(a partnerAudit) bool {
	risk := strings.ToLower(strings.TrimSpace(a.Risk))
	riskLevel := strings.ToLower(strings.TrimSpace(a.RiskLevel))
	status := strings.ToLower(strings.TrimSpace(a.Status))
	if status == "fail" || (a.Alerts != nil && *a.Alerts > 0) {
		return true
	}
	return risk == "high" || risk == "critical" || riskLevel == "high" || riskLevel == "critical"
}

func isWarningPartnerAudit(a partnerAudit) bool {
	if isBlockingPartnerAudit(a) {
		return false
	}
	risk := strings.ToLower(strings.TrimSpace(a.Risk))
	riskLevel := strings.ToLower(strings.TrimSpace(a.RiskLevel))
	status := strings.ToLower(strings.TrimSpace(a.Status))
	return status == "warn" || risk == "medium" || riskLevel == "medium"
}

func isFlaggedPartnerAudit(a partnerAudit) bool {
	return isBlockingPartnerAudit(a) || isWarningPartnerAudit(a)
}

func isCompletedSafePartnerAudit(providerKey string, a partnerAudit) bool {
	if isFlaggedPartnerAudit(a) {
		return false
	}
	status := strings.ToLower(strings.TrimSpace(a.Status))
	if status != "" && status != "pass" && status != "safe" && status != "ok" && status != "clean" {
		return false
	}
	risk := strings.ToLower(strings.TrimSpace(a.Risk))
	if risk == "safe" || risk == "low" {
		return true
	}
	if providerKey == "socket" && a.Alerts != nil && *a.Alerts == 0 && risk == "" {
		return true
	}
	return false
}

func skillAuditReviewURL(source, slug string) string {
	parts := strings.Split(source, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return "https://skills.sh/" + strings.Join(parts, "/") + "/" + url.PathEscape(slug)
}

func fetchJSON(ctx context.Context, rawURL, auth string, dst any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", rawURL, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "aprefs/"+Version)
	if auth != "" {
		req.Header.Set("Authorization", "Bearer "+auth)
	}
	resp, err := skillsAuditClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20+1))
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if len(data) > 1<<20 {
		return resp.StatusCode, fmt.Errorf("response exceeds 1 MiB")
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return resp.StatusCode, err
	}
	return resp.StatusCode, nil
}

// isPublicGitHubRepo returns (isPublic, verified).
// When verified is false, the caller must fail closed (AuditUnverified).
func isPublicGitHubRepo(ctx context.Context, ownerRepo string) (bool, bool) {
	if !repoName.MatchString(ownerRepo) {
		return false, false
	}
	auth := token(ctx)
	var meta struct {
		Private *bool `json:"private"`
	}
	status, err := fetchJSON(ctx, skillsGitHubAPIBase+"/repos/"+ownerRepo, auth, &meta)
	if err != nil || status != http.StatusOK || meta.Private == nil {
		return false, false
	}
	return !*meta.Private, true
}

// auditSkill performs a fail-closed content security audit via skills.sh before
// any automated install or update. It never allows --yes to bypass flagged audits.
func auditSkill(ctx context.Context, sourceType, source, slug string) SkillAuditResult {
	res := SkillAuditResult{
		Source: source,
		Slug:   slug,
	}
	if sourceType != "github" || !repoName.MatchString(source) {
		res.Status = AuditUnavailable
		res.Reason = "source is not a public GitHub repository indexed by skills.sh"
		return res
	}
	res.ReviewURL = skillAuditReviewURL(source, slug)

	isPublic, verified := isPublicGitHubRepo(ctx, source)
	if !verified {
		res.Status = AuditUnverified
		res.Reason = "unable to verify repository visibility for security audit"
		return res
	}
	if !isPublic {
		res.Status = AuditUnavailable
		res.Reason = "private GitHub repository is not indexed by skills.sh"
		return res
	}

	q := url.Values{}
	q.Set("source", source)
	q.Set("skills", slug)
	var summaryResp map[string]map[string]partnerAudit
	if _, err := fetchJSON(ctx, skillsAuditSummaryURL+"?"+q.Encode(), "", &summaryResp); err != nil {
		res.Status = AuditUnverified
		res.Reason = "skills.sh security audit service unavailable"
		return res
	}

	skillData := summaryResp[slug]
	if len(skillData) == 0 {
		res.Status = AuditUnverified
		res.Reason = "no security audit record available on skills.sh"
		return res
	}

	summaryBlocking := false
	hasFlaggedSummary := false
	for _, pm := range auditProviders {
		if a, ok := skillData[pm.key]; ok && isFlaggedPartnerAudit(a) {
			hasFlaggedSummary = true
			if isBlockingPartnerAudit(a) {
				summaryBlocking = true
			}
		}
	}
	if !hasFlaggedSummary {
		// Require at least one explicit completed safe/low provider verdict.
		hasKnown := false
		for _, pm := range auditProviders {
			if a, ok := skillData[pm.key]; ok && isCompletedSafePartnerAudit(pm.key, a) {
				hasKnown = true
				break
			}
		}
		if !hasKnown {
			res.Status = AuditUnverified
			res.Reason = "security audit result is incomplete or unknown"
			return res
		}
		res.Status = AuditSafe
		return res
	}

	// Best-effort detail fetch to enrich findings with human-readable summaries.
	// Detail enrichment can upgrade severity/findings, never downgrade a blocking summary verdict.
	var detailResp struct {
		Audits []struct {
			Slug       string   `json:"slug"`
			Provider   string   `json:"provider"`
			Status     string   `json:"status"`
			Summary    string   `json:"summary"`
			RiskLevel  string   `json:"riskLevel"`
			Categories []string `json:"categories"`
		} `json:"audits"`
	}
	detailURL := skillsAuditDetailURL + "/" + url.PathEscape(source) + "/" + url.PathEscape(slug)
	if _, err := fetchJSON(ctx, detailURL, "", &detailResp); err == nil {
		for _, det := range detailResp.Audits {
			for _, pm := range auditProviders {
				if pm.slug == det.Slug {
					a := skillData[pm.key]
					wasBlocking := isBlockingPartnerAudit(a)
					if det.Provider != "" {
						a.Provider = det.Provider
					}
					if det.Summary != "" {
						a.Summary = det.Summary
					}
					if len(det.Categories) > 0 {
						a.Categories = det.Categories
					}
					if !wasBlocking {
						if det.Status != "" {
							a.Status = det.Status
						}
						if det.RiskLevel != "" {
							a.RiskLevel = det.RiskLevel
						}
					} else {
						// Preserve blocking summary verdict; only allow detail to keep or escalate it.
						cand := a
						if det.Status != "" {
							cand.Status = det.Status
						}
						if det.RiskLevel != "" {
							cand.RiskLevel = det.RiskLevel
						}
						if isBlockingPartnerAudit(cand) {
							a = cand
						}
					}
					skillData[pm.key] = a
				}
			}
		}
	}

	// Reclassify all providers after merging details so newly elevated findings are included.
	hasBlocking := summaryBlocking
	for _, pm := range auditProviders {
		a, ok := skillData[pm.key]
		if !ok || !isFlaggedPartnerAudit(a) {
			continue
		}
		if isBlockingPartnerAudit(a) {
			hasBlocking = true
		}
		provider := a.Provider
		if provider == "" {
			provider = pm.label
		}
		severity := strings.ToLower(strings.TrimSpace(a.RiskLevel))
		if strings.EqualFold(a.Risk, "critical") {
			severity = "critical"
		} else if severity == "" {
			severity = strings.ToLower(strings.TrimSpace(a.Risk))
		}
		if severity == "" {
			severity = "flagged"
		}
		status := strings.ToLower(strings.TrimSpace(a.Status))
		if status == "" {
			status = "warn"
		}
		summary := strings.TrimSpace(a.Summary)
		if summary == "" {
			if a.Alerts != nil && *a.Alerts > 0 {
				summary = fmt.Sprintf("%d security alert(s) reported", *a.Alerts)
			} else {
				summary = fmt.Sprintf("%s risk reported", severity)
			}
		}
		res.Findings = append(res.Findings, AuditFinding{
			Provider:   provider,
			Status:     status,
			Severity:   severity,
			Summary:    summary,
			Categories: a.Categories,
			ReviewURL:  res.ReviewURL + "/security/" + url.PathEscape(pm.slug),
		})
	}
	if hasBlocking {
		res.Status = AuditFlagged
		res.Reason = fmt.Sprintf("high-risk security audit finding(s) (%d); review %s", len(res.Findings), res.ReviewURL)
	} else {
		res.Status = AuditWarn
		res.Reason = fmt.Sprintf("medium-risk security audit warning(s) (%d); review %s", len(res.Findings), res.ReviewURL)
	}
	return res
}
