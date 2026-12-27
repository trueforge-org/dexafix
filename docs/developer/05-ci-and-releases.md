# CI and releases

## Badges (paste into README.md)

```markdown
[![CI](https://github.com/trueforge-org/dexafix/actions/workflows/ci.yaml/badge.svg)](https://github.com/trueforge-org/dexafix/actions/workflows/ci.yaml)
[![codecov](https://codecov.io/gh/trueforge-org/dexafix/graph/badge.svg)](https://codecov.io/gh/trueforge-org/dexafix)
[![Latest release](https://img.shields.io/github/v/release/trueforge-org/dexafix)](https://github.com/trueforge-org/dexafix/releases/latest)
[![License](https://img.shields.io/github/license/trueforge-org/dexafix)](LICENSE)
[![Sponsor on Open Collective](https://img.shields.io/opencollective/all/dexafix?label=sponsor&logo=opencollective)](https://opencollective.com/dexafix)
```

## What CI checks

`.github/workflows/ci.yaml` runs on pushes to `main`, pull requests, manually and weekly (Monday):

- **Lint**: gofmt, `go vet`, a `go mod tidy` check, and a check that the in-app docs are up to date
  (`go generate ./pkg/frontend` leaves no diff in `pkg/frontend/docsite`).
- **Test (sqlite)** and **Test (postgres)**: `go test -race` with coverage. The Postgres run uses a
  service container and `DEXAFIX_TEST_POSTGRES_DSN`, so the Postgres migrations are exercised.
  Coverage goes to Codecov with the flags `unit` and `postgres`.
- **govulncheck**: known vulnerabilities in dependencies and the standard library. The version is pinned in `GOVULNCHECK_VERSION` at the top of the workflow and must be kept current: an old release analyses newer Go code with an old copy of `golang.org/x/tools` and can crash at random (exit status 2, `panic: unexpected expr`) instead of reporting. A real finding exits with status 3.
- **Bridge**: vet, build, test, tidy and `govulncheck` of the module `bridge/` (the desktop
  [bridge program](26-dexafix-bridge-plan.md)) on Linux, Windows and macOS. The two
  macOS jobs are optional: GitHub often has no runner for them, so look at the jobs themselves to see
  whether macOS was tested.
- **iPhone app**: tests of the Swift package on Linux, and an optional build of the app on macOS
  ([building the app](36-ios-development.md#ci)).
- **Build**: cross-compile for linux/amd64, linux/arm64, darwin/arm64, windows/amd64, plus
  `goreleaser check` and a snapshot release.

### Cutting a release

```sh
git tag v1.0.0
git push origin v1.0.0
```

`.github/workflows/release.yaml` runs GoReleaser, whose `before` hook runs `go generate ./pkg/frontend` so
the in-app docs in the binary are regenerated from `docs/`, and publishes:

- a GitHub release with `tar.gz` (zip on Windows) archives for linux/darwin/windows on amd64/arm64,
  `checksums.txt`, a keyless cosign signature of it (`checksums.txt.sigstore.json`), SBOMs, and a
  changelog grouped by conventional-commit prefix;
- the archives of `dexafix-bridge` (Linux amd64 and arm64 `tar.gz`, Windows amd64 and arm64
  zip, and a macOS universal `.app` in a zip when it could be built);
- build provenance attestations for the release artifacts.

GoReleaser cannot build the bridge (it needs cgo and each system's libraries), so a matrix job named
`bridge` runs `bridge/packaging/package.sh` first. The release job downloads the archives into
`bridge-dist/`, where `.goreleaser.yaml` attaches and checksums them. Before it
publishes, it fails unless the four Linux and Windows archives are there. The macOS job is optional:
GitHub often has no macOS runner and drops the job after about 15 minutes. The release job waits for
that, warns, and goes on without the macOS archive.
Every archive carries `LICENSE`, `THIRD_PARTY_NOTICES` and the licences of the linked libraries
(`bridge/packaging/licenses.sh`). The programs are not signed (macOS: ad-hoc).

To build the macOS archive yourself, on a Mac with Go and the Xcode command line tools:

```sh
bridge/packaging/build-macos.sh v1.0.0
```

It runs the same `package.sh`, checks that the program has both architectures and that its signature
verifies, and leaves the zip in `bridge-dist/`. Without a version it takes the one `git describe`
gives; a second argument names another output folder.

Run the Release workflow manually (workflow_dispatch) for a dry run that builds a snapshot only.

Every third-party action is pinned to a commit SHA with its version in a comment, because the
release job holds write and signing permissions. Renovate proposes the updates. The GoReleaser
version is pinned in `.github/goreleaser/Dockerfile` (a file that is never built; it is there so
Renovate's docker manager proposes updates, and `release.yaml` reads the tag from it).

### Dependency updates

`.renovaterc.json5` is the Renovate configuration, the same as in `trueforge-org/forgetool`: it
extends the organisation preset `github>trueforge-org/renovate-config` (Go modules, GitHub Actions
and Docker images, with pinned digests, semantic commit messages, labels and schedules). One thing is
added here: a custom manager that keeps `GOVULNCHECK_VERSION` in `ci.yaml` current, because an old
govulncheck crashes at random on newer Go code.

Renovate is the only tool that proposes dependency updates here (there is no Dependabot
configuration). It acts only where the Renovate app is enabled for the repository.

### Container

This repository's release builds and publishes no container image. The released image is built by
ContainerForge (`apps/dexafix` in [trueforge-org/containerforge](https://github.com/trueforge-org/containerforge))
from a GitHub release of this repository, and is published as `ghcr.io/trueforge-org/dexafix`. The Compose
example in `deploy/` pulls it, and relies on what `Dockerfile.ci` has too: the binary at `/dexafix`, the user
`568:568`, `/config`, and the mount points `/secrets/<name>` owned by `568:568`.

`Dockerfile.ci` is for CI, tests and automation (the Compose example in `deploy/`, split-mode runs,
agents). Build it from the repository:

```sh
CGO_ENABLED=0 go build -trimpath -o dexafix . && docker build -f Dockerfile.ci -t dexafix .
docker run -p 8080:8080 -v dexafix-data:/config DexaFix
```

The process runs as uid 568; a bind-mounted data directory must be writable by it
(`chown 568:568 ./config`).

The image is built `FROM scratch`: the binary embeds its time zones and CA roots, and there is no
shell, so `docker exec ... sh` does not work. Run one-off commands as a new container instead, for
example `docker run --rm -v dexafix-data:/config dexafix db migrate status`.

### Required configuration

- Secret `CODECOV_TOKEN` (from codecov.io after adding the repository). Without it uploads fail
  softly and CI still passes.
- Settings, Actions, General: workflow permissions must allow the release workflow to request
  `contents: write` (the workflow sets it itself).
- Branch protection on `main`: require the checks Lint, Test (sqlite), Test (postgres),
  govulncheck and the Build jobs.
