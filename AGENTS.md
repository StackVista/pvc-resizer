# AGENTS.md

Go tool that grows StatefulSet PVCs during a SUSE Observability `helm upgrade`. Proof of concept; tracking issue: https://github.com/StackVista/helm-charts-internal/issues/481

## Status

POC. `resize` (phased run, StorageClass check, offline strategy, shrink policy, target consumption) is implemented; `controller` is not. See README.md for behaviour, exit codes and the planner rules.

The ConfigMap target contract is in README.md ("Target contract"); the chart side lives in `helm-charts-internal`.

## Build, lint and test

```bash
mise install
go build ./cmd/pvc-resizer
go vet ./...
golangci-lint run
go test -race ./...
python3 -m unittest discover -s .github/scripts -p "test_*.py"
goreleaser check
goreleaser release --snapshot --clean --skip=publish
mise exec -- zizmor --collect=workflows,actions,dependabot --strict-collection .
```

Module path is `github.com/stackvista/pvc-resizer`. Imports use three groups: standard library, external, internal.

## CI and release

- `ci.yml`: lint, license scan, GoReleaser check, tests, security, and the dev image. Security scans the snapshot archives and the snapshot container image with Trivy (vulnerabilities and secrets), Grype and VEX, plus govulncheck.
- Dev image: pushed to `quay.io/stackstate/pvc-resizer` as `sha-<shortsha>` on PRs from this repo and on main, plus `main` on main. It is built by `scripts/build-dev-image.sh` from the snapshot binaries with `Dockerfile.goreleaser`, the same definition the release uses.
- `release.yml`: manual dispatch only. `.github/scripts/release.py` plans the version and tag; GoReleaser publishes the binaries and the `vX.Y.Z` image.
- Keep workflow YAML free of comments except renovate/zizmor directives. Pin every action by SHA with the tag in a trailing comment.
- Never use `--no-gpg-sign`; every commit is signed.
