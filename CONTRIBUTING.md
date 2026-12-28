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

## Release workflow

1. Configure npm Trusted Publishing (OIDC) on `aprefs` and each of the five `aprefs-*` platform packages (`Organization or user`: `samanhappy`, `Repository`: `aprefs`, `Workflow filename`: `release.yml`, with `Allow npm publish` enabled). No `NPM_TOKEN` secret is required.
2. Update all version declarations together:

```sh
node scripts/bump-version.mjs 0.2.0
```

3. Rehearse locally before tagging:

```sh
node scripts/package.mjs
(cd dist && shasum -a 256 -c SHA256SUMS)
node scripts/smoke.mjs
node scripts/publish.mjs --dry-run
```

`node scripts/package.mjs` builds all six CGO-free targets, standalone binaries, five platform tarballs, the main package (embedding Windows ARM64), and `dist/SHA256SUMS`. `node scripts/smoke.mjs` uses offline local tarballs in a temporary home.

4. Commit the version update, push to `main`, and push a matching `vX.Y.Z` tag (for example `v0.2.0` or `v0.2.0-rc.1`):

```sh
git tag v0.2.0
git push origin v0.2.0
```

Pushing a `v*` tag triggers `.github/workflows/release.yml`, which verifies the tag matches `internal/app/cli.go` and `npm/package.json`, runs cross-platform tests, builds all targets, publishes the five platform packages before the main `aprefs` package with `--provenance` (`next` dist-tag for prereleases, `latest` otherwise), verifies `npx aprefs@<version> --version`, and publishes a GitHub Release with `dist/standalone-*` and `dist/SHA256SUMS`. You can also dry-run the release workflow from GitHub Actions via `workflow_dispatch`.
