# The demo's shell, set up off camera. admin: make keeps its output in a log and prints one line. bob|alice: logged in through Pinniped first, so
# the recording shows only kubectl. Usage: source env.sh admin|bob|alice
demo_user=$1
demo_dir=${PERAUTH_DEMO_DIR:?build.sh sets it}
cd "${PERAUTH_ROOT:?build.sh sets it}"
if [ "$demo_user" = admin ]; then
  make() {
    [ "$1" = -s ] && { command make "$@"; return; }
    local start=$SECONDS
    if command make "$@" >>"$demo_dir/make.log" 2>&1; then
      printf '✓ done in %dm%02ds\n' $(((SECONDS - start) / 60)) $(((SECONDS - start) % 60))
    else
      echo "make $* failed" | tee "$demo_dir/failed"
      return 1
    fi
  }
  ip=$(kubectl get svc -n traefik traefik -o jsonpath='{.status.loadBalancer.ingress[0].ip}' 2>/dev/null) && [ -n "$ip" ] && export DOMAIN=$(command make -s domain)
else
  admin=${PERAUTH_ADMIN_KUBECONFIG:-${KUBECONFIG:-$HOME/.kube/config}}
  mkdir -p "$demo_dir/$demo_user"
  KUBECONFIG=$admin pinniped get kubeconfig --concierge-mode ImpersonationProxy --upstream-identity-provider-flow cli_password \
    --oidc-session-cache "$demo_dir/$demo_user/sessions.yaml" --credential-cache "$demo_dir/$demo_user/credentials.yaml" \
    > "$demo_dir/$demo_user/kubeconfig" 2>/dev/null
  export PINNIPED_USERNAME=$demo_user@example.com
  export PINNIPED_PASSWORD="$(KUBECONFIG=$admin kubectl get secret -n wxops-platform "user-$demo_user-1" -o jsonpath='{.data.password}' | base64 -d)"
  export KUBECONFIG=$demo_dir/$demo_user/kubeconfig
  kubectl auth whoami >/dev/null 2>&1   # the login itself, before the camera rolls
fi
PS1="$demo_user \$ "
clear
