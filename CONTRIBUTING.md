# Contributing to PerAuth

## Set up

Install the `crossplane` CLI v2.5.0, Docker, Go 1.26 or newer, and for the docs Ruby with Bundler.

```bash
curl -sL https://raw.githubusercontent.com/crossplane/cli/main/install.sh | XP_VERSION=v2.5.0 sh   # then move ./crossplane onto your PATH
```

Install the hooks once, so a mistake fails here and not in CI:

```bash
pip install pre-commit && pre-commit install   # or: pipx install pre-commit
```

| When | What runs | About |
|---|---|---|
| each commit | unit tests, lint and format, the API reference, the Conventional Commit message | 5 seconds |
| each push | the package build with `schemas/` up to date, known vulnerabilities | 1 minute |

Each runs only when a file it checks has changed, and is the same `make` target CI runs. The first run is slower: it builds the tools.

## The change loop

1. **Change an API** in `apis/<plural>/definition.yaml`, then `make build` to regenerate the Go bindings in `schemas/` (never edit those by hand), and `make reference`
   to regenerate its page's tables. Give every field a `description`: what it is, then `Written into:` where PerAuth puts it — `kubectl explain`, the Go
   bindings and the reference page all show it.
   `make reference-check` checks it.
2. **Change behaviour** in `functions/<name>/`, with a unit test whose name states the behaviour. `make test`.
3. **Try it**: `make run` builds everything and installs it on a local control plane; `make e2e` runs the end-to-end tests against it; `make stop`.
   The Kyverno and Dex tests skip unless `make kyverno` and `make dex` (OpenBao in dev mode, External Secrets Operator, Reloader, the dexidp chart) ran first.
   The real-session test skips unless Pinniped runs: `make lb traefik && make production` (cert-manager, the Dex stack on HTTPS, Pinniped with the
   impersonation proxy) and the `pinniped` CLI — CI runs everything.
4. **Document it** on the kind's page in `docs/docs/reference/`; preview with `make docs-serve`.

A new kind follows the same steps with the CLI's generators — see [AGENTS.md](AGENTS.md), rule 2.

`make run`'s control plane runs Kubernetes v1.34.0: the `crossplane` CLI v2.5.0 has kind v0.30.0 built in as a library and always uses its default node
image, with no option to change it — upgrading your own `kind` binary does not change it. It does reuse an existing kind cluster named
`crossplane-perauth`, so a newer one can be created first with your `kind` — tested with v1.36.4 (node images are published per patch release, so
`v1.36.4`, not `v1.36.0`):

```bash
kind create cluster --name crossplane-perauth --image kindest/node:v1.36.4
make run
```

PerAuth itself is not tied to it and runs on any cluster with ValidatingAdmissionPolicy (Kubernetes 1.30 or newer).

## When the XRD installs but never becomes Established

`kubectl get xrd` shows no `ESTABLISHED`, and `kubectl get events` says the CRD is invalid — most often a CEL rule whose estimated cost exceeds the
budget. Bound every array (`maxItems`) and string (`maxLength`) a rule touches, and prefer `x-kubernetes-list-type: map` over a uniqueness rule.
`make crd-check` validates every definition against the current cluster without installing anything.

## Releasing

Versions are `vX.Y.Z` (`vX.Y.Z-rc.N` for a pre-release): the git tag, the Configuration package `ghcr.io/wxops-idp/perauth:vX.Y.Z` and the
`CHANGELOG.md` section all carry the same one. Release from an up-to-date `main`, with [git-cliff](https://git-cliff.org) installed:

```bash
make release-notes VERSION=v0.1.0   # preview the notes, written from the Conventional Commits since the last tag
make release VERSION=v0.1.0         # unit tests, CHANGELOG.md, the chore(release) commit and the annotated tag; nothing is pushed
git push origin main v0.1.0         # the Release workflow: CI and E2E on the tag, then build, push, sign and publish the GitHub release
```

`make release` refuses a malformed version, a branch other than `main`, uncommitted changes outside those folders, a tag that exists already, and a release with no commit to note.
For highlights, breaking changes and upgrade steps, write [`release-notes/vX.Y.Z.md`](release-notes/README.md) — required when the release has a
breaking change; it opens the GitHub release, above the changelog. `make release` commits it in the release commit, together with `CHANGELOG.md`
and any change under `docs/` and `development-docs/`; commit everything else first.

## Commits and pull requests

- [Conventional Commits](https://www.conventionalcommits.org/): `feat(persona): …`, `fix(policy): …`, `docs: …`, `chore(ci): …`.
- Dependabot opens one pull request a month with every Go module and GitHub Action update (`.github/dependabot.yml`). The tools pinned in the `Makefile`
  and the workflows, and the `toolchain` line of each `go.mod`, are updated by hand.
- One change per pull request. CI must be green: lint, known vulnerabilities, generated files up to date, unit tests, end-to-end tests.
- A decision worth remembering becomes an ADR, and work spanning several pull requests an RFC, in [`development-docs/`](development-docs/README.md); both
  start as a GitHub issue.
