---
title: Personas and roles
parent: Guides
nav_order: 3
description: "How an XPersona becomes RoleBindings, how PerAuth's roles are built by ClusterRole aggregation, and how to add to a role without changing PerAuth."
---

# Personas and roles
{: .no_toc }

A persona says **who**, a role says **what**, and a binding says **where**. PerAuth writes only the bindings: the roles are plain ClusterRoles, built by
Kubernetes' ClusterRole aggregation, so what a role allows can grow without touching PerAuth.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

## The three pieces

```mermaid
flowchart LR
  teams["Git teams<br/>acme:payment"] --> persona["XPersona<br/>developers"]
  persona -->|"one per namespace the team owns"| rb["RoleBinding<br/>wxops-developers-persona-developers"]
  rb -->|roleRef| role["ClusterRole<br/>wxops:persona-developers"]
  view["Kubernetes view"] -.->|aggregated into| role
  piece["wxops:piece:persona-write-workloads"] -.->|aggregated into| role
```

- **The persona** (`XPersona`) lists its members — Git teams, other login groups, users, ServiceAccounts — and its `bindings`: which role, and where.
- **The bindings** are what PerAuth makes: a RoleBinding in each namespace, or one ClusterRoleBinding, naming the persona's members as subjects.
- **The roles** come from [`deploy/roles.yaml`](https://github.com/wxops-idp/PerAuth/blob/main/deploy/roles.yaml), installed once. PerAuth never
  creates, changes or deletes a role: Crossplane may only `bind` these six by name.

## How the roles are built

A ClusterRole with an `aggregationRule` has no rules of its own. Kubernetes fills it with the rules of every ClusterRole that carries one of the labels it
selects, and keeps it filled as those ClusterRoles come and go. Each PerAuth role is such a role: a Kubernetes base role, plus small **pieces** labelled
`wxops.cloud/aggregate-to-<role>`.

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: wxops:persona-developers
aggregationRule:
  clusterRoleSelectors:
    - matchLabels: {rbac.authorization.k8s.io/aggregate-to-view: "true"}         # everything Kubernetes' view role reads
    - matchLabels: {wxops.cloud/aggregate-to-persona-developers: "true"}         # PerAuth's pieces, and yours
```

| Role | Built from | Gives |
|---|---|---|
| `wxops:persona-viewers` | `view` | read most things in the namespace — no Secrets |
| `wxops:persona-developers` | `view` + `persona-write-workloads` | also create, change and delete Deployments, StatefulSets, Jobs, CronJobs, Services, ConfigMaps, PersistentVolumeClaims, Ingresses, autoscalers and disruption budgets; delete a Pod to restart it. Replicas are changed in the workload (`kubectl edit`, `apply`), not with `kubectl scale`, which [`protected`]({{ site.baseurl }}{% link docs/reference/xpolicy.md %}#templates) cannot see. No Secrets, ServiceAccounts, Roles or RoleBindings |
| `wxops:persona-owners` | developers + `persona-connect` | also `exec`, `attach` and `port-forward` into running Pods — narrowed further by the `exec-guard` policy |
| `wxops:persona-platform` | `admin` | Kubernetes' namespace admin, Secrets and RoleBindings included — for the platform team |
| `wxops:platform-view` | `platform-read` | read every `wxops.cloud` resource, cluster-wide |
| `wxops:platform-admin` | `platform-read` + `platform-write` | manage every `wxops.cloud` resource, cluster-wide |

Because the persona roles start from `view` and `admin`, they follow Kubernetes: a tool whose chart labels its ClusterRoles `aggregate-to-view` — many do,
for their own kinds — is readable by viewers, developers and owners as soon as it is installed.

See what a role holds right now:

```bash
kubectl get clusterrole wxops:persona-developers -o yaml   # the rules Kubernetes aggregated into it
```

## Add to a role

To let developers manage something PerAuth does not know about, label a ClusterRole with the role it adds to. Nothing in PerAuth changes: every persona
bound to that role gets it at once, in every namespace where it is bound.

```yaml
# Developers may also manage cert-manager Certificates in the namespaces their teams own.
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: wxops:piece:developers-certificates
  labels:
    wxops.cloud/aggregate-to-persona-developers: "true"
    wxops.cloud/aggregate-to-persona-owners: "true"   # a piece adds to each role it is labelled for
rules:
  - apiGroups: ["cert-manager.io"]
    resources: ["certificates"]
    verbs: ["create", "update", "patch", "delete"]
```

```bash
kubectl auth can-i create certificates.cert-manager.io -n payment-dev --as=someone --as-group=acme:payment   # yes, once the piece is applied
```

Aggregation only adds. To take something away from a role for some objects — a protected Deployment, a production namespace — use an
[`XPolicy`]({{ site.baseurl }}{% link docs/guides/policies.md %}) guardrail instead. And since whoever may label a ClusterRole decides what every
persona bound to that role can do, keep pieces in the same reviewed place as `deploy/roles.yaml`.

## From a persona to its bindings

Take [`examples/xpersona.yaml`](https://github.com/wxops-idp/PerAuth/blob/main/examples/xpersona.yaml):

```yaml
spec:
  members:
    teams: [acme:payment, acme:search, acme:payment-maintainers]
    owners:
      - team: acme:payment-maintainers   # maintainers also own what payment owns
        owner: payment
    users: [alice]
  bindings:
    - role: wxops:persona-developers
      scope: owned
    - role: wxops:persona-viewers
      scope: namespaces
      namespaces: [observability]
```

Each binding entry becomes RoleBindings named `wxops-<persona>-<role without "wxops:">`:

| Binding | Where | Subjects |
|---|---|---|
| `wxops:persona-developers`, `owned` | each namespace labelled `wxops.cloud/tenant-namespace: "true"` and `wxops.cloud/owner: payment` | `acme:payment`, and `acme:payment-maintainers` through its owner mapping |
| | each namespace with `wxops.cloud/owner: search` | `acme:search` |
| `wxops:persona-viewers`, `namespaces` | `observability` | every member: the three teams and `alice` |

The rules behind it:

- **`owned`** binds a team where the team owns the namespace: the namespace's `wxops.cloud/owner` label is the team's name without its organisation
  (`payment` for `acme:payment`), or an owner it is mapped to. Only teams own namespaces, so users, other groups and ServiceAccounts are never bound by
  `owned`. A new namespace labelled for a team is picked up on the persona's next reconcile.
- **`namespaces`** binds every member in each listed namespace.
- **`cluster`** binds every member cluster-wide, and takes only the `wxops:platform-*` roles: no persona gets a Kubernetes role across all namespaces.
- **Each role once per persona.** Changing a binding's role replaces its RoleBindings, because the role is part of their name.

See what a persona made:

```bash
kubectl get xpersona developers -o jsonpath='{range .status.bindings[*]}{.kind} {.namespace} {.name} -> {.role}{"\n"}{end}'
kubectl get rolebindings -A -l wxops.cloud/persona=developers
```

## Typical personas

| Persona | Members | Bindings |
|---|---|---|
| viewers | every team | `wxops:persona-viewers` in shared namespaces such as `observability` |
| developers | the product teams | `wxops:persona-developers`, `owned` |
| maintainers | each team's maintainers | `wxops:persona-owners`, `owned`, with an owner mapping per team |
| platform | the platform team | `wxops:persona-platform` in the platform's namespaces, and `wxops:platform-admin`, `cluster` |

Then check one request per persona with `kubectl auth can-i … --as=someone --as-group=<org>:<team>`, as the
[XPersona reference]({{ site.baseurl }}{% link docs/reference/xpersona.md %}#check-it) shows.
