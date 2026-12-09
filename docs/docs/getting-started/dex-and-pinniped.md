---
title: Dex and Pinniped
parent: Getting started
nav_order: 3
description: "Why PerAuth pairs Dex with Pinniped: one login broker, one Kubernetes front door, and the ways in — people, CI jobs and in-cluster agents."
---

# Dex and Pinniped
{: .no_toc }

Dex knows **who you are**, from your Git host. Pinniped turns that into **a Kubernetes session**, on any cluster. Together they give every cluster the
same login, with your Git teams as groups — and PerAuth wires the two so nobody copies a secret between them.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

## Why two tools

| | Dex | Pinniped |
|---|---|---|
| Its job | the login broker: talks to Gitea or GitHub, and hands out OIDC tokens with your teams as groups | the Kubernetes side: turns that login into a session on a cluster, without touching the API server's flags |
| Without the other | applications log in through Dex, but `kubectl` has no way to use it | Pinniped needs an upstream that knows your teams |
| What PerAuth adds | `XDexConnector` lets only your discovered teams in; `XDexClient` registers each application | `XDexClient` with `deliverTo.format: pinniped` hands the Supervisor its Dex credential |

Dex stays the one place logins come from: OpenBao's UI, Grafana, Argo CD and Kubernetes all see the same person with the same teams. Pinniped stays
the one way into Kubernetes.

## The impersonation proxy

Pinniped's Concierge can give a session in two ways: client certificates signed by the cluster's own CA, or its **impersonation proxy**, which receives
each request and forwards it to the API server as the user, with their groups. PerAuth uses the proxy, everywhere:

- **It works on any cluster.** Managed clusters do not let you sign certificates with their CA or set the API server's OIDC flags; the proxy needs
  neither. Where both ways work — kind, some self-managed clusters — the kubeconfig asks for the proxy (`--concierge-mode ImpersonationProxy`), so every
  cluster behaves the same.
- **It is the one front door.** Every request carries `decision made by impersonation-proxy.concierge.pinniped.dev`: there is no other way in, and you
  expose only `hub-cp` where people log in from.
- **Team changes arrive quickly.** A session's credential lives about five minutes; the CLI then asks again, through the Supervisor and Dex, and a team
  change on the Git host reaches an open session.

## Three ways in

| Who | How they log in | What they need |
|---|---|---|
| **People** | the browser, the default (`browser_authcode`): `kubectl` opens it — Pinniped → Dex → your Git host | a kubeconfig from `pinniped get kubeconfig`; nothing secret in it |
| **CI jobs outside the cluster** | only where the password grant is on — the password flow, no browser: `--upstream-identity-provider-flow cli_password` with `PINNIPED_USERNAME` and `PINNIPED_PASSWORD` | a Dex local user from `XDexStaticPassword`, with the groups the job should have; its password is generated and delivered as a Secret |
| **Agents inside the cluster** | no login: they run as a ServiceAccount | a persona that lists it under `members.serviceAccounts` |

## Browser by default, passwords for pipelines and agents

> [!WARNING]
> The password flow needs a switch in each chart, and the switches hold for the whole Dex and Supervisor, not per user. With both on, anyone who holds
> a Dex local user's password gets a Kubernetes session without a browser and without your Git host's login — none of its checks, two-factor included.
> Keep both off where only people log in. Turn them on only where a pipeline or an agent must log in from outside the cluster, with one local user for each
> carrying only the groups it needs.

Both ways are valid; they answer different callers. Choose by who logs in and where it runs:

```mermaid
flowchart TD
  who{"Who logs in?"} -->|a person| browser["Browser login — browser_authcode<br/>password grant off"]
  who -->|"a CI job, a bot, an agent"| where{"Runs inside the cluster?"}
  where -->|yes| sa["A ServiceAccount in a persona<br/>no login, no password"]
  where -->|no| password["Password flow — cli_password<br/>its own local user, only the groups it needs"]
  classDef safe fill:#d3f0dc,stroke:#2e7d4f,color:#1b4d31
  classDef tradeoff fill:#fff1c2,stroke:#a8820a,color:#5c4500
  class browser,sa safe
  class password tradeoff
```

**When the password flow is worth it.** It trades the Git host's login for a session a program can open on its own — still through the proxy,
RBAC and the guardrails, under its own name in the audit log. That is the right trade for:

- **CI that needs a real session from outside the cluster** — end-to-end tests like PerAuth's own, or a deploy job acting as a named identity;
- **bots and agents that debug** — reading logs, finding why a Pod fails — which cannot click through a browser, and should pass the same checks a person
  does rather than go around them.

Keep what a leaked password could do small: one local user per job or agent, never shared; a persona with only what it needs — a viewer to debug, the
`exec-guard` policy to keep it out of Pods; the password delivered as a Secret from your store, never in Git, and replaced if it may have leaked. A
session's credential lives about five minutes, so removing the user or its groups takes effect quickly.

| Chart | Value | People only — the chart default | Pipelines too |
|---|---|---|---|
| [`pinniped`](https://github.com/wxops-idp/charts/tree/main/pinniped) | `supervisor.identityProviders.dex.allowPasswordGrant` | `false` | `true` |
| [`dexidp`](https://github.com/wxops-idp/charts/tree/main/dexidp) | `dynamicConfig.base.oauth2.passwordConnector` | unset | `local` |
| [`dexidp`](https://github.com/wxops-idp/charts/tree/main/dexidp) | `dynamicConfig.sources.users.enabled` and `dynamicConfig.base.enablePasswordDB` | `true`; set both `false` if you have no local users at all | `true` — the pipelines' `XDexStaticPassword` users |

With the password grant off, `pinniped get kubeconfig` writes a kubeconfig that logs in through the browser; `--upstream-identity-provider-flow
browser_authcode` asks for it explicitly. PerAuth's own end-to-end tests and the [production guide]({{ site.baseurl }}{% link docs/guides/production.md %})
turn the password grant on, so a script can log in as alice and bob — test setup, in `deploy/pinniped/values.yaml` and `deploy/dex/values.yaml`.

A pipeline, where the password grant is on:

```bash
pinniped get kubeconfig --concierge-mode ImpersonationProxy --upstream-identity-provider-flow cli_password > ci.kubeconfig
PINNIPED_USERNAME=ci@example.com PINNIPED_PASSWORD="$CI_PASSWORD" kubectl --kubeconfig ci.kubeconfig auth whoami
```

## Other tools, later

PerAuth's access model is not tied to these two. `XPersona` and `XPolicy` see only what reaches Kubernetes: a user and groups named `<org>:<team>`. Any
login broker and any way into the cluster that delivers those could stand in — another OIDC provider in Dex's place, Kubernetes' own OIDC
authentication in Pinniped's. Keeping that door open, so each team can pick its own tools, is where PerAuth means to go.

| Piece | Depends on |
|---|---|
| `XPersona`, `XPolicy` | groups named `<org>:<team>`, whichever tool sends them |
| `XScmConnection` | your Git host, not the login tools |
| `XDexConnection`, `XDexConnector`, `XDexClient`, `XDexStaticPassword` | Dex |
| sessions, the impersonation proxy, the ways in above | Pinniped |

> [!NOTE]
> For now, in this early stage, **Dex and Pinniped are the only tools PerAuth maintains**: they are the ones the end-to-end suite runs, the guides
describe and fixes go to. Another tool may work, but it is untested and unsupported. If you want one, open an
[issue](https://github.com/wxops-idp/PerAuth/issues) — knowing which tools people need decides which comes first.

## Set it up

Both come from the W'xOps Helm charts, already wired for PerAuth: [`dexidp`](https://github.com/wxops-idp/charts/tree/main/dexidp) and
[`pinniped`](https://github.com/wxops-idp/charts/tree/main/pinniped). [Production mode]({{ site.baseurl }}{% link docs/guides/production.md %}) installs
them on HTTPS and follows one login from `kubectl` to the API server, step by step.

Next: [A day with PerAuth]({{ site.baseurl }}{% link docs/getting-started/a-day-with-perauth.md %}) — PerAuth's protections in one day.
