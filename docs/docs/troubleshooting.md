---
title: Troubleshooting
description: "Warnings to know before you start, and common problems with PerAuth — symptom, cause and fix."
nav_order: 5
---

# Troubleshooting
{: .no_toc }

Warnings to know before you start, then each problem as symptom, cause and fix — every one met while building and testing PerAuth.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

## Start here

Every PerAuth kind says what is wrong in its status. Ask it first:

```bash
kubectl get xpersona payment -o jsonpath='{.status.ready} {.status.syncMessage}{"\n"}'
kubectl describe xpersona payment        # events: what Crossplane could not create, and why
```

`ready: true` means what the kind declares is in force; `syncMessage` says in one line why it is not.

## Warnings

- **An open session outlives a team change by about five minutes.** Removing someone from a team stops new logins at once, but a session already open
  keeps its groups until Pinniped refreshes it. Plan offboarding around that window.
- **Guardrails never check non-SCM callers.** An administrator's client certificate or a ServiceAccount token passes every `XPolicy`. Keep those out of
  people's hands; people log in through Pinniped.
- **A Kyverno policy in `Deny` refuses whatever Kyverno cannot check.** If Kyverno is down, SCM users' writes are refused. Run Kyverno with more than
  one replica, or use the `vap` engine, which runs inside the API server.
- **`make dex DEX_ISSUER=…` changes the issuer for every client of Dex.** OAuth apps, OpenBao and Pinniped are all configured with it; change them
  together. Without `DEX_ISSUER`, `make dex` keeps the issuer Dex runs with.
- **The demo's OpenBao runs in dev mode and the demo allows password logins.** Both are test setup: in production, bring your own secret store and let
  people log in through the browser.

## Control plane

### A rerun of `make run` cannot find the package

**Symptom:** the second `make run` fails to pull PerAuth's package from the local registry.

**Cause:** `crossplane project run` reuses its registry container, which keeps serving the index it read first.

**Fix:** `make run` stops that container first; if you call `crossplane project run` yourself, run `docker stop crossplane-perauth-registry` before it.

### The Crossplane chart cannot be found

**Symptom:** `crossplane project run --crossplane-version=v2.5.0` pulls the chart, then fails to load it.

**Cause:** the CLI caches the chart as `crossplane-2.5.0.tgz` but looks for `crossplane-v2.5.0.tgz`.

**Fix:** give the chart version without the `v` — `CROSSPLANE_CHART_VERSION=2.5.0`, as the Makefile does.

### The control plane runs an older Kubernetes than you wanted

**Symptom:** `kubectl version` shows v1.34 although your `kind` makes v1.36 clusters.

**Cause:** the `crossplane` CLI has its own kind built in and always uses its default node image.

**Fix:** create the cluster yourself first — `kind create cluster --name crossplane-perauth --image kindest/node:v1.36.4` — and `make run` reuses it.

### `make domain` never returns

**Symptom:** `make traefik` or `make domain` waits forever.

**Cause:** Traefik's LoadBalancer Service has no IP: nothing on kind hands one out.

**Fix:** `make lb` first — it starts cloud-provider-kind beside the cluster.

## Personas and policies

### `kubectl auth can-i` says no right after applying a persona


**Cause:** the persona has not created its bindings yet.

**Fix:** `kubectl wait --for=jsonpath='{.status.ready}'=true xpersona/<name>`, then check again. A team owns a namespace only when the namespace is
labelled `wxops.cloud/tenant-namespace: "true"` and `wxops.cloud/owner: <team>` — check the labels if it stays no.

### The platform team is refused by a guardrail that exempts it

**Symptom:** `status.syncMessage` reads *exempt persona 'platform' not found or not ready — nobody is exempt until it exists*.

**Cause:** a policy whose persona does not exist, or has not resolved its members yet, fails stricter: it exempts nobody. `env-gate` and `exec-guard`
let nobody through in the same case.

**Fix:** create the persona or fix its name; the policy loosens by itself once the persona is ready.

### A request is refused, and you do not know by what

Read the refusal:

| The message says | Refused by | Look at |
|---|---|---|
| `… is forbidden: User "…" cannot …` | RBAC | the personas the caller's groups belong to — `kubectl auth whoami` shows the groups |
| `ValidatingAdmissionPolicy 'wxops-<name>' … denied request: perauth: …` | the `XPolicy` `<name>` | the policy's template; the text after `perauth:` says why |
| `… denied the request: …` mentioning `wxops-<name>` | the same, on the Kyverno engine | as above |

## Git host and Dex

### `XDexConnection` is not ready: the issuer does not match

**Symptom:** *Dex's issuer is http://…, not spec.issuer https://… — connectors would fail at login*.

**Cause:** `spec.issuer` and the issuer Dex runs with differ; logins would fail at the callback.

**Fix:** make them equal — set `spec.issuer` to Dex's issuer, or reinstall Dex with `make dex DEX_ISSUER=<issuer>`.

### OpenBao (or another app) refuses Dex's issuer

**Symptom:** *issuer did not match the issuer returned by provider, expected "http://dex.…" got "http://dex.wxops-platform.svc:5556"*.

**Cause:** the app reaches Dex at one URL, while Dex announces another issuer.

**Fix:** reinstall Dex with the issuer the app uses — `make dex DEX_ISSUER=<that URL>` — and keep `XDexConnection`'s `spec.issuer` the same.

### Login through the Git host ends in an error at Dex's callback


**Cause:** the OAuth app on the Git host registers a redirect URI other than Dex's callback.

**Fix:** register exactly `XDexConnection`'s `status.callbackURL` — `<issuer>/callback` — in the OAuth app. If the issuer changes, change the app too.

### A login fails right after a change, then works


**Cause:** every record change restarts Dex (Reloader); a login during the restart gets no answer.

**Fix:** wait for Dex — `kubectl rollout status -n wxops-platform deployment/dex` — and log in again.

### `XScmConnection` lists no teams


**Cause:** the token cannot read them. Gitea needs `read:organization` **and** `read:user`; GitHub needs `read:org`.

**Fix:** give the token those scopes; `status.syncMessage` names the org whose discovery failed.

### `XDexClient` stays not ready


**Cause:** the credential is delivered into `deliverTo.namespace`, which does not exist yet — for a Pinniped Supervisor, until Pinniped is installed.

**Fix:** create the namespace, or install the application; the client becomes ready by itself.

## Pinniped logins

### Requests do not go through the impersonation proxy

**Symptom:** the kubeconfig's server is the API server's address, not `https://hub-cp.<domain>`.

**Cause:** on kind the Concierge also hands out client certificates signed by the cluster's CA, and `pinniped get kubeconfig` prefers them.

**Fix:** generate the kubeconfig with `--concierge-mode ImpersonationProxy`. A refusal then ends with
`decision made by impersonation-proxy.concierge.pinniped.dev`.

### A script logs in as the wrong person


**Cause:** two kubeconfigs share Pinniped's session and credential caches, so the second login reuses the first.

**Fix:** give each person their own `--oidc-session-cache` and `--credential-cache` when generating the kubeconfig.

## Shell

### `bao write` fails with *invalid character '\\' after array element*


**Cause:** zsh's `url-quote-magic` escapes `]` and `}` that follow a URL on a pasted line, so the JSON breaks.

**Fix:** put each URL on its own line in the JSON, as the walkthrough does, or run the command from a script file.
