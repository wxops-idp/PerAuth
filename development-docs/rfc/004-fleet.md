# RFC-004: One SCM organisation, many clusters

## Status

Draft — 2026-12-04 · after the first release

## Summary

One hub holds identity — the SCM connection, Dex, the Pinniped Supervisor — and any number of spokes trust it. Each spoke runs its own Concierge and
impersonation proxy, and its own personas and policies from Git. A person logs in once and reaches every cluster their teams allow; the hub is needed to log
in, never to serve a request. Names come from DNS, through a contract with MilkyDNS that neither project depends on.

## Design

**Who runs what**

| | Hub | Each spoke |
|---|---|---|
| Identity | `XScmConnection`, `XDex*`, Dex, Pinniped Supervisor, OpenBao | — |
| Login | the FederationDomain `https://supervisor.<hub zone>` | Concierge, impersonation proxy at `hub-cp.<cluster>.<zone>`, a JWTAuthenticator trusting the hub's Supervisor with audience `<cluster>` |
| Access | its own `XPersona`, `XPolicy` | its own `XPersona`, `XPolicy` — PerAuth's package with only those two kinds' prerequisites (Crossplane, the functions, `deploy/`) |

`XPersona` needs only the cluster's Namespaces and `XPolicy` only its personas, so a spoke renders its own RBAC and admission policies with no call to the
hub. Which personas and policies a cluster gets is decided where GitOps already decides it — one directory per cluster, or a shared base with overlays — so
**the API does not change**: no `clusters` field, no hub pushing objects into spokes. The audience per cluster means a token issued for one spoke is refused
by every other.

**When the hub is down**

| Keeps working | Stops |
|---|---|
| workloads, ServiceAccounts, RBAC, admission policies on every spoke | new logins; and open sessions within about five minutes, when Pinniped's credential needs the Supervisor to refresh |

So each spoke keeps a break-glass credential outside Pinniped (an admin kubeconfig held offline, or an `XDexStaticPassword` on a second, spoke-local
Supervisor — open question 2), and the hub's Dex and Supervisor run with more than one replica.

**The contract with MilkyDNS**

PerAuth and MilkyDNS are independent projects in the same API group; they meet through names, never through each other's kinds. The contract, kept in both
projects' docs:

1. **Names, not addresses.** PerAuth uses only `supervisor.<hub zone>`, `dex.<hub zone>` and `hub-cp.<cluster>.<zone>`. MilkyDNS promises they resolve from
   where people log in, and from every spoke to the hub.
2. **Who owns what.** MilkyDNS owns names, each cluster's mTLS gateway and TLS passthrough to the endpoints above. PerAuth owns the issuer, sessions, RBAC
   and policy. The proxy's and the Supervisor's TLS end at Pinniped, never at a gateway.
3. **Each works without the other.** PerAuth runs on ordinary DNS (nip.io on kind today); MilkyDNS runs with no PerAuth installed. A contract test runs
   PerAuth's fleet e2e on plain DNS, and again on MilkyDNS's names.
4. **Failure is stated.** The hub is watched, never on the request path — the table above, the same in MilkyDNS's docs.
5. **One cluster name.** A lowercase DNS label, the same in the DNS names, the JWTAuthenticator's audience, and MilkyDNS's records.

**Out of scope:** non-Kubernetes targets, a hub that proxies requests to spokes, moving RBAC from the hub into spokes, a portal listing the fleet.

## Rollout

- [ ] A spoke profile: `make spoke HUB=<hub zone> CLUSTER=<name>` — Concierge with the proxy and the hub's JWTAuthenticator, PerAuth without the Dex stack.
- [ ] Fleet e2e on two kind clusters on one runner: one login, `whoami` on both spokes, a persona present on one cluster only, a token for one cluster
      refused by the other.
- [ ] Hub-down: Dex and the Supervisor scaled to zero, the measured time until an open session stops, break-glass shown to work.
- [ ] Docs: a fleet guide with the contract; MilkyDNS links to it once it exists.

## Open questions

1. Personas per cluster through GitOps only, or later a `clusters` field if GitOps proves awkward?
2. Break-glass: an offline admin kubeconfig, or a spoke-local login that does not need the hub?
3. Does the hub also run workloads, or is it identity-only?
4. Should spokes read the SCM groups' discovery (`status.orgs`) from the hub, to warn when a persona names a team that does not exist?
