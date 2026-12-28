# aprefs engineering constraints

- Keep rule synchronization native Go and one-way. Never execute upstream content.
- Plan before writing. Check local integrity even on a cache hit. Preserve unrelated bytes, use backups and record per-target recovery state.
- Never grant Skills audit approval, edit its lockfile or install new Skills.
- Use temporary homes, override both agent homes, mock scheduler commands and use HTTP fixtures. Never register a real task during tests.
- Run gofmt, go vet, Go tests including race where supported, then package and smoke test. Keep CLI help and both READMEs accurate.
