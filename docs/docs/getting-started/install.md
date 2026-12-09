---
title: Install on your cluster
parent: Getting started
nav_order: 5
description: "Install PerAuth on a cluster you already run: the Configuration package and three manifests, applied with kubectl."
---

# Install on your cluster
{: .no_toc }

PerAuth is one Crossplane Configuration package and three cluster-wide manifests, applied with `kubectl`.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

## Before you start

- **Kubernetes 1.30 or newer** (ValidatingAdmissionPolicy) and **Crossplane v2.5 or newer**, installed with its default RBAC manager.

```bash
# By Helm
helm repo add crossplane https://charts.crossplane.io/stable
helm repo update
# Namespace should be `crossplane-system`, changing it can cause problems in setup another components
helm upgrade --install -n crossplane-system crossplane crossplane/crossplane \
--create-namespace --version 2.5.0 --wait
```

- **A PerAuth version**, `vX.Y.Z`, from the [releases](https://github.com/wxops-idp/PerAuth/releases). Every snippet below names it; change it in one
  place to upgrade.
- **What the kinds you use need**. `XPersona` and `XPolicy` need nothing more; the rest builds on tools you install and run yourself:

| You use | You also need |
|---|---|
| `XPersona`, `XPolicy` with `engine: vap` | nothing more |
| `XPolicy` with `engine: kyverno` | Kyverno |
| `XScmConnection` | the OpenTofu `ProviderConfig` below, and a read-only token for your Git host in a Secret |
| `XDex*` | External Secrets Operator, a `ClusterSecretStore` on your secret store, Reloader, and Dex from the W'xOps `dexidp` chart |
| real logins into Kubernetes | Pinniped from the W'xOps `pinniped` chart, with TLS — see [production mode]({{ site.baseurl }}{% link docs/guides/production.md %}) |

The versions each one is tested with are in [Architecture]({{ site.baseurl }}{% link docs/getting-started/architecture.md %}#integrations).

If the cluster already runs other tools, check that none uses the labels and names PerAuth relies on — the commands are in
[Labels and names]({{ site.baseurl }}{% link docs/reference/labels.md %}#check-a-cluster-before-installing).

## What gets installed

| Piece | Source | What it is |
|---|---|---|
| The Configuration | `ghcr.io/wxops-idp/perauth:vX.Y.Z` | PerAuth's kinds and compositions. Crossplane installs its functions, pinned by digest, and provider-opentofu with it |
| Crossplane's permission | `deploy/crossplane.yaml` | lets Crossplane bind PerAuth's roles — and no other — and write admission policies and External Secrets objects |
| The persona roles | `deploy/roles.yaml` | `wxops:persona-viewers`, `-developers`, `-owners`, `-platform` and the platform roles a persona binds |
| The OpenTofu config | `deploy/opentofu.yaml` | the `ProviderConfig` `XScmConnection`'s discovery runs use; only for `XScmConnection` |

Order matters once: the `ProviderConfig`'s kind exists only after Crossplane has installed provider-opentofu, and your own `X*` resources only after
the Configuration is healthy.

## Install

```bash
PERAUTH_VERSION=vX.Y.Z
DEPLOY=https://raw.githubusercontent.com/wxops-idp/PerAuth/$PERAUTH_VERSION/deploy

kubectl apply -f $DEPLOY/crossplane.yaml -f $DEPLOY/roles.yaml
kubectl apply -f - <<EOF
apiVersion: pkg.crossplane.io/v1
kind: Configuration
metadata:
  name: perauth
spec:
  package: ghcr.io/wxops-idp/perauth:$PERAUTH_VERSION
EOF
kubectl wait configuration/perauth --for=condition=Healthy --timeout=10m
kubectl apply -f $DEPLOY/opentofu.yaml   # only for XScmConnection
```

Then apply your personas, policies and connections, from [`examples/`](https://github.com/wxops-idp/PerAuth/tree/main/examples) and the
[reference]({{ site.baseurl }}{% link docs/reference/index.md %}).

## Check it

```bash
kubectl api-resources --api-group=wxops.cloud # show full of api installed in your cluster
kubectl get configuration perauth             # INSTALLED True, HEALTHY True
kubectl get xrd | grep wxops.cloud            # one per kind, all ESTABLISHED
kubectl get functions                         # PerAuth's functions, all HEALTHY
```

Then declare a first persona, as in the [quick start]({{ site.baseurl }}{% link docs/getting-started/quick-start.md %}#your-first-persona), and check it
with `kubectl auth can-i`.

## Upgrade and remove

**Upgrade**: read the release's notes, then set `PERAUTH_VERSION` to the new version and run the same commands again.

**Remove**: delete your `X*` resources first, so Crossplane removes the RoleBindings and admission policies they made; then the Configuration, and the
manifests from `deploy/`.
