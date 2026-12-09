---
title: Reference
description: "One page per PerAuth kind: what it does, its fields, an example and its status."
nav_order: 4
has_children: true
permalink: /docs/reference/
---

# Reference

One page per kind, all in the `wxops.cloud` API group. Each page has an example to start from, then every field: its format, the values it
takes, what it is, and where PerAuth writes it. Search a page for a field's name, such as `redirectURIs`.

The same descriptions are in the cluster:

```bash
kubectl explain xdexclient.spec --recursive     # every field of a kind
kubectl explain xdexclient.spec.redirectURIs    # one field: format, values and description
```

`kubectl explain` also lists `spec.crossplane`: Crossplane's own settings for choosing a composition. PerAuth has one composition per kind, so leave it out.

- **[XPersona]({{ site.baseurl }}{% link docs/reference/xpersona.md %})** — who belongs to a persona (teams, users, agents) and the roles it gets, where.
- **[XPolicy]({{ site.baseurl }}{% link docs/reference/xpolicy.md %})** — a guardrail, rendered as a ValidatingAdmissionPolicy or a Kyverno policy.
- **[XScmConnection]({{ site.baseurl }}{% link docs/reference/xscmconnection.md %})** — one Git host, read-only: the organisations and teams it finds.
- **[XDexConnection]({{ site.baseurl }}{% link docs/reference/xdexconnection.md %})** — one Dex, installed by the dexidp chart: where the kinds below write.
- **[XDexConnector]({{ site.baseurl }}{% link docs/reference/xdexconnector.md %})** — a login through a Git host, open only to the discovered teams.
- **[XDexClient]({{ site.baseurl }}{% link docs/reference/xdexclient.md %})** — an application that logs in through Dex, with its credential delivered.
- **[XDexStaticPassword]({{ site.baseurl }}{% link docs/reference/xdexstaticpassword.md %})** — a local user, for break-glass and sandboxes.

Across every kind: **[Labels and names]({{ site.baseurl }}{% link docs/reference/labels.md %})** — the labels PerAuth reads and writes, the names it uses, and a check for clashes before installing.
