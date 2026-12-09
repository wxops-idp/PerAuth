#!/usr/bin/env bash
# Off-camera setup before chapter 4: the walkthrough's Gitea, with org acme, teams platform (alice) and payment (bob), Dex's OAuth app and PerAuth's
# read-only token. Needs DOMAIN; prints no secret.
set -euo pipefail
cd "$(dirname "$0")/../.."
envsubst < examples/walkthrough/01-gitea.yaml | kubectl apply -f - >/dev/null
kubectl rollout status -n gitea deploy/gitea --timeout=5m >/dev/null
until curl -sf "http://gitea.$DOMAIN/api/healthz" >/dev/null; do sleep 2; done

gitea() { kubectl exec -n gitea deploy/gitea -- gitea "$@"; }
gitea admin user create --username gitea-admin --password 'Walkthrough-admin-1' --email admin@example.com --admin --must-change-password=false >/dev/null
ADMIN=$(gitea admin user generate-access-token --username gitea-admin --token-name setup --scopes all --raw)
api() { curl -sf -X "$1" -H "Authorization: token $ADMIN" -H 'Content-Type: application/json' "http://gitea.$DOMAIN/api/v1$2" ${3:+-d "$3"}; }

api POST /orgs '{"username":"acme"}' >/dev/null
for u in alice bob; do
  api POST /admin/users "{\"username\":\"$u\",\"email\":\"$u@example.com\",\"password\":\"Walkthrough-$u-1\",\"must_change_password\":false}" >/dev/null
done
PLATFORM=$(api POST /orgs/acme/teams '{"name":"platform","permission":"read","units":["repo.code"]}' | jq .id)
PAYMENT=$(api POST /orgs/acme/teams '{"name":"payment","permission":"read","units":["repo.code"]}' | jq .id)
api PUT "/teams/$PLATFORM/members/alice" >/dev/null
api PUT "/teams/$PAYMENT/members/bob" >/dev/null
APP=$(api POST /user/applications/oauth2 "$(jq -n --arg callback "https://dex.$DOMAIN/callback" \
  '{name: "dex", redirect_uris: [$callback], confidential_client: true}')")

READ=$(gitea admin user generate-access-token --username gitea-admin --token-name perauth --scopes read:organization,read:user --raw)
kubectl create secret generic gitea-token -n gitea --from-literal=token="$READ" >/dev/null
kubectl create secret generic gitea-oauth -n gitea \
  --from-literal=client-id="$(echo "$APP" | jq -r .client_id)" --from-literal=client-secret="$(echo "$APP" | jq -r .client_secret)" >/dev/null
echo "Gitea: org acme, teams platform (alice) and payment (bob)"
