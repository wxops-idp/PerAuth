---
title: Home
layout: default
nav_order: 1
permalink: /
description: "PerAuth turns your SCM teams into Kubernetes access: personas, bindings and guardrails, declared as Crossplane resources."
---

<div class="brand-hero">
  <img src="{{ '/assets/images/logo.png' | relative_url }}" alt="{{ site.title }} logo">
  <div>
    <h1>{{ site.title }}</h1>
    <p class="brand-tagline">{{ site.tagline }}</p>
    <a href="{{ site.baseurl }}{% link docs/getting-started.md %}" class="btn btn-primary fs-5 mr-2">Get started</a>
    <a href="{{ site.baseurl }}{% link docs/reference/index.md %}" class="btn fs-5 mr-2">Reference</a>
    <a href="{{ site.repo_url }}" class="btn fs-5">GitHub</a>
  </div>
</div>

<p class="brand-badges">
  <a href="https://github.com/wxops-idp/PerAuth/actions/workflows/ci.yaml"><img alt="CI" src="https://github.com/wxops-idp/PerAuth/actions/workflows/ci.yaml/badge.svg?branch=main"></a>
  <a href="https://github.com/wxops-idp/PerAuth/actions/workflows/e2e.yaml"><img alt="E2E" src="https://github.com/wxops-idp/PerAuth/actions/workflows/e2e.yaml/badge.svg?branch=main"></a>
  <a href="https://github.com/wxops-idp/PerAuth/actions/workflows/ci.yaml"><img alt="Coverage" src="https://img.shields.io/endpoint?url=https://wxops-idp.github.io/PerAuth/badges/coverage.json"></a>
  <a href="https://github.com/wxops-idp/PerAuth/releases/latest"><img alt="Release" src="https://img.shields.io/github/v/release/wxops-idp/PerAuth?include_prereleases&sort=semver"></a>
  <a href="https://github.com/wxops-idp/PerAuth/actions/workflows/pages.yml"><img alt="Docs" src="https://github.com/wxops-idp/PerAuth/actions/workflows/pages.yml/badge.svg?branch=main"></a>
  <a href="https://github.com/wxops-idp/PerAuth/blob/main/LICENSE"><img alt="License" src="https://img.shields.io/github/license/wxops-idp/PerAuth"></a>
</p>

PerAuth (*Persona Auth* and *Periodic Auth*) is the identity and access control plane for Kubernetes.

Its name reads two ways:
- *Persona Auth*, because your teams become personas and personas get access.
- *Periodic Auth*, because access in Kubernetes lives for a period — a login lasts only as long as its Pinniped session, and an `XPolicy` exemption ends at its `until` time.

## What it does

Your Git host's teams decide who logs in to Kubernetes and what they may do there — three things, and nothing else:

<div class="brand-cards">
  <a class="brand-card" href="{{ site.baseurl }}{% link docs/reference/xdexconnector.md %}">
    <strong>Authentication</strong>
    <span>People log in through Dex and Pinniped with their Git teams as groups; every application gets the same login, with no secret copied by hand.</span>
  </a>
  <a class="brand-card" href="{{ site.baseurl }}{% link docs/reference/xpersona.md %}">
    <strong>Authorization</strong>
    <span>Personas collect teams, users and agents, and bind each to the roles it gets — in the namespaces the team owns, or where you list.</span>
  </a>
  <a class="brand-card" href="{{ site.baseurl }}{% link docs/reference/xpolicy.md %}">
    <strong>Validation policies</strong>
    <span>Guardrails refuse what roles alone cannot express — written once in CEL, enforced as ValidatingAdmissionPolicies or Kyverno policies.</span>
  </a>
</div>

## How it fits together

Everything is a resource in the `wxops.cloud` API group, kept in step by Crossplane: you declare who belongs to a persona and what it may do, and PerAuth
creates the RoleBindings and admission policies. Your secret backend, ingress, certificates and Git host stay yours.

![PerAuth: from the Git host's teams to Kubernetes authentication, authorization and validation policies]({{ '/assets/images/perauth-general.png' | relative_url }})

Solid lines are a request at runtime; blue dashed lines are what PerAuth generates — the roles, the admission policies and the secret sync;
black dashed lines are logins and secret sync between tools.

![PerAuth from nothing: make run, production mode, Gitea's teams, then Bob's and Alice's requests checked by RBAC and guardrails]({{ '/assets/images/perauth-demo.gif' | relative_url }})

From a new kind cluster to Bob's and Alice's requests, every command real: the diagram builds up as each command finishes, then follows each request
to its answer.

- [Architecture]({{ site.baseurl }}{% link docs/getting-started/architecture.md %}) — the pieces, how a login becomes access, and what PerAuth works with.
- [A day with PerAuth]({{ site.baseurl }}{% link docs/getting-started/a-day-with-perauth.md %}) — what a developer may do, what they try to break, and what stops them.
- [Personas and roles]({{ site.baseurl }}{% link docs/guides/personas.md %}) — how a persona becomes RoleBindings, and how the roles grow by aggregation.
- [How PerAuth compares]({{ site.baseurl }}{% link docs/getting-started/compare.md %}) — next to Dex, Pinniped, rbac-manager and Kyverno built by hand.
- [Policies in practice]({{ site.baseurl }}{% link docs/guides/policies.md %}) — what each guardrail stops, for whom, and when to use it.
- [Getting started]({{ site.baseurl }}{% link docs/getting-started.md %}) — try it on kind or install it on your cluster, then declare a first persona.
- [Walkthrough]({{ site.baseurl }}{% link docs/guides/walkthrough.md %}) — one Gitea team through Dex, OpenBao and Kubernetes, on kind.
- [Dex and Pinniped]({{ site.baseurl }}{% link docs/getting-started/dex-and-pinniped.md %}) — why the pair, the impersonation proxy, and how people, CI jobs and agents get in.
- [Production mode]({{ site.baseurl }}{% link docs/guides/production.md %}) — real logins over HTTPS through Pinniped's impersonation proxy.
- [Troubleshooting]({{ site.baseurl }}{% link docs/troubleshooting.md %}) — warnings, and the problems met so far with their fixes.
