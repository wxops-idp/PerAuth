#!/usr/bin/env bash
# Records the demo from nothing — a new kind cluster to Bob and Alice's requests — and builds perauth-demo.gif: story.py's diagram above each
# chapter's terminal. RECORD=0 re-composes the last recording without touching the cluster; FROM=n resumes recording at chapter n. See README.md.
set -euo pipefail
cd "$(dirname "$0")"
for tool in d2 vhs ttyd ffmpeg pinniped kubectl kind helm jq envsubst python3; do
  command -v "$tool" >/dev/null || { echo "missing: $tool" >&2; exit 1; }
done
RECORD=${RECORD:-1}
FROM=${FROM:-1}
CHAPTERS=10
export PERAUTH_ROOT=$(cd ../.. && pwd)
export PERAUTH_ADMIN_KUBECONFIG=${PERAUTH_ADMIN_KUBECONFIG:-${KUBECONFIG:-$HOME/.kube/config}}
export PERAUTH_DEMO_DIR=$PWD/out/shell
trap 'rm -rf "$PERAUTH_DEMO_DIR/bob" "$PERAUTH_DEMO_DIR/alice"' EXIT   # Pinniped's session caches hold tokens: never leave them behind

# Off camera, between chapters: Gitea's org and teams before 4; the password users and the protected Deployment before 6.
before() {
  case $1 in
    4) DOMAIN=$(make -C "$PERAUTH_ROOT" -s --no-print-directory domain) ./gitea.sh ;;
    6) kubectl apply -f "$PERAUTH_ROOT/examples/production/03-users.yaml" >/dev/null
       kubectl wait --for=jsonpath='{.status.ready}'=true xdexstaticpassword/alice xdexstaticpassword/bob --timeout=5m >/dev/null
       kubectl create deployment ledger -n payment-dev --image=busybox:1.37 -- sleep 3600 >/dev/null
       kubectl label deployment ledger -n payment-dev wxops.cloud/protected=true >/dev/null
       sleep 30   # Reloader restarts Dex for the new users
       kubectl rollout status -n wxops-platform deployment/dex --timeout=5m >/dev/null ;;
  esac
}

if [ "$RECORD" = 1 ] && [ "$FROM" = 1 ]; then
  if kind get clusters 2>/dev/null | grep -qx crossplane-perauth; then
    echo "the demo starts from nothing: delete the cluster first (make stop)" >&2; exit 1
  fi
  rm -rf out && mkdir -p out "$PERAUTH_DEMO_DIR"
  python3 -I story.py tapes
fi
python3 -I story.py frames   # every diagram state, before any recording: a D2 mistake fails here, not after ten minutes

for n in $(seq 1 $CHAPTERS); do
  if [ "$RECORD" = 1 ] && [ "$n" -ge "$FROM" ]; then
    before "$n"
    (cd "$PERAUTH_ROOT" && vhs "assets/demo/out/$n.tape" >/dev/null)
    [ ! -f "$PERAUTH_DEMO_DIR/failed" ] || { cat "$PERAUTH_DEMO_DIR/failed"; echo "see out/shell/make.log" >&2; exit 1; }
  fi
  python3 -I story.py scene "$n"
done
python3 -I story.py join
echo "perauth-demo.gif ($(du -h perauth-demo.gif | cut -f1)), $(ffprobe -v error -show_entries format=duration -of csv=p=0 out/perauth-demo.mp4 | cut -d. -f1)s — the full-size video is out/perauth-demo.mp4"
