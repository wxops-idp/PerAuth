#!/bin/sh
# Configures the dev-mode OpenBao for the XDex* kinds: Kubernetes auth, the platform/ KV mount, and the role ESO signs in with. Safe to rerun.
set -eu
bao() { kubectl exec -n openbao openbao-0 -- env BAO_TOKEN=root bao "$@"; }
bao auth list | grep -q '^kubernetes/' || bao auth enable -path kubernetes/ kubernetes
bao write auth/kubernetes/config kubernetes_host="https://kubernetes.default.svc"
bao secrets list | grep -q '^platform/' || bao secrets enable -path platform/ -version=2 kv
printf '%s\n' 'path "platform/data/*" { capabilities = ["read", "list", "create", "update", "delete"] }' \
  'path "platform/metadata/*" { capabilities = ["read", "list", "create", "update", "delete"] }' |
  kubectl exec -i -n openbao openbao-0 -- env BAO_TOKEN=root bao policy write eso-platform-rw -
bao write auth/kubernetes/role/eso-platform-rw bound_service_account_names=external-secrets \
  bound_service_account_namespaces=external-secrets policies=eso-platform-rw ttl=1m
