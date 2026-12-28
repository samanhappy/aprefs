package app

import (
	"context"
	"errors"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type Schedule struct {
	Enabled         bool
	Interval, Error string
	Installed       bool
	Registered      bool
	BinaryHash      string
	Files           map[string]string `json:",omitempty"`
}

const label = "com.samanhappy.aprefs"

type job struct {
	bin           string
	files         map[string]string
	query, remove []string
	enable        [][]string
}

func registration(platform, home string, minutes int) job {
	bin := filepath.Join(home, ".aprefs", "bin", "aprefs")
	j := job{bin: bin, files: map[string]string{}}
	switch platform {
	case "darwin":
		domain := "gui/" + strconv.Itoa(os.Getuid())
		p := filepath.Join(home, "Library", "LaunchAgents", label+".plist")
		j.files[p] = fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>Label</key><string>%s</string>
<key>ProgramArguments</key><array><string>%s</string><string>sync</string><string>--background</string></array>
<key>StartInterval</key><integer>%d</integer><key>ProcessType</key><string>Background</string>
</dict></plist>
`, label, html.EscapeString(bin), minutes*60)
		j.query = []string{"launchctl", "print", domain + "/" + label}
		j.remove = []string{"launchctl", "bootout", domain + "/" + label}
		j.enable = [][]string{{"launchctl", "bootstrap", domain, p}}
	case "linux":
		base := filepath.Join(home, ".config/systemd/user/aprefs-sync")
		quoted := strings.NewReplacer("%", "%%", "$", "$$", "\\", "\\\\", "\"", "\\\"").Replace(bin)
		j.files[base+".service"] = fmt.Sprintf("[Unit]\nDescription=Synchronize aprefs\n[Service]\nType=oneshot\nTimeoutStartSec=180\nExecStart=\"%s\" sync --background\n", quoted)
		j.files[base+".timer"] = fmt.Sprintf("[Unit]\nDescription=Schedule aprefs\n[Timer]\nOnActiveSec=%dmin\nOnUnitActiveSec=%dmin\nRandomizedDelaySec=30s\n[Install]\nWantedBy=timers.target\n", minutes, minutes)
		j.query = []string{"systemctl", "--user", "is-active", "aprefs-sync.timer"}
		j.remove = []string{"systemctl", "--user", "disable", "--now", "aprefs-sync.timer"}
		j.enable = [][]string{{"systemctl", "--user", "daemon-reload"}, {"systemctl", "--user", "enable", "--now", "aprefs-sync.timer"}}
	case "windows":
		j.bin += ".exe"
		j.query = []string{"schtasks.exe", "/Query", "/TN", label, "/FO", "LIST", "/V"}
		j.remove = []string{"schtasks.exe", "/Delete", "/TN", label, "/F"}
		j.enable = [][]string{{"schtasks.exe", "/Create", "/SC", "MINUTE", "/MO", strconv.Itoa(minutes), "/RL", "LIMITED", "/IT", "/TN", label, "/TR", `"` + j.bin + `" sync --background`}}
	}
	return j
}

type runner func(context.Context, string, ...string) (string, error)

func (j job) call(ctx context.Context, r runner, args []string) (string, error) {
	if len(args) == 0 {
		return "", errors.New("unsupported scheduler")
	}
	return r(ctx, args[0], args[1:]...)
}
func (j job) status(ctx context.Context, r runner) (string, error) {
	out, err := j.call(ctx, r, j.query)
	if err != nil {
		return "", errors.New("scheduler not active; check user session and retry sync --enable")
	}
	if runtime.GOOS == "linux" {
		out, _ = r(ctx, "systemctl", "--user", "show", "aprefs-sync.timer", "-p", "NextElapseUSecMonotonic", "--value")
		return out, nil
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "Next Run Time:") {
			return strings.TrimSpace(strings.TrimPrefix(line, "Next Run Time:")), nil
		}
	}
	return "", nil
}
func (s *Schedule) configure(ctx context.Context, home string, interval time.Duration, enable bool, r runner) error {
	if strings.ContainsAny(home, "\r\n\"") {
		return errors.New("unsupported scheduler home path")
	}
	j := registration(runtime.GOOS, home, int(interval/time.Minute))
	if len(j.query) == 0 {
		return errors.New("unsupported scheduler; use manual sync")
	}
	for path := range j.files {
		f, err := read(path)
		if err != nil {
			return err
		}
		if f.Exists && f.id() != s.Files[path] {
			return fmt.Errorf("refusing to replace unmanaged scheduler file %s", path)
		}
	}
	if err := safePath(j.bin); err != nil {
		return err
	}
	if exists(j.bin) {
		b, err := os.ReadFile(j.bin)
		if err != nil || digest(string(b)) != s.BinaryHash {
			return errors.New("persistent executable changed or unowned; inspect ~/.aprefs/bin")
		}
	}
	_, active := j.call(ctx, r, j.query)
	if !s.Installed && active == nil {
		return errors.New("scheduler name already in use")
	}
	if s.Installed && active != nil && runtime.GOOS != "linux" && (s.Registered || s.Enabled) {
		return errors.New("cannot verify registration; restore scheduler access and retry")
	}
	if s.Installed && (active == nil || runtime.GOOS == "linux") {
		if _, err := j.call(ctx, r, j.remove); err != nil {
			// On Linux, a user may have already manually disabled the timer.
			if runtime.GOOS != "linux" || active == nil {
				return errors.New("could not unregister task; check user scheduler")
			}
		}
	}
	s.Registered = false
	if !enable {
		for path := range j.files {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		if runtime.GOOS == "linux" {
			if _, err := r(ctx, "systemctl", "--user", "daemon-reload"); err != nil {
				return errors.New("reload user systemd and retry")
			}
		}
		if exists(j.bin) {
			if err := os.Remove(j.bin); err != nil {
				return err
			}
		}
		*s = Schedule{}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	b, err := os.ReadFile(exe)
	if err != nil {
		return err
	}
	if digest(string(b)) != s.BinaryHash || !exists(j.bin) {
		if err = atomic(j.bin, b, 0700); err != nil {
			return err
		}
	}
	s.BinaryHash = digest(string(b))
	s.Installed = true
	s.Interval = interval.String()
	s.Enabled = false
	if s.Files == nil {
		s.Files = map[string]string{}
	}
	for path, data := range j.files {
		if err := atomic(path, []byte(data), 0600); err != nil {
			return err
		}
		s.Files[path] = digest(data)
	}
	for _, cmd := range j.enable {
		if _, err = j.call(ctx, r, cmd); err != nil {
			return fmt.Errorf("%s registration failed; check user scheduler or use manual sync", cmd[0])
		}
	}
	s.Registered = true
	s.Enabled = true
	s.Error = ""
	return nil
}

// Persist revocation under the sync lock before touching the OS. A stale
// registration must never authorize a background sync. Cleanup failures are
// retryable and must not prevent recovery of the user's instructions.
func stopSchedule(ctx context.Context, d store, home string, s *State, runner runner) (cleanup, persistence error) {
	if s.Schedule.Enabled {
		s.Schedule.Registered = true
	}
	s.Schedule.Enabled = false
	if err := d.save(s); err != nil {
		return nil, err
	}
	if !s.Schedule.Installed {
		return nil, nil
	}
	cleanup = s.Schedule.configure(ctx, home, 0, false, runner)
	if cleanup != nil {
		s.Schedule.Error = cleanup.Error()
	}
	return cleanup, d.save(s)
}
