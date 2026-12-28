# Security

Report suspected vulnerabilities privately to the maintainer through GitHub private vulnerability reporting if enabled. Otherwise request a private contact channel without posting reproduction details. Redact tokens, diffs, backups and personal paths.

**Rules are trusted input for your agents.** `aprefs` never executes the Markdown, but agents can act on it. Review sources, restrict repository writers, and pin a commit when appropriate. Scheduling a branch delegates future instruction changes to its maintainers. Import-like `@` references outside fenced code blocks are conservatively rejected, including some mentions. This is not a prompt-injection filter or a sandbox; existing agent imports and other rules can still affect behavior.

GitHub requests go to api.github.com without redirects. References resolve to a commit; file requests are pinned. Rules must be nonempty UTF-8 Markdown up to 256 KiB without embedded managed markers, NUL or escape bytes. Targets must be regular UTF-8 files up to 2 MiB. The CLI does not store access tokens. The optional Skills integration runs a locally trusted executable; review its own network and privacy policies.

Trust your OS account, agent config environment, PATH, scheduler, filesystem and `~/.aprefs`. Private local snapshots and caches are not encrypted. Only permission bits are carried over on replacement where supported, not ownership, ACLs, extended attributes or hard-link relationships. Filesystem checks and locking protect cooperating aprefs processes, not a hostile local user racing writes. Avoid concurrent editing during confirmation and sync. Atomic replacement depends on the filesystem and OS; power-loss durability is not guaranteed. Keep independent backups.
