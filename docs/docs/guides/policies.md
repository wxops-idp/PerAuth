---
title: Policies in practice
parent: Guides
nav_order: 4
description: "What each PerAuth guardrail stops, who it stops, the use cases behind them, and how to roll them out safely."
---

# Policies in practice
{: .no_toc }

Roles say what a team may do. Guardrails say what nobody may do — except the personas you name — even where a role allows it. This page shows what each
guardrail stops, for whom, and which ones to choose for your situation.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

## How a guardrail decides

Every request is checked by RBAC first; only a request RBAC allows reaches the guardrails. Then each `XPolicy` asks, in order:

```mermaid
flowchart LR
  req[Request RBAC allowed] --> scm{"① An SCM user?"}
  scm -- no --> pass[Allowed]
  scm -- yes --> exempt{"② In an exempt persona?"}
  exempt -- yes --> pass
  exempt -- no --> rule{"③ Breaks the template's rule?"}
  rule -- no --> pass
  rule -- yes --> mode{"④ Mode"}
  mode -- Deny --> refused[Refused]
  mode -- Warn --> warned[Allowed, with a warning]
  mode -- Audit --> audited[Allowed, recorded in the audit log]
```

- **① An SCM user** is a caller with a group `<org>:<team>` of an org in `scmOrgs`, whose username does not start with `system:`. Controllers,
  Crossplane, Argo CD, External Secrets Operator and any other ServiceAccount are never checked — guardrails stop people, not the platform's machinery.
- **② Exempt** are the members of `exemptPersonaRef`, and of `temporaryExemptPersonaRef` until its `until`. A persona that does not exist
  exempts nobody: a policy fails stricter, never looser.
- **③ The rule** is the template's, a reviewed CEL expression — below.
- **④ The mode**: `Deny` refuses; `Warn` lets the request through and shows the caller a warning; `Audit` only records it in the API server's audit log.

## The matrix

What each template stops, and who it stops. "Own namespace" is one whose `wxops.cloud/owner` is one of the caller's teams.

| Template | Stops | On | A developer, own namespace | A developer, another team's namespace |
|---|---|---|---|---|
| `owner-seal` | writing an object whose owner is not one of the caller's teams | create, update, delete — every kind, `kubectl scale` included | ✅ writes | ❌ refused, even where a role allows it |
| `protected` | changing or deleting an object labelled `wxops.cloud/protected: "true"` | update, delete — every kind, but [not `kubectl scale`]({{ site.baseurl }}{% link docs/reference/xpolicy.md %}#templates) | ❌ on protected objects | ❌ on protected objects |
| `secret-guard` | writing Secrets by hand — they come from your secret store through External Secrets Operator | create, update, delete — Secrets | ❌ | ❌ |
| `rbac-guard` | writing Roles and RoleBindings, and PerAuth's own kinds, by hand | create, update, delete — RBAC, `XPersona`, `XPolicy` | ❌ | ❌ |
| `namespace-guard` | creating or deleting Namespaces, or changing their owner, tenant or environment label | create, update, delete — Namespaces | ❌ (other labels ✅) | ❌ |
| `exec-guard` | `exec`, `attach` and `port-forward` | connect — Pods | ✅ only for members of `personaRef` | ❌ |
| `env-gate` | any change in a namespace of a guarded environment, such as `prod` | every write and connect, in those namespaces | ✅ only for members of `personaRef` trusted with that environment | ❌ |
| `sa-guard` *(kyverno)* | running a workload as a ServiceAccount none of the caller's teams owns; `default` is always allowed | create, update — Pods, Deployments, StatefulSets, DaemonSets, ReplicaSets, Jobs, CronJobs | ✅ own ServiceAccounts | ❌ |
| `owner-stamp` *(kyverno)* | nothing — it adds the namespace's owner to an object created without `wxops.cloud/owner` | create, update | labels | labels |

For every template, an **exempt persona** is not checked at all, and **controllers and ServiceAccounts** never are.

## The use cases behind them

| You want | Choose | Why it is a guardrail, not only RBAC |
|---|---|---|
| Teams share a cluster without touching each other's work | `owner-seal`, `namespace-guard` | RBAC grants by namespace; `owner-seal` checks the owner of each object, so a broad role cannot reach across teams, and `namespace-guard` keeps a team from relabelling a namespace as its own |
| Nobody grants themselves more access | `rbac-guard`, `sa-guard` | Even someone with `admin` in a namespace cannot write a RoleBinding; access changes only through an `XPersona` in Git. `sa-guard` stops borrowing another team's ServiceAccount, which is another way to borrow its access |
| A few things must never change by accident — a ledger, a gateway, the DNS | `protected` | One label protects any object of any kind, whatever role the caller has |
| Secrets live in one place | `secret-guard` | A Secret written by hand is unrecorded and never rotated; with this, every Secret comes from the secret store |
| Production changes only through Git | `env-gate` | Developers keep full access in development; in `prod` only the on-call persona trusted with it may change anything, and GitOps — a controller — is never stopped |
| Debugging into Pods is limited | `exec-guard` | `exec` reaches everything a Pod can; this keeps it to a named persona, in its own namespaces |
| Every object says who owns it | `owner-stamp`, `owner-seal` with `ownerPattern` and `immutableOwner` | Ownership is stamped on, checked against a pattern, and cannot be changed afterwards |

**A starting set** for a cluster that several teams share: `rbac-guard`, `namespace-guard`, `protected` and `owner-seal`, each with the platform persona
exempt, then `env-gate` once you have a production environment.

## Examples

Production changes only by the on-call persona — first the persona, trusted with `prod`, then the gate:

```yaml
apiVersion: wxops.cloud/v1alpha1
kind: XPersona
metadata:
  name: oncall
spec:
  description: The on-call engineers, trusted with prod
  environments:
    - prod
  members:
    teams:
      - acme:sre
  bindings:
    - role: wxops:persona-developers
      scope: namespaces
      namespaces:
        - payment-prod
---
apiVersion: wxops.cloud/v1alpha1
kind: XPolicy
metadata:
  name: prod-gate
spec:
  template: env-gate
  mode: Deny
  scmOrgs:
    - acme
  environments:
    - prod
  personaRef:
    name: oncall
```

A namespace is in `prod` when it is labelled `wxops.cloud/environment: prod` — a label only the platform team can change under `namespace-guard`.

A planned change: the payment team may touch protected objects until 12 December, 23:00 UTC, then the exemption ends by itself:

```yaml
apiVersion: wxops.cloud/v1alpha1
kind: XPolicy
metadata:
  name: protected
spec:
  template: protected
  mode: Deny
  scmOrgs:
    - acme
  exemptPersonaRef:
    name: platform
  temporaryExemptPersonaRef:
    name: payment
    until: "2026-12-12T23:00:00Z"
```

## Rolling out safely

1. **Start in `Warn`.** Nothing is refused; whoever would have been sees a warning on their command, and you learn who and what a guardrail would stop.
2. **Name the exempt persona** — usually the platform team — before switching to `Deny`.
3. **Switch to `Deny`.** In `Deny` a policy also refuses when it cannot be evaluated; in `Warn` and `Audit` it lets the request through.
4. **Use a temporary exemption** for planned work instead of editing the policy back and forth. On the `vap` engine it ends at the first reconcile after
   `until`; on `kyverno`, on the next request.

## What guardrails do not do

- **They never grant.** Access comes only from an [`XPersona`]({{ site.baseurl }}{% link docs/reference/xpersona.md %}); a guardrail can only refuse.
- **They do not check non-SCM callers.** An administrator with a client certificate, or a ServiceAccount token, passes every guardrail — keep those out
  of people's hands, and let people log in through Pinniped.
- **They see one request at a time.** A guardrail checks what a request changes, not what a cluster looks like; RBAC and personas decide the rest.

Every template's exact rule and every field is on the [XPolicy]({{ site.baseurl }}{% link docs/reference/xpolicy.md %}) page; the `owner-seal`,
`protected`, `rbac-guard`, `namespace-guard`, `env-gate`, `secret-guard`, `sa-guard` and `owner-stamp` behaviour above is checked by the end-to-end tests
on both engines.
