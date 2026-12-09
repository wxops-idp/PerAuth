---
title: Quick start
parent: Getting started
nav_order: 4
description: "Build PerAuth from source, run it on a local control plane and declare a first persona."
---

# Quick start
{: .no_toc }

Build PerAuth from source and run it on a local control plane. Nothing is released yet, so building it is the only way to try it.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

## Requirements

| Tool | Version | Why |
|------|---------|-----|
| [Crossplane CLI](https://docs.crossplane.io/) | v2.5.0 | builds the project and runs the development control plane |
| Docker | recent | builds the functions; runs the kind cluster |
| Go | 1.26 or newer | runs the functions' unit tests |
| kubectl | matching your cluster | inspects what PerAuth creates |

The development control plane runs **Crossplane v2.5.0**.

## Build and run

```bash
git clone https://github.com/wxops-idp/PerAuth.git && cd PerAuth
make build   # the functions and the Configuration package, into _output/
make run     # a kind cluster with Crossplane and PerAuth installed; kubectl now points at it
make stop    # tear it down
```

`make run` also applies `deploy/`: the roles a persona binds, and the permission Crossplane needs to bind them.

## Your first persona

Label a namespace as a team's, declare a persona, and check what it may do:

```bash
kubectl create namespace payment-dev
kubectl label namespace payment-dev wxops.cloud/tenant-namespace=true wxops.cloud/owner=payment
kubectl apply -f examples/xpersona.yaml
kubectl wait --for=jsonpath='{.status.ready}'=true xpersona/developers
kubectl auth can-i create deployments -n payment-dev --as=someone --as-group=acme:payment   # yes
kubectl auth can-i get secrets -n payment-dev --as=someone --as-group=acme:payment          # no
```

Every field is on the [XPersona]({{ site.baseurl }}{% link docs/reference/xpersona.md %}) page.

To install it on a cluster you already run, see [Install on your cluster]({{ site.baseurl }}{% link docs/getting-started/install.md %}).

Next, the [walkthrough]({{ site.baseurl }}{% link docs/guides/walkthrough.md %}) follows one Gitea team through Dex, OpenBao and Kubernetes.

If something does not work, [troubleshooting]({{ site.baseurl }}{% link docs/troubleshooting.md %}) lists the problems met so far and their fixes.
