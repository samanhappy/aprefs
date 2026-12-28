# aprefs engineering constraints

- Keep rule synchronization native Go and one-way. Never execute upstream content.
- Plan before writing. Check local integrity even on a cache hit. Preserve unrelated bytes, use backups and record per-target recovery state.
- Skills auto-sync requires explicit user authorization and must never bypass security audits with unconditional `--yes`. Keep read-only check mode backward compatible.
- During normal Skills sync, delegate installations and updates to the official `skills` CLI rather than editing `.skill-lock.json` directly; only restore pre-update snapshots on failed update recovery or explicit rollback. Never auto-install newly added upstream skills or auto-delete local skills.
- Use temporary homes, override both agent homes, mock scheduler commands and use HTTP fixtures. Never register a real task during tests.
- Run gofmt, go vet, Go tests including race where supported, then package and smoke test. Keep CLI help and both READMEs accurate.
