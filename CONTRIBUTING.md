# Contributing

Use Go matching `go.mod` and Node 24 for packaging. Run from the repository root:

```sh
gofmt -w cmd internal
go vet ./...
go test ./...
go test -race ./...
node scripts/package.mjs --host
node scripts/smoke.mjs
```

Race detection needs a supported host and C toolchain. Tests must use isolated homes and mock schedulers. Include a regression case for changes affecting ownership, retries or source selection. Keep diffs focused and describe platform coverage.

## Release rehearsal

Update the Go version string, npm manifest version and five exact optional dependency versions together. `node scripts/package.mjs` builds all six CGO-free targets, standalone binaries, five platform tarballs, the main package and `dist/SHA256SUMS`. The launcher includes the Windows ARM64 binary. All six targets use the same install and run commands. The build does not publish. `node scripts/smoke.mjs` uses offline local tarballs in a temporary home. CI retains preview artifacts, not public releases.

Before a release, check package names and ownership again, review dependency provenance, verify checksums and executable permissions, test real agent discovery and native schedulers in disposable accounts, and review the supported Skills version. After maintainer approval only, publish verified platform packages before the matching launcher. Verify a clean npx and global installation before announcing availability.
