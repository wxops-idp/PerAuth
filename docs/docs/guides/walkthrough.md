---
title: Walkthrough
parent: Guides
nav_order: 1
description: "One Gitea team decides who logs in to OpenBao through Dex, and what they may do in Kubernetes — every PerAuth kind, end to end, on kind."
---

# Walkthrough
{: .no_toc }

Your Git host's teams decide everything: who logs in to OpenBao through Dex, and what they may do in Kubernetes. In about twenty minutes, on a local kind
cluster, you set up Gitea with two teams and see alice (team `platform`) get into OpenBao while bob (team `payment`) is refused, then see the same teams
become Kubernetes access, with a guardrail on top.
{: .fs-5 .fw-300 }

1. TOC
{:toc}

## What you need

The tools to [try PerAuth locally]({{ site.baseurl }}{% link docs/getting-started.md %}#try-it-locally), plus `helm`, `jq`, `envsubst` (gettext), `curl` and a browser.
Everything is reached at `http://<name>.wxops.<IP>.nip.io`: [nip.io](https://nip.io) turns a name into the IP inside it, and Traefik routes it. It is
plain HTTP — a local try, not production (see [Towards production](#towards-production)).

## Step 0: Setup The cluster

```bash
make run                                 # kind, Crossplane v2.5.0 and PerAuth
make lb traefik                          # a LoadBalancer for kind (cloud-provider-kind) and Traefik on it
export DOMAIN=$(make -s domain)          # e.g. wxops.172-18-0-5.nip.io
make dex DEX_ISSUER=http://dex.$DOMAIN   # OpenBao (dev mode), External Secrets Operator, Reloader, Dex, ClusterExternalSecret (Read Secret)
```

Every command on this page runs from the repository root: the `make` targets need it, and the files are under `examples/walkthrough/`.

`make lb` runs [cloud-provider-kind](https://github.com/kubernetes-sigs/cloud-provider-kind) as a Docker container beside the cluster; set
`CLOUD_PROVIDER_KIND_IMAGE` to use another build of it.

## Step 1: Gitea, and the teams

```bash
envsubst < examples/walkthrough/01-gitea.yaml | kubectl apply -f -    # Gitea at http://gitea.$DOMAIN
envsubst < examples/walkthrough/02-routes.yaml | kubectl apply -f -   # Dex and OpenBao at http://dex.$DOMAIN and http://openbao.$DOMAIN
kubectl rollout status -n gitea deploy/gitea
```

Now set Gitea up as an organisation would: 
- An org `acme`.
- Team `platform` with alice.
- Team `payment` with bob.
- The OAuth app Dex logs in through. PerAuth gets its own token, read-only.

```bash
# Create admin-user and setup account bob and alice, and them to acme org.
gitea() { kubectl exec -n gitea deploy/gitea -- gitea "$@"; }
gitea admin user create --username gitea-admin --password 'Walkthrough-admin-1' --email admin@example.com --admin --must-change-password=false
ADMIN=$(gitea admin user generate-access-token --username gitea-admin --token-name setup --scopes all --raw)
api() { curl -sf -X "$1" -H "Authorization: token $ADMIN" -H 'Content-Type: application/json' "http://gitea.$DOMAIN/api/v1$2" ${3:+-d "$3"}; }

api POST /orgs '{"username":"acme"}'
for u in alice bob; do
  api POST /admin/users "{\"username\":\"$u\",\"email\":\"$u@example.com\",\"password\":\"Walkthrough-$u-1\",\"must_change_password\":false}"
done
PLATFORM=$(api POST /orgs/acme/teams '{"name":"platform","permission":"read","units":["repo.code"]}' | jq .id)
PAYMENT=$(api POST /orgs/acme/teams '{"name":"payment","permission":"read","units":["repo.code"]}' | jq .id)
api PUT /teams/$PLATFORM/members/alice
api PUT /teams/$PAYMENT/members/bob

# Setup OAuth Application and PAT for help opentofu can discovery your org with READ ONLY
APP=$(api POST /user/applications/oauth2 "$(jq -n --arg callback "http://dex.$DOMAIN/callback" \
  '{name: "dex", redirect_uris: [$callback], confidential_client: true}')")

READ=$(gitea admin user generate-access-token --username gitea-admin --token-name perauth --scopes read:organization,read:user --raw)
kubectl create secret generic gitea-token -n gitea --from-literal=token="$READ"
kubectl create secret generic gitea-oauth -n gitea \
  --from-literal=client-id="$(echo "$APP" | jq -r .client_id)" --from-literal=client-secret="$(echo "$APP" | jq -r .client_secret)"
```

## Step 2: PerAuth reads the teams

```bash
envsubst < examples/walkthrough/03-scm.yaml | kubectl apply -f -
kubectl wait --for=jsonpath='{.status.ready}'=true xscmconnection/gitea --timeout=5m
kubectl get xscmconnection gitea -o jsonpath='{range .status.orgs[*].teams[*]}{.group}{"\n"}{end}'
```

```
acme:Owners
acme:payment
acme:platform
```

Each team is now a login group, `<org>:<team>`. PerAuth read them with the read-only token; it never writes to Gitea.

## Step 3: Dex logs people in with Gitea

```bash
envsubst < examples/walkthrough/04-dex.yaml | kubectl apply -f -
kubectl wait --for=jsonpath='{.status.ready}'=true xdexconnection/dex xdexconnector/gitea --timeout=5m
```

The connector is open only to those three teams, and gives each person their teams as groups. Dex restarts with it within a minute.

## Step 4: OpenBao logs in through Dex

```bash
envsubst < examples/walkthrough/05-openbao-client.yaml | kubectl apply -f -
kubectl wait --for=jsonpath='{.status.ready}'=true xdexclient/openbao --timeout=5m
```

The client's secret was generated by External Secrets Operator and delivered to `openbao/openbao-oidc`. Point OpenBao's OIDC login at Dex with it, and
let in only the group `acme:platform`:

```bash
# Enable oidc, configuration, create policy, and bound with claims.
bao() { kubectl exec -i -n openbao openbao-0 -- env BAO_TOKEN=root bao "$@"; }
bao auth enable oidc
bao write auth/oidc/config \
  oidc_discovery_url="http://dex.$DOMAIN" \
  default_role=platform \
  oidc_client_id="$(kubectl get secret -n openbao openbao-oidc -o jsonpath='{.data.client-id}' | base64 -d)" \
  oidc_client_secret="$(kubectl get secret -n openbao openbao-oidc -o jsonpath='{.data.client-secret}' | base64 -d)"
bao policy write platform - <<EOF
path "secret/*" { 
capabilities = ["create", "read", "update", "delete", "list"]
}
EOF
bao write auth/oidc/role/platform - <<EOF
{
  "role_type": "oidc",
  "bound_audiences": ["openbao"],
  "allowed_redirect_uris": [
    "http://openbao.$DOMAIN/ui/vault/auth/oidc/oidc/callback",
    "http://localhost:8250/oidc/callback"
  ],
  "user_claim": "email",
  "groups_claim": "groups",
  "oidc_scopes": "email,groups",
  "token_policies": ["platform"],
  "ttl": "1h",
  "bound_claims": {"groups": ["acme:platform"]}
}
EOF
bao kv put secret/demo message="only acme:platform reads this"
echo "http://openbao.$DOMAIN/ui"
```

> [!WARNING]
> In zsh, keep each URL on its own line as above: pasting a URL followed directly by `]` or `}` makes zsh insert backslashes into it (its
`url-quote-magic`), and OpenBao then fails with `invalid character '\\' after array element`.

Open that URL, choose **OIDC**, role `platform`, **Sign in with OIDC provider**, then **Log in with Gitea**:

- as `alice` / `Walkthrough-alice-1`: Gitea asks to authorize Dex once, then you are in OpenBao with the `platform` policy, and `secret/demo` is yours.
- as `bob` / `Walkthrough-bob-1` (a private window): Dex lets him in — `payment` is a discovered team — but OpenBao refuses him:
  `claim "groups" does not match any associated bound claim values`.

Nobody typed a group into OpenBao or Dex: the groups came from Gitea's teams.

## Step 5: The same teams in Kubernetes

```bash
kubectl apply -f examples/walkthrough/06-access.yaml
kubectl wait --for=jsonpath='{.status.ready}'=true xpersona/payment xpersona/platform xpolicy/protected --timeout=3m
kubectl create deployment ledger -n payment-dev --image=busybox:1.37 -- sleep 3600
kubectl label deployment ledger -n payment-dev wxops.cloud/protected=true
```

> [!NOTE]
> In this walkthrough, you won't actual login Kubernetes via Gitea, it just only for oidc authentication for 3rd party,e.g: OpenBao. For Kubernetes, you can use `--as` and `--as-group` instead for presenting your identity and persona to show [User Impersonation](https://kubernetes.io/docs/reference/access-authn-authz/user-impersonation/) when sent the request to Kubernetes. It's quite same activity compare with [Production Mode]({{ site.baseurl }}{% link docs/guides/production.md %}) with `Pinniped` as the Impersonate Proxy to let you login with actual OIDC providers (e.g: Gitea, GitHub, PasswordDB (Dex builtin), ...).

Team `payment` owns `payment-dev`; team `platform` manages PerAuth's kinds and may act in `payment-dev`; and a guardrail keeps everyone but the platform
team off anything labelled `wxops.cloud/protected: "true"`. Check it as bob and alice — `--as-group` stands in for the group their login carries:

```bash
bob=(--as=bob --as-group=acme:payment); alice=(--as=alice --as-group=acme:platform)
kubectl auth can-i create deployments -n payment-dev "${bob[@]}"     # yes — payment owns payment-dev
kubectl auth can-i create deployments -n kube-system "${bob[@]}"     # no
kubectl auth can-i list xpersonas "${alice[@]}"                      # yes — platform manages PerAuth
kubectl delete deployment ledger -n payment-dev --dry-run=server "${bob[@]}"
#   denied: perauth: this object is protected (wxops.cloud/protected) — the platform team changes it
kubectl delete deployment ledger -n payment-dev --dry-run=server "${alice[@]}"
#   deployment.apps "ledger" deleted (server dry run)
```

> [!NOTE]
> bob's role allows deleting Deployments in `payment-dev`; the policy is what stops him. See the RoleBindings PerAuth made with
`kubectl get rolebindings,clusterrolebindings -A -l crossplane.io/composite`.

## Towards production

- **TLS**: cert-manager and `websecure` IngressRoutes. Every caller must then trust the CA: Dex (it has no CA option for Gitea, so mount the CA into
  its pod), the OpenTofu Gitea provider behind `XScmConnection`, and OpenBao (`oidc_discovery_ca_pem`).
- **A real Kubernetes login**: a person's Dex token reaches the API server through [Pinniped](https://pinniped.dev) or the API server's own OIDC
  settings; the groups are the same `<org>:<team>`.
- **Secrets**: OpenBao out of dev mode, and the `vault-platform` store limited to the namespaces that need it.

## Clean up

```bash
make stop                           # the kind cluster
docker rm -f cloud-provider-kind    # the LoadBalancer beside it
```
