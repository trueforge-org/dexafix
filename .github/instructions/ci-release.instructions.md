---
applyTo: ".github/workflows/**,.goreleaser.yaml,.github/goreleaser/**,codecov.yml,.renovaterc.json5"
paths:
  - ".github/workflows/**"
  - ".goreleaser.yaml"
  - ".github/goreleaser/**"
  - "codecov.yml"
  - ".renovaterc.json5"
description: "Rules for CI, release and dependency automation. Do not change them unless the task is about them."
---

# CI and release instructions

Do not change workflows, release configuration or dependency automation unless the task is specifically about them.

- `ci.yaml` runs: format (`gofmt`), `go vet`, `go mod tidy` (no diff), `go generate ./pkg/frontend` (no diff in `pkg/frontend/docsite`), tests with `-race` on SQLite (`pkg/estimate` runs without it, which its arithmetic makes very slow, and only `TestConcurrentCalls` of it runs with it), the **web/backend split run** (`DEXAFIX_TEST_SPLIT=1 go test -race -count=1 ./pkg/backend/... ./pkg/frontend`), tests against PostgreSQL 18 (without `pkg/estimate`, which uses no database), DexaFix against YourOwnWeigh's own tools (job `yow`, `tools/yowcheck/run.sh`; its `YOW_COMMIT` is held to `pkg/yow/upstream/UPSTREAM.md` by a test), `govulncheck`, a build matrix, the bridge program's own module (job `bridge`: vet, build, test, tidy and govulncheck of `bridge/` on Linux, Windows and macOS; the macOS entries are `optional`, so that a runner GitHub cannot supply does not fail CI), and a goreleaser check. A new package or test mode must be reachable from these jobs.
- The release (`release.yaml`, on `v*` tags) runs goreleaser, whose `before` hook runs `go generate ./pkg/frontend` so the in-app docs are regenerated for every release: one binary per platform, archives, checksums, SBOMs and signatures. It **builds and publishes no container image**: do not add `dockers`, `docker_manifests`, `docker_signs`, a registry login or `packages: write` back. The released image is built elsewhere, by ContainerForge (`apps/dexafix` in `trueforge-org/containerforge`) from the GitHub release, as `ghcr.io/trueforge-org/dexafix`; `Dockerfile.ci` exists for CI, tests and automation only. There is deliberately **one server binary**; `serve web` and `serve api` are modes of it. The one other program is the desktop bridge (`bridge/`, its own module): the `bridge` matrix job of `release.yaml` builds and packs it with `bridge/packaging/package.sh` (every archive carries the licences, `licenses.sh`), and the GoReleaser job downloads the archives into the gitignored `bridge-dist/`, where `release.extra_files` and `checksum.extra_files` attach and checksum them, so the signature and the provenance cover them. That job fails before publishing when a Linux or Windows archive is missing (a new required archive is added to its check by name); the macOS entry is `optional`, and a release goes out without it when GitHub had no macOS runner.
- Pin actions by commit SHA with a version comment, as the existing steps do. Do not widen `permissions:` beyond what a job needs.
- `go.mod` tracks the Go version CI uses; `go mod tidy` must leave no diff.
- Coverage settings are in `codecov.yml`. The three test runs (SQLite, the split run, PostgreSQL) each write their profiles with `-coverpkg=./...` and upload them with the flag `unit`, `split` or `postgres`; Codecov merges them, and the project target is **100%** (the rule is in [`tests.instructions.md`](tests.instructions.md)). A new test mode must upload its own profile.
