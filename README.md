<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logo/perauth-horizontal-white.png">
    <img src="assets/logo/perauth-horizontal-dark.png" alt="PerAuth" width="480">
  </picture>
</p>

<p align="center">
  <a href="https://github.com/wxops-idp/PerAuth/actions/workflows/ci.yaml"><img alt="CI" src="https://github.com/wxops-idp/PerAuth/actions/workflows/ci.yaml/badge.svg?branch=main"></a>
  <a href="https://github.com/wxops-idp/PerAuth/actions/workflows/e2e.yaml"><img alt="E2E" src="https://github.com/wxops-idp/PerAuth/actions/workflows/e2e.yaml/badge.svg?branch=main"></a>
  <a href="https://github.com/wxops-idp/PerAuth/actions/workflows/ci.yaml"><img alt="Coverage" src="https://img.shields.io/endpoint?url=https://wxops-idp.github.io/PerAuth/badges/coverage.json"></a>
  <a href="https://github.com/wxops-idp/PerAuth/releases/latest"><img alt="Release" src="https://img.shields.io/github/v/release/wxops-idp/PerAuth?include_prereleases&sort=semver"></a>
  <a href="https://wxops-idp.github.io/PerAuth/"><img alt="Docs" src="https://github.com/wxops-idp/PerAuth/actions/workflows/pages.yml/badge.svg?branch=main"></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/github/license/wxops-idp/PerAuth"></a>
</p>

**Your SCM organisation decides who logs in and what they may do in Kubernetes.**

PerAuth turns your Git teams into Kubernetes access, and does three things only:

- **Authentication**: people log in through [Dex](https://dexidp.io/) and [Pinniped](https://pinniped.dev/) with their Git teams as groups.
- **Authorization**: personas collect teams, users and agents, and bind each to its roles, namespace by namespace.
- **Validation policies**: guardrails stop what roles alone cannot, as ValidatingAdmissionPolicies or Kyverno policies.

Everything is a resource in the `wxops.cloud` API group, reconciled by [Crossplane](https://www.crossplane.io/). Your secret backend, ingress and
certificates stay yours.

PerAuth carries on the identity and access part of [W'xOps Core](https://github.com/wxops-idp/wxops-core), now archived.

## Kinds

| Kind | What it does |
|---|---|
| `XPersona` | who belongs to a persona (teams, users, agents) and the roles it gets, where |
| `XPolicy` | a guardrail, rendered as a ValidatingAdmissionPolicy or a Kyverno policy |
| `XScmConnection` | one Git host, read-only: the organisations and teams it finds |
| `XDexConnection` | one Dex, installed by the W'xOps `dexidp` chart |
| `XDexConnector` | a Dex login through the Git host, open only to the discovered teams |
| `XDexClient` | an application that logs in through Dex, its credential delivered to it |
| `XDexStaticPassword` | a local Dex user, for break-glass and sandboxes |

## How it works

![PerAuth: from the Git host's teams to Kubernetes authentication, authorization and validation policies](assets/designs/perauth-general.png)

Solid lines are a request at runtime; blue dashed lines are what PerAuth generates — the roles, the admission policies and the secret sync;
black dashed lines are logins and secret sync between tools.

![PerAuth from nothing: make run, production mode, Gitea's teams, then Bob's and Alice's requests checked by RBAC and guardrails](assets/demo/perauth-demo.gif)

From a new kind cluster to Bob's and Alice's requests, every command real ([how it is made](assets/demo/README.md)).

The [architecture](https://wxops-idp.github.io/PerAuth/docs/getting-started/architecture.html) walks through it step by step; [a day with
PerAuth](https://wxops-idp.github.io/PerAuth/docs/getting-started/a-day-with-perauth.html) shows what it stops, as a developer meets it.

## Quick start

Requires the `crossplane` CLI v2.5.0, Docker, Go and kubectl.

```bash
make run     # a local kind control plane with Crossplane v2.5.0 and PerAuth installed
make dex     # optional: OpenBao (dev mode), External Secrets Operator, Reloader and Dex, for the XDex* kinds
make kyverno # optional: Kyverno, for XPolicy's kyverno engine
make production # optional, after make lb traefik: cert-manager, Dex on HTTPS and Pinniped, for real logins
make e2e     # every end-to-end test
make stop    # tear it down
```

## Demo

One Gitea team decides who logs in to OpenBao through Dex, and what they may do in Kubernetes. The
[walkthrough](https://wxops-idp.github.io/PerAuth/docs/guides/walkthrough.html) takes about twenty minutes on kind, from
[`examples/walkthrough/`](examples/walkthrough/):

```bash
make run && make lb traefik && export DOMAIN=$(make -s domain) && make dex DEX_ISSUER=http://dex.$DOMAIN
```

1. **Gitea**: org `acme`, team `platform` with alice, team `payment` with bob.
2. **`XScmConnection`** reads the teams: `acme:platform`, `acme:payment` — the groups everything else names.
3. **`XDexConnector`**: Dex logs people in with Gitea, only from those teams.
4. **`XDexClient`** for OpenBao: alice signs in to OpenBao through Dex; bob is refused, because his team is not `acme:platform`.
5. **`XPersona`** and **`XPolicy`**: payment owns `payment-dev`, platform manages PerAuth, and only platform may touch what is protected:

```console
$ kubectl delete deployment ledger -n payment-dev --as=bob --as-group=acme:payment
The deployments "ledger" is invalid: : ValidatingAdmissionPolicy 'wxops-protected' with binding 'wxops-protected' denied request: perauth: this object is protected (wxops.cloud/protected) — the platform team changes it
```

[Production mode](https://wxops-idp.github.io/PerAuth/docs/guides/production.html) does the same on real sessions: Dex and Pinniped on HTTPS with
cert-manager, a password login through Pinniped's impersonation proxy, and no `--as` — bob is `bob@example.com` in `acme:payment` because he logged in
as that, and the same policy refuses him.

## Documentation

**[wxops-idp.github.io/PerAuth](https://wxops-idp.github.io/PerAuth/)** — getting started, the architecture, one page per kind, guides —
among them [policies in practice](https://wxops-idp.github.io/PerAuth/docs/guides/policies.html), what each guardrail stops and when to use it. Preview it locally with
`make docs-deps && make docs-serve`.

## Layout

```
apis/<plural>/    definition.yaml (the API) + composition.yaml
functions/<name>/ one Go function per kind, with its tests
examples/         one example per kind; walkthrough/ for the demo
tests/            end-to-end tests
deploy/           the roles a persona binds, Crossplane's permissions, the OpenTofu config, the Dex stack's values
schemas/          generated Go bindings
docs/             the documentation site
development-docs/ ADRs and RFCs, for contributors and agents
```

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Licensed under [Apache 2.0](LICENSE).
