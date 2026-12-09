---
title: Labels and names
parent: Reference
nav_order: 8
description: "Every label PerAuth reads or writes, the names it gives the objects it makes, and how to check a cluster for a clash before installing."
---

# Labels and names
{: .no_toc }

Every label PerAuth reads or writes starts with `wxops.cloud/`, every object it names starts with `wxops`, and every refusal from one of its policies
starts with `perauth:`. Use this page to see what PerAuth made, and to check that nothing else in your cluster already uses the same keys or names.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

## Labels you set

PerAuth reads these; you, or your GitOps repository, put them on the objects.

| Label | On | Value | What reads it |
|---|---|---|---|
| `wxops.cloud/tenant-namespace` | Namespace | `"true"` | marks a team's namespace: an `XPersona` binding with `scope: owned` only looks at these, and `owner-stamp` only acts in them |
| `wxops.cloud/owner` | Namespace | the owning team's name without its organisation: `payment` for `acme:payment` | `scope: owned` bindings; `owner-seal` uses it for an object without an owner of its own; `owner-stamp` copies it onto new objects |
| `wxops.cloud/owner` | any object | the same | `owner-seal` checks it against the caller's teams; `sa-guard` checks a ServiceAccount's against the caller's teams |
| `wxops.cloud/environment` | Namespace | any name, such as `prod` | `env-gate` guards the namespaces whose environment it lists |
| `wxops.cloud/protected` | any object | `"true"` | `protected` refuses changing or deleting the object |
| `wxops.cloud/aggregate-to-<role>` | ClusterRole | `"true"` | Kubernetes adds the ClusterRole's rules to PerAuth's role — see [Personas and roles]({{ site.baseurl }}{% link docs/guides/personas.md %}#add-to-a-role) |

`<role>` is one of `persona-viewers`, `persona-developers`, `persona-owners`, `persona-platform`, `platform-view` and `platform-admin`.

A team's namespace carries the first two together:

```yaml
apiVersion: v1
kind: Namespace
metadata:
  name: payment-dev
  labels:
    wxops.cloud/tenant-namespace: "true"
    wxops.cloud/owner: payment
    wxops.cloud/environment: dev       # only where env-gate is used
```

With the `namespace-guard` policy, only the platform team may change a Namespace's `owner`, `tenant-namespace` and `environment` labels; other labels
stay open.

## Labels PerAuth writes

On everything it makes, so you can find it:

| Label | On | Value |
|---|---|---|
| `wxops.cloud/persona` | RoleBindings, ClusterRoleBindings | the `XPersona`'s name |
| `wxops.cloud/policy` | ValidatingAdmissionPolicies, their bindings, Kyverno policies | the `XPolicy`'s name |
| `wxops.cloud/template` | the same | the `XPolicy`'s template, such as `protected` |
| `wxops.cloud/scm-connection` | OpenTofu `Workspace`s | the `XScmConnection`'s name |
| `wxops.cloud/owner` | objects created without an owner, in a tenant namespace | the namespace's owner — only with the `owner-stamp` policy |

Crossplane adds its own to every object a kind composes: the label `crossplane.io/composite`, the name of the `X*` resource that made it, and the
annotation `crossplane.io/composition-resource-name`. PerAuth sets no annotations of its own.

## See what PerAuth made

```bash
kubectl get ns -L wxops.cloud/owner,wxops.cloud/tenant-namespace,wxops.cloud/environment   # who owns which namespace
kubectl get rolebindings -A -l wxops.cloud/persona                                         # every binding a persona made
kubectl get clusterrolebindings -l wxops.cloud/persona
kubectl get rolebindings -A -l wxops.cloud/persona=developers                              # one persona's
kubectl get validatingadmissionpolicies -l wxops.cloud/policy -L wxops.cloud/template        # every guardrail, with its template
kubectl get workspaces.opentofu.upbound.io -l wxops.cloud/scm-connection                    # the Git host discovery runs
kubectl get all,rolebindings -A -l crossplane.io/composite=developers                       # anything one X* resource made
```

A request refused by a PerAuth policy says so: its message starts with `perauth:`, then names the rule — for example
`perauth: this object is protected (wxops.cloud/protected) — the platform team changes it`.

## Names PerAuth uses

| Object | Name | Made by |
|---|---|---|
| ClusterRoles | `wxops:persona-viewers`, `-developers`, `-owners`, `-platform`; `wxops:platform-view`, `wxops:platform-admin` | `deploy/roles.yaml` |
| ClusterRoles, the pieces | `wxops:piece:*` — yours too, by convention | `deploy/roles.yaml`, and you |
| ClusterRole, Crossplane's permission | `wxops:crossplane:perauth` | `deploy/crossplane.yaml` |
| RoleBindings, ClusterRoleBindings | `wxops-<persona>-<role without "wxops:">`, such as `wxops-developers-persona-developers` | `XPersona` |
| ValidatingAdmissionPolicy and its binding, or the Kyverno policy | `wxops-<XPolicy name>`, such as `wxops-protected` | `XPolicy` |
| OpenTofu `Workspace`s | `<XScmConnection name>-<organisation>` | `XScmConnection` |
| OpenTofu `ProviderConfig` | `default` | `deploy/opentofu.yaml` |

PerAuth's own kinds all live in the API group `wxops.cloud`.

## Check a cluster before installing

Each command should print nothing. Anything it prints is already using a key or a name PerAuth relies on — find out what put it there first.

```bash
# Labels in the wxops.cloud/ prefix, on any namespace or ClusterRole
kubectl get ns,clusterroles -o json | jq -r '.items[] | select(.metadata.labels // {} | keys | any(startswith("wxops.cloud/"))) | "\(.kind)/\(.metadata.name)"'
# Objects with PerAuth's names
kubectl get clusterroles,clusterrolebindings,validatingadmissionpolicies -o name | grep -E '/wxops[:-]'
kubectl get rolebindings -A -o name | grep '/wxops-'
# Another project's OpenTofu config named default — only if you will use XScmConnection
kubectl get providerconfigs.opentofu.upbound.io default 2>/dev/null
# Another API in the group
kubectl api-resources --api-group=wxops.cloud
```

The OpenTofu `ProviderConfig` is the name most likely to be taken, since `default` is a common choice. If another project already has one, applying
`deploy/opentofu.yaml` replaces its configuration with PerAuth's — a Kubernetes state backend, as Secrets in `crossplane-system` — so agree on one
first.
