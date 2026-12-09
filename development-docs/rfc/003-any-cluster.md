# RFC-003: PerAuth on any cluster, proven on cheap ones

## Status

Draft — 2026-12-04 · after the first release

## Summary

Make "runs on any cluster" a tested claim, not a kind one. What matters is a cluster whose API server flags nobody can change, as on every managed service:
Pinniped's impersonation proxy is the answer there, and PerAuth already uses it. Prove it on clusters that cost nothing or cents — k3s, Oracle Cloud's free
managed Kubernetes, an hourly-billed managed cluster before each release — never on AKS, GKE or EKS.

## Design

**What is kind-only today**, and what replaces it on a real cluster:

| kind (`make production`) | A real cluster |
|---|---|
| `make lb` (cloud-provider-kind) | the cluster's LoadBalancer — k3s ServiceLB, the cloud's own |
| `make traefik`, nip.io names | your ingress controller and DNS; the Supervisor and the proxy need **TLS passthrough** (Traefik `IngressRouteTCP`, a Gateway API `TLSRoute` in Passthrough mode) or a LoadBalancer Service of their own |
| `deploy/tls/ca.yaml`, a private CA | your `ClusterIssuer` (ACME/Let's Encrypt or your CA); the Supervisor trusts Dex through it |
| OpenBao in dev mode | OpenBao with storage and unseal — the operations guide, not this RFC |

`make production` keeps working for kind; for any other cluster it takes `DOMAIN`, `TLS_ISSUER` (default: the private CA) and an ingress choice, and the
production guide gains an "On your cluster" section with the same steps. The e2e suite already runs against the current kubeconfig context, so `make e2e` is
the check on every target.

**The targets**, cheapest first:

| Target | Cost | What it proves |
|---|---|---|
| k3s | free | Not kind: a real network, real DNS and TLS. k3s runs its controller manager inside the k3s process, so the Concierge's certificate strategy should fail and the proxy is the only way — as on a managed cluster |
| Oracle Cloud Always Free: OKE basic cluster, Ampere A1 nodes | free | A managed control plane, arm64 nodes. PerAuth's functions already build for arm64 (`crossplane-project.yaml`); every other image in the stack must too |
| DigitalOcean, Civo or Linode: free control plane, nodes billed hourly | cents per run | x86 managed Kubernetes. A script creates the cluster, runs `make production && make e2e`, and deletes the cluster in a trap — run before each release |

A "Tested on" table in the production guide records each target, its Kubernetes version and the date it last passed. Nothing in the API changes.

**Out of scope:** AKS, GKE, EKS (listed as untested until someone runs them; contributions welcome), installing the cluster itself, OpenBao production setup.

## Rollout

- [ ] `make production` with `DOMAIN`, `TLS_ISSUER` and an ingress choice; the guide's "On your cluster" section.
- [ ] k3s: the full production guide and `make e2e` green; the CredentialIssuer's strategies recorded.
- [ ] Every image of the stack checked for arm64 (Dex, OpenBao, ESO, Reloader, Pinniped, provider-kubernetes, provider-opentofu, Gitea, Kyverno).
- [ ] OKE Always Free: the same, on arm64.
- [ ] The hourly-cluster script, with the cluster deleted on any exit; one green run before the first release.
- [ ] "Tested on" table in the production guide.

## Open questions

1. Which hourly provider — DigitalOcean, Civo or Linode? (The cheapest node that fits the stack, about 4 GB with Gitea.)
2. Does the hourly run belong in CI (cloud token as a repository secret, run on a tag) or stay a script run by hand?
3. Passthrough: Traefik only in `make production`, or a Gateway API `TLSRoute` too, so any Gateway implementation works?
