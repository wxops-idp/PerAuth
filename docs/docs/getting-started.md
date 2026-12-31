---
title: Getting started
description: "Try PerAuth on a local cluster or install it on your own, declare a first persona, then learn how it works."
nav_order: 2
has_children: true
has_toc: false
redirect_from:
  - /docs/getting-started/quick-start.html
  - /docs/getting-started/install.html
---

# Getting started
{: .no_toc }

Get PerAuth running, on a local cluster or on your own, and give a first team its access.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

## Choose your path

| You want to | Go to | You need |
|---|---|---|
| try PerAuth, or work on it | [Try it locally](#try-it-locally) | Docker, Go and the `crossplane` CLI |
| run it on a cluster you already have | [Install on your cluster](#install-on-your-cluster) | Kubernetes 1.30+ and `kubectl` |
| understand it first | [Learn more](#learn-more) | nothing |

Both paths end at [your first persona](#your-first-persona).

## Try it locally

This builds PerAuth from source and runs it on a kind cluster, with Crossplane v2.5.0.

| Tool | Version | Why |
|------|---------|-----|
| [Crossplane CLI](https://docs.crossplane.io/) | v2.5.0 | builds the project and runs the development control plane |
| Docker | recent | builds the functions; runs the kind cluster |
| Go | 1.26 or newer | runs the functions' unit tests |
| kubectl | matching your cluster | inspects what PerAuth creates |

```bash
git clone https://github.com/wxops-idp/PerAuth.git && cd PerAuth
make run     # builds PerAuth, then a kind cluster with Crossplane and PerAuth installed; kubectl now points at it
```

`make run` also applies `deploy/`: the roles a persona binds, and the permission Crossplane needs to bind them. When you are done, `make stop` tears the
cluster down.

Next: [your first persona](#your-first-persona).

## Install on your cluster

PerAuth is one Crossplane Configuration package and three cluster-wide manifests, applied with `kubectl`.

### Before you start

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

### What gets installed

| Piece | Source | What it is |
|---|---|---|
| The Configuration | `ghcr.io/wxops-idp/perauth:vX.Y.Z` | PerAuth's kinds and compositions. Crossplane installs its functions, pinned by digest, and provider-opentofu with it |
| Crossplane's permission | `deploy/crossplane.yaml` | lets Crossplane bind PerAuth's roles — and no other — and write admission policies and External Secrets objects |
| The persona roles | `deploy/roles.yaml` | `wxops:persona-viewers`, `-developers`, `-owners`, `-platform` and the platform roles a persona binds |
| The OpenTofu config | `deploy/opentofu.yaml` | the `ProviderConfig` `XScmConnection`'s discovery runs use; only for `XScmConnection` |

Order matters once: the `ProviderConfig`'s kind exists only after Crossplane has installed provider-opentofu, and your own `X*` resources only after
the Configuration is healthy.

### Install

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

### Check it

```bash
kubectl api-resources --api-group=wxops.cloud # show full of api installed in your cluster
kubectl get configuration perauth             # INSTALLED True, HEALTHY True
kubectl get xrd | grep wxops.cloud            # one per kind, all ESTABLISHED
kubectl get functions                         # PerAuth's functions, all HEALTHY
```

## Your first persona

On either cluster: label a namespace as a team's, declare a persona, and check what it may do. This is
[`examples/xpersona.yaml`](https://github.com/wxops-idp/PerAuth/blob/main/examples/xpersona.yaml), for the teams `payment` and `search` of an organisation
`acme`:

```bash
kubectl create namespace observability   # the persona also binds its members there
kubectl create namespace payment-dev
kubectl label namespace payment-dev wxops.cloud/tenant-namespace=true wxops.cloud/owner=payment
kubectl apply -f https://raw.githubusercontent.com/wxops-idp/PerAuth/main/examples/xpersona.yaml
kubectl wait --for=jsonpath='{.status.ready}'=true xpersona/developers --timeout=2m
kubectl auth can-i create deployments -n payment-dev --as=someone --as-group=acme:payment   # yes
kubectl auth can-i get secrets -n payment-dev --as=someone --as-group=acme:payment          # no
```

Then declare your own personas, policies and connections, from [`examples/`](https://github.com/wxops-idp/PerAuth/tree/main/examples) and the
[reference]({{ site.baseurl }}{% link docs/reference/index.md %}).

If something does not work, [troubleshooting]({{ site.baseurl }}{% link docs/troubleshooting.md %}) lists the problems met so far and their fixes.

## Upgrade and remove

**Upgrade**: read the release's notes, then set `PERAUTH_VERSION` to the new version and run the [install commands](#install) again.

**Remove**: delete your `X*` resources first, so Crossplane removes the RoleBindings and admission policies they made; then the Configuration, and the
manifests from `deploy/`.

## Learn more

Short pages, read in order:

| Page | What it covers |
|---|---|
| [What is PerAuth]({{ site.baseurl }}{% link docs/getting-started/what-is-perauth.md %}) | the three things PerAuth does, what stays yours, and what each kind gives you |
| [Architecture]({{ site.baseurl }}{% link docs/getting-started/architecture.md %}) | the pieces, how a login becomes access, what PerAuth works with and the versions tested |
| [Dex and Pinniped]({{ site.baseurl }}{% link docs/getting-started/dex-and-pinniped.md %}) | why the pair, the impersonation proxy, and how people, CI jobs and agents get in |
| [A day with PerAuth]({{ site.baseurl }}{% link docs/getting-started/a-day-with-perauth.md %}) | a platform engineer and a developer: what the developer may do, what they try to break, and what stops them |
| [How PerAuth compares]({{ site.baseurl }}{% link docs/getting-started/compare.md %}) | next to Dex, Pinniped, rbac-manager and Kyverno built by hand; pipelines, agents, short sessions, growth |

Then follow one Gitea team through Dex, OpenBao and Kubernetes in the [walkthrough]({{ site.baseurl }}{% link docs/guides/walkthrough.md %}).
