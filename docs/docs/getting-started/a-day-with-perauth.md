---
title: A day with PerAuth
parent: Getting started
nav_order: 6
description: "One day with PerAuth: what Bob may do, what he tries to break, and what stops him — every step run on a real cluster."
---

# A day with PerAuth
{: .no_toc }

One day with PerAuth: what Bob may do, what he tries to break, and what stops him. Every step below was run on a real cluster — the Kubernetes ones by
the end-to-end tests, on real logins.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

## The setup

The company's Git host has the organisation `acme` with two teams:

| Person | Team | Group Kubernetes sees |
|---|---|---|
| Alice | `platform` — runs the platform | `acme:platform` |
| Bob | `payment` — builds the payment service | `acme:payment` |

The platform team declared, in Git:

- a persona **payment**: team `acme:payment` owns the namespaces labelled `wxops.cloud/owner: payment`, such as `payment-dev`;
- a persona **platform**: team `acme:platform` manages the platform;
- a guardrail **protected**: an object labelled `wxops.cloud/protected: "true"` is changed by the platform team only. The `ledger` Deployment in
  `payment-dev` carries it.

Nobody was given a kubeconfig, a certificate or a token.

Every request takes the same path — through Pinniped's proxy, then RBAC, then the guardrails — and stops at the first check that refuses it:

```mermaid
flowchart LR
  bob(["Bob · acme:payment"]) --> proxy["Pinniped proxy"]
  alice(["Alice · acme:platform"]) --> proxy
  proxy --> rbac{"RBAC"}
  rbac -->|"Bob: deploy to kube-system"| forbidden["❌ forbidden"]
  rbac -->|"payment-dev"| guard{"Guardrail"}
  guard -->|"Bob: deploy"| created["✅ created"]
  guard -->|"Bob: delete ledger"| denied["❌ denied"]
  guard -->|"Alice: delete ledger, exempt"| allowed["✅ allowed"]
  classDef ok fill:#d3f0dc,stroke:#2e7d4f,color:#1b4d31
  classDef no fill:#f8d7d7,stroke:#b3261e,color:#6b1712
  class created,allowed ok
  class forbidden,denied no
```

## Bob's day

**Bob logs in.** He runs `kubectl`, Pinniped opens the login page, and he signs in with his Git host account. (The tests log in with a test password
instead; Kubernetes sees the same thing.) Kubernetes now sees:

```
Username   bob@example.com
Groups     [acme:payment system:authenticated]
```

Then Bob works, and tries a few things he should not:

| Bob tries to | What happens | What stopped him |
|---|---|---|
| deploy to `payment-dev` | ✅ created | his team owns the namespace |
| deploy to `kube-system` | ❌ forbidden | **RBAC**: the payment persona binds roles only in payment's namespaces |
| delete the `ledger` Deployment in `payment-dev` | ❌ denied: *this object is protected — the platform team changes it* | **Guardrail**: his role may delete Deployments, the `protected` policy refuses this one |
| bind himself to `cluster-admin` | ❌ forbidden | **RBAC**: his role cannot create RoleBindings, and PerAuth never creates roles |
| write himself into a persona | ❌ forbidden | **RBAC**: only the platform team manages personas |
| sign in to OpenBao's UI through Dex | ❌ refused | **Login**: OpenBao admits `acme:platform` only (shown in the walkthrough) |

Every refusal ends with `decision made by impersonation-proxy.concierge.pinniped.dev`: each request went through Pinniped's proxy, as Bob, with Bob's
teams — there is no other way in.

## Alice's day

Alice logs in the same way and is `alice@example.com` in `acme:platform`:

| Alice tries to | What happens | Why |
|---|---|---|
| list and change personas | ✅ allowed | the platform persona manages PerAuth's kinds |
| delete the `ledger` Deployment | ✅ allowed | the `protected` guardrail exempts the platform persona |
| sign in to OpenBao's UI | ✅ allowed | OpenBao admits `acme:platform` |

Alice changes access the same way everyone else sees it changed: a pull request to the personas and guardrails in Git.

## Bob leaves

An admin removes Bob from the `payment` team on the Git host. Nothing in Kubernetes is edited:

- **A new login** carries his new groups as soon as Dex has them — seconds — and `payment-dev` refuses him.
- **A session already open** keeps the old groups until Pinniped refreshes it — about five minutes. Plan offboarding around that window.

## Where each protection comes from

| Protection | Comes from | Architecture step |
|---|---|---|
| Who Bob is, and his teams | the Git host, through Dex and Pinniped | ⑥ to ⑨ |
| Where Bob may work | `XPersona` → RoleBindings | ④ and ⑩ |
| What nobody but the platform may touch | `XPolicy` → admission policy | ⑤ and ⑪ |
| Which applications Bob may log in to | `XDexClient` and the application's own group check | ② and ③ |

The [architecture]({{ site.baseurl }}{% link docs/getting-started/architecture.md %}) explains each step, and
[policies in practice]({{ site.baseurl }}{% link docs/guides/policies.md %}) every guardrail you can add. To see it yourself, the
[walkthrough]({{ site.baseurl }}{% link docs/guides/walkthrough.md %}) builds this company on kind, and
[production mode]({{ site.baseurl }}{% link docs/guides/production.md %}) logs Alice and Bob in for real.

Next: [How PerAuth compares]({{ site.baseurl }}{% link docs/getting-started/compare.md %}) — next to the stack you would build by hand.
