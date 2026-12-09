---
title: Production mode
parent: Guides
nav_order: 2
description: "Real Kubernetes logins: Dex and Pinniped on HTTPS with cert-manager, the impersonation proxy, and RBAC and policies checked on real sessions."
---

# Production mode
{: .no_toc }

The [walkthrough]({{ site.baseurl }}{% link docs/guides/walkthrough.md %}) checks Kubernetes access with `kubectl --as`. Here people log in for real: Dex
and Pinniped run on HTTPS with certificates from cert-manager, a login becomes a Kubernetes session through Pinniped's impersonation proxy, and the same
personas and policies apply to that session. The password login used here needs no browser, so you can script it, as a CI job would.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

## How a login reaches Kubernetes

```mermaid
sequenceDiagram
  autonumber
  actor P as Person
  participant K as kubectl and pinniped CLI
  participant S as Pinniped Supervisor<br/>supervisor.$DOMAIN
  participant D as Dex<br/>dex.$DOMAIN
  participant G as Git host
  participant C as Pinniped Concierge
  participant X as Impersonation proxy<br/>hub-cp.$DOMAIN
  participant A as API server

  P->>K: kubectl get pods
  alt people: browser login
    K->>S: open the login page
    S->>D: upstream login
    D->>G: OAuth login
    G-->>D: who they are, their teams
  else tests and CI: password login
    K->>S: PINNIPED_USERNAME and PINNIPED_PASSWORD
    S->>D: password grant, with the Supervisor's client credential
    Note over D: a local user, XDexStaticPassword
  end
  D-->>S: ID token: email and groups
  S-->>K: a session: ID token and refresh token
  K->>S: token exchange for this cluster
  S-->>K: a token with audience hub-cluster
  K->>C: exchange the token
  Note over C: JWTAuthenticator checks the issuer and the audience
  C-->>K: a short-lived client certificate, about five minutes
  K->>X: the request, with that certificate
  X->>A: the same request, as the user with their groups
  Note over A: RBAC from XPersona, then admission from XPolicy
  A-->>P: allowed, or refused
```

What PerAuth provides along the way:

| Step | PerAuth's part |
|---|---|
| Dex's Git host login (browser) | `XScmConnection` discovers the teams, `XDexConnector` lets only those organisations in |
| The password grant (tests) | `XDexStaticPassword` — a local user with its groups, its password generated, never in Git |
| The Supervisor's client credential | `XDexClient` with `deliverTo.format: pinniped` — delivered into the Secret Pinniped reads; no secret is copied by hand |
| RBAC | `XPersona` — the RoleBindings for the groups in the token |
| Admission | `XPolicy` — the guardrails, checked after RBAC |

The certificate's short life is why a team change reaches an open session within about five minutes: the CLI then asks the Supervisor again, which
asks Dex, and the new groups arrive.

## Step 0: The cluster

Same as the walkthrough's step 0 — then, from the repository root, where every command on this page runs (the `make` targets need it):

```bash
# Step 0 - Walkthrough
make run
make lb traefik
export DOMAIN=$(make -s domain)
```

```bash
# Step 0 - Production
make tls                                  # cert-manager v1.19.2 and a private CA: ClusterIssuer wxops-idp-ca-issuer
make dex DEX_ISSUER=https://dex.$DOMAIN   # Dex's issuer on HTTPS (Traefik terminates TLS in front of it)
export WORK=$(mktemp -d)                  # the CA, kubeconfigs and session caches of the steps below — outside the repository, they hold tokens
```

> [!NOTE]
> `make production` does this step and the next two in one go — what CI runs before the real-session test
(`tests/session_test.go`), which logs people in exactly as step 3 does and checks the rows of steps 4 and 5.

## Step 1: Dex on HTTPS, its client and its users

```bash
envsubst < examples/production/01-dex-tls.yaml | kubectl apply -f -   # a certificate for dex.$DOMAIN and a websecure route
envsubst < examples/production/02-dex.yaml | kubectl apply -f -       # XDexConnection on https, XDexClient pinniped-supervisor
kubectl apply -f examples/production/03-users.yaml                    # XDexStaticPassword alice (acme:platform) and bob (acme:payment)
kubectl wait --for=jsonpath='{.status.ready}'=true xdexconnection/dex xdexstaticpassword/alice xdexstaticpassword/bob --timeout=5m

kubectl get secret -n cert-manager wxops-idp-ca-secret -o jsonpath='{.data.ca\.crt}' | base64 -d > $WORK/ca.crt
curl -s --cacert $WORK/ca.crt https://dex.$DOMAIN/.well-known/openid-configuration | jq -r .issuer   # https://dex.<domain>
```

The client stays not ready until the next step creates its namespace, `pinniped-supervisor`.

### If you ran the walkthrough first (Option) - If you want test login via browser

Dex's issuer is now `https://dex.$DOMAIN`, so the two applications that log in through Dex need to know.

**Gitea**: change the OAuth app's callback from `http://` to `https://dex.$DOMAIN/callback`. You can change by

- In Gitea's web interface — Settings → Applications → `dex` — the app keeps its client secret, and nothing else changes.
- Through the API, find the app's ID first; an update through the API
[always issues a new client secret](https://docs.gitea.com/api/1.25/operations/user-update-oauth2-application/) and the old one stops working, so the
last commands store the new one where Dex reads it:

```bash
gitea() { kubectl exec -n gitea deploy/gitea -- gitea "$@"; }
ADMIN=$(gitea admin user generate-access-token --username gitea-admin --token-name production --scopes all --raw)
api() { curl -sf -X "$1" -H "Authorization: token $ADMIN" -H 'Content-Type: application/json' "http://gitea.$DOMAIN/api/v1$2" ${3:+-d "$3"}; }

ID=$(api GET /user/applications/oauth2 | jq -r '.[] | select(.name == "dex") | .id')
APP=$(api PATCH /user/applications/oauth2/$ID "$(jq -n --arg callback "https://dex.$DOMAIN/callback" \
  '{name: "dex", redirect_uris: [$callback], confidential_client: true}')")
kubectl create secret generic gitea-oauth -n gitea --dry-run=client -o yaml \
  --from-literal=client-id="$(echo "$APP" | jq -r .client_id)" --from-literal=client-secret="$(echo "$APP" | jq -r .client_secret)" \
  | kubectl apply -f -
kubectl wait --for=jsonpath='{.status.ready}'=true xdexconnector/gitea --timeout=5m
```

**OpenBao**: the same login, now over HTTPS, trusting the private CA from above by changin `oidc_discovery_url` and `oidc_discovery_ca_pem`:

```bash
bao() { kubectl exec -i -n openbao openbao-0 -- env BAO_TOKEN=root bao "$@"; }
bao write auth/oidc/config \
  oidc_discovery_url="https://dex.$DOMAIN" \
  oidc_discovery_ca_pem="$(cat $WORK/ca.crt)" \
  default_role=platform \
  oidc_client_id="$(kubectl get secret -n openbao openbao-oidc -o jsonpath='{.data.client-id}' | base64 -d)" \
  oidc_client_secret="$(kubectl get secret -n openbao openbao-oidc -o jsonpath='{.data.client-secret}' | base64 -d)"
```

## Step 2: Pinniped

```bash
make pinniped     # the wxops/pinniped chart with deploy/pinniped/values.yaml, for $DOMAIN
kubectl wait --for=jsonpath='{.status.ready}'=true xdexclient/pinniped-supervisor --timeout=5m
kubectl get secret -n pinniped-supervisor pinniped-supervisor-client-credentials -o jsonpath='{.type}'   # secrets.pinniped.dev/oidc-client
kubectl get oidcidentityprovider -n pinniped-supervisor dex -o jsonpath='{.status.phase}'                 # Ready
kubectl get credentialissuer -o jsonpath='{range .items[0].status.strategies[*]}{.type} {.status}{"\n"}{end}'
```

```bash
KubeClusterSigningCertificate Success
ImpersonationProxy Success
```

>[!IMPORTANT]
> On kind both strategies work: the Concierge can also hand out client certificates signed by the cluster's own CA. The kubeconfig below asks for the impersonation proxy explicitly, so sessions go through it — as on a managed cluster, where it is the only option.

## Step 3: Log in

One kubeconfig per person, each with its own session cache — a shared cache would reuse one person's session for another:

```bash
for u in alice bob; do
  pinniped get kubeconfig --concierge-mode ImpersonationProxy --upstream-identity-provider-flow cli_password \
    --oidc-session-cache "$WORK/$u-sessions.yaml" --credential-cache "$WORK/$u-credentials.yaml" > $WORK/$u.kubeconfig
done
password() { kubectl get secret -n wxops-platform user-$1-1 -o jsonpath='{.data.password}' | base64 -d; }
login() { u=$1; shift; PINNIPED_USERNAME=$u@example.com PINNIPED_PASSWORD="$(password $u)" kubectl --kubeconfig $WORK/$u.kubeconfig "$@"; }

login bob auth whoami
```

```
Username   bob@example.com
Groups     [acme:payment system:authenticated]
```

> [!IMPORTANT]
> The kubeconfig's server is `https://hub-cp.$DOMAIN`, the proxy. For a person at a terminal, leave out `--upstream-identity-provider-flow`: the login then opens a browser, and through Dex's Gitea connector the groups come from Gitea's teams. You can check them at `kubeconfig` generated by `pinniped`

## Step 4: Access on real sessions

The walkthrough's personas and guardrail, then the same checks as there, without `--as`:

```bash
kubectl apply -f examples/walkthrough/06-access.yaml
kubectl create deployment ledger -n payment-dev --image=busybox:1.37 -- sleep 3600
kubectl label deployment ledger -n payment-dev wxops.cloud/protected=true

login bob create deployment probe -n payment-dev --image=busybox:1.37 --dry-run=server   # created — payment owns payment-dev
login bob create deployment probe -n kube-system --image=busybox:1.37 --dry-run=server   # forbidden
login bob delete deployment ledger -n payment-dev --dry-run=server                       # denied by ValidatingAdmissionPolicy wxops-protected
login bob create rolebinding me -n payment-dev --clusterrole=cluster-admin --user=bob@example.com --dry-run=server   # forbidden
login alice get xpersonas                                                                # payment, platform
login alice delete deployment ledger -n payment-dev --dry-run=server                     # deleted (server dry run) — platform is exempt
```

Kubernetes' refusals end with `decision made by impersonation-proxy.concierge.pinniped.dev`: the request went through the proxy.

## Step 5: Taking someone out

Change bob's groups — on Gitea, remove him from the team; here, edit his `XDexStaticPassword`:

```bash
kubectl patch xdexstaticpassword bob --type=merge -p '{"spec":{"groups":["acme:former-staff"]}}'
```

Measured on kind: a **new login** carries the new groups as soon as Dex restarts with them (seconds), and is refused in `payment-dev`. A session that
is **already open** keeps its old groups until Pinniped refreshes it — about five minutes. Plan offboarding around that window, or shorten it.

> [!NOTE]
> To see the change at once, start a new session: bob's kubeconfig reuses his open session from step 3, so `whoami` still shows `acme:payment` for up
> to five minutes. Delete his session and credential caches, then log in again:
>
> ```bash
> rm -f "$WORK/bob-sessions.yaml" "$WORK/bob-credentials.yaml"
> login bob auth whoami                                                                  # Groups [acme:former-staff system:authenticated]
> login bob create deployment probe -n payment-dev --image=busybox:1.37 --dry-run=server   # forbidden
> ```

## Towards production

- **Your own CA, or a public one**: replace `deploy/tls/ca.yaml` with your issuer. Whatever signs Dex's certificate must be trusted by the Supervisor
  (`certificateAuthorityData` in `deploy/pinniped/values.yaml`) and by OpenBao or any other client of Dex.
- **People log in through the browser** (`browser_authcode`): Pinniped → Dex → your Git host, with their teams as groups. The password grant used
  above is for tests and pipelines only: set `allowPasswordGrant: false` in `deploy/pinniped/values.yaml` and drop `oauth2.passwordConnector` from
  `deploy/dex/values.yaml` — both charts' defaults. [Dex and Pinniped]({{ site.baseurl }}{% link docs/getting-started/dex-and-pinniped.md %}#browser-by-default-passwords-for-pipelines-and-agents)
  lists the values, and why both must stay off where only people log in.
- **The impersonation proxy** is the cluster's front door: expose `hub-cp` only where people log in from.
- **Your secret backend**: the OpenBao in dev mode here is test setup. PerAuth needs a `ClusterSecretStore` that External Secrets Operator can push to and
  read from — OpenBao or Vault, run the way you run it; name it in `XDexConnection`'s `spec`.

## Clean up

```bash
make stop && docker rm -f cloud-provider-kind
rm -rf "$WORK"   # the session caches hold tokens
```
