---
title: What is PerAuth
parent: Getting started
nav_order: 1
description: "PerAuth's purpose — authentication, authorization and validation policies for Kubernetes, from your Git host's teams — and what each kind gives you."
---

# What is PerAuth
{: .no_toc }

Your SCM organisation decides who logs in to Kubernetes and what they may do there.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

## Three things, nothing else

> [!NOTE]
> To keep the concept with scope of project, PerAuth will only support [DexiDP](https://dexidp.io/) (In Cluster) as the authentication and broker for the core, which help you connect with others upstream iDP, before we introduce a new ways to let you integrate your DexiDP, and others.

PerAuth does three things, from your Git host's teams, and nothing else:

- **Authentication**: people log in through [Dex](https://dexidp.io/) and [Pinniped](https://pinniped.dev/); Kubernetes sees their email and their
  teams as groups, `<org>:<team>`.
- **Authorization**: personas collect teams, users and agents and bind each to its roles — in the namespaces the team owns, in listed namespaces, or
  cluster-wide.
- **Validation policies**: guardrails refuse what roles alone cannot express, as Kubernetes' own ValidatingAdmissionPolicies or as Kyverno policies.

All of it is declared as resources in the `wxops.cloud` API group and kept in step by [Crossplane](https://www.crossplane.io/), so it lives in Git and is
reviewed like any other change. PerAuth uses your secret backend, ingress, certificates and Git host; it does not run them.

## Features

One kind per feature; each reports `ready`, `synced` and `syncMessage` in its status.

| Feature | Kind | What you get |
|---|---|---|
| Team discovery | `XScmConnection` | The organisations and teams of a Gitea or GitHub host in `status`, read with a read-only token. PerAuth never writes to your Git host |
| Login with Git teams | `XDexConnector` | Dex logs people in through the Git host's OAuth app, admitting only the discovered organisations |
| Application logins | `XDexClient` | An application registered in Dex; its credential generated once and delivered as a Secret in the application's namespace — in Pinniped's shape if it is a Pinniped Supervisor. Bump `generation` to rotate it |
| Local users | `XDexStaticPassword` | A Dex user for break-glass and tests; its password generated, never in Git |
| One Dex | `XDexConnection` | Which Dex the other `XDex*` kinds write to; its issuer is checked against what Dex really runs with |
| Personas | `XPersona` | Teams, users, groups and ServiceAccounts bound to PerAuth's roles. Only bindings are created, never roles; the roles live in `deploy/roles.yaml`, reviewed once |
| Guardrails | `XPolicy` | Nine reviewed templates — `owner-seal`, `secret-guard`, `exec-guard`, `protected`, `rbac-guard`, `namespace-guard`, `env-gate`, `owner-stamp`, `sa-guard` — in `Deny`, `Warn` or `Audit` mode, with a persona exempt and a temporary exemption that ends by itself |

Every field is on its [reference page]({{ site.baseurl }}{% link docs/reference/index.md %}).

Next: [Architecture]({{ site.baseurl }}{% link docs/getting-started/architecture.md %}).
