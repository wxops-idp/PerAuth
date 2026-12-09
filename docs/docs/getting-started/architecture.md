---
title: Architecture
parent: Getting started
nav_order: 2
description: "How PerAuth's pieces fit, how a login becomes access, what PerAuth works with and the versions it is tested with."
---

# Architecture and integrations
{: .no_toc }

The pieces, how a login becomes access, and what PerAuth works with.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

> [!NOTE]
> To keep the PerAuth workflow become smooth, you can use [Stakater Reloader](https://github.com/stakater/reloader) as part of core for help your DexiDP to reload and update new configuration automatically, which created via `secret` and managed by [ESO (External Secret Operator)](https://external-secrets.io/latest/) link to your Secret Backend ([OpenBao](https://openbao.org/) or [Vault](https://developer.hashicorp.com/vault)). Otherwise, you can also do reloader manually, if you don't want to introduce new techstack.

## Architecture

Two flows share the diagram: the platform team **declares** access in Git (① to ⑤), and a person **logs in and makes a request** (⑥ to ⑪).

```mermaid
flowchart LR
  person((Person))
  git[Git host<br/>organisations and teams]
  subgraph cluster[Kubernetes cluster]
    subgraph perauth[PerAuth on Crossplane]
      scm[XScmConnection]
      dexkinds[XDexConnection<br/>XDexConnector<br/>XDexClient<br/>XDexStaticPassword]
      persona[XPersona]
      policy[XPolicy]
    end
    eso[External Secrets Operator]
    store[(Your secret store)]
    dex[Dex]
    pinniped[Pinniped<br/>Supervisor and proxy]
    api[API server]
    rbac[RoleBindings]
    admission[Admission policies]
  end
  scm -->|"①"| git
  dexkinds -->|"②"| eso
  eso --> store
  store -->|"③"| dex
  persona -->|"④"| rbac
  policy -->|"⑤"| admission
  person -->|"⑥"| pinniped
  pinniped -->|"⑦"| dex
  dex -->|"⑧"| git
  pinniped -->|"⑨"| api
  rbac -->|"⑩"| api
  admission -->|"⑪"| api
```

### Declaring access

- **① Discover teams.** `XScmConnection` reads the Git host's organisations and teams with a read-only token, through OpenTofu, into its `status`. It
  never writes to the Git host.
- **② Write Dex's records.** Each `XDex*` kind writes one record — a connector, a client, a user — to your secret store through External Secrets
  Operator, which also generates the secrets: they never pass through PerAuth.
- **③ Configure Dex.** The [`dexidp` chart](https://github.com/wxops-idp/charts/tree/main/dexidp) renders Dex's configuration from those records; Reloader restarts Dex when one changes.
- **④ Bind roles.** `XPersona` names teams, users and agents, and creates the RoleBindings to its roles — in the namespaces the team owns, in listed
  namespaces, or cluster-wide. It creates bindings only, never roles.
- **⑤ Set guardrails.** `XPolicy` creates one admission policy, a ValidatingAdmissionPolicy or a Kyverno policy, with any exempt persona.

Each kind is a Crossplane composite resource composed by a small Go function — `fn-scm`, `fn-dex`, `fn-persona`, `fn-policy`. A function only declares
resources; Crossplane creates them and keeps them as declared, and each kind reports `ready`, `synced` and `syncMessage`.

### Logging in and making a request

- **⑥ Log in.** A person runs `kubectl` with a kubeconfig from Pinniped.
- **⑦ Go upstream.** Pinniped's Supervisor sends them to Dex.
- **⑧ Prove who they are.** Dex sends them to the Git host, which says who they are and which teams they are in — `<org>:<team>`.
- **⑨ Make the request.** Every request goes through Pinniped's impersonation proxy, as that user with those groups.
- **⑩ RBAC.** The API server allows only what the bindings from ④ grant.
- **⑪ Admission.** The policies from ⑤ refuse what the roles alone cannot express.

## Integrations

Start small. Each step works on its own; add the next one only when you need it.

| Step | You get | You add |
|---|---|---|
| **1. Access** | teams become RoleBindings; guardrails refuse the rest | Kubernetes 1.30+ and Crossplane v2.5+ |
| **2. Discovery** | your Git host's teams, read for you | a read-only token for Gitea or GitHub |
| **3. Login** | people log in with Git; apps get clients | Dex, External Secrets Operator, Reloader, your secret store |
| **4. kubectl** | `kubectl` as yourself, with your teams | Pinniped, cert-manager, an ingress with TLS passthrough |

Step 1 is enough if your users already log in with groups named `<org>:<team>`. Kyverno is optional, as a second policy engine.

> [!NOTE]
> Install Dex and Pinniped from the W'xOps Helm charts, [`dexidp`](https://github.com/wxops-idp/charts/tree/main/dexidp) and
> [`pinniped`](https://github.com/wxops-idp/charts/tree/main/pinniped) at `https://charts.wxops.cloud`. They come ready for PerAuth: Dex reads its
> configuration from PerAuth's records, and Pinniped logs in through Dex — so steps 3 and 4 need values, not wiring. The versions they are tested with
> are below.

<details markdown="block">
<summary>Versions tested</summary>

| Component | Version |
|---|---|
| Kubernetes | v1.34.0, v1.36.4 (kind) |
| Crossplane | v2.5.0 |
| provider-opentofu — installed with PerAuth | v1.1.9 |
| Gitea | 28.3.0 (GitHub is not in the e2e suite) |
| Dex — W'xOps `dexidp` chart | 0.1.1 |
| External Secrets Operator | chart 1.2.1 |
| Secret store | OpenBao (dev mode in tests); Vault uses the same provider |
| Reloader | chart 2.2.7 |
| Pinniped — W'xOps `pinniped` chart | 0.2.0 (Pinniped v0.46.0) |
| cert-manager | v1.19.2 |
| Ingress | Traefik chart 43.0.0 |
| Kyverno | chart 3.9.2 |

</details>

Any application that speaks OIDC — OpenBao's UI, Grafana, Argo CD — logs in through Dex with an `XDexClient`, and gets the same teams as groups. The
Pinniped Supervisor is one such application.

Next: [Dex and Pinniped]({{ site.baseurl }}{% link docs/getting-started/dex-and-pinniped.md %}) — how people, CI jobs and agents log in.
