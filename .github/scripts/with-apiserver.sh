#!/usr/bin/env bash
# Run a command against a local Kubernetes API server, without containers, so
# that it also works on Windows and macOS runners:
#
#   .github/scripts/with-apiserver.sh go test -tags integration ./cluster
#
# Only etcd and kube-apiserver run: there are no nodes, and pods never start.
set -euo pipefail

SETUP_ENVTEST=v0.25.3
KUBERNETES=1.38.0

# The tools run on this machine even when the tests target another GOARCH.
assets=$(GOARCH='' go run "sigs.k8s.io/controller-runtime/tools/setup-envtest@$SETUP_ENVTEST" use "$KUBERNETES" -p path)
if command -v cygpath >/dev/null; then assets=$(cygpath -u "$assets"); fi

work=$(mktemp -d)
pids=()
cleanup() {
  status=$?
  if [[ "$status" -ne 0 ]]; then tail -n 20 "$work"/*.log || true; fi
  # Nothing here is worth a clean stop, and the API server would wait for etcd.
  kill -9 "${pids[@]}" 2>/dev/null || true
  wait 2>/dev/null || true
  rm -rf "$work" || true
}
trap cleanup EXIT

repo=$PWD
cd "$work" # relative paths below mean the same to bash and to Windows programs
openssl genrsa -out sa.key 2048 2>/dev/null
token=$(openssl rand -hex 16)
echo "$token,ci,ci,system:masters" >tokens.csv

"$assets/etcd" --data-dir etcd --listen-client-urls http://127.0.0.1:12379 \
  --advertise-client-urls http://127.0.0.1:12379 --listen-peer-urls http://127.0.0.1:0 >etcd.log 2>&1 &
pids+=($!)
"$assets/kube-apiserver" --etcd-servers http://127.0.0.1:12379 --cert-dir certs \
  --bind-address 127.0.0.1 --secure-port 16443 --service-cluster-ip-range 10.0.0.0/24 \
  --service-account-issuer https://localhost --service-account-key-file sa.key \
  --service-account-signing-key-file sa.key --disable-admission-plugins ServiceAccount \
  --authorization-mode RBAC --token-auth-file tokens.csv >apiserver.log 2>&1 &
pids+=($!)

cat >kubeconfig <<EOF
apiVersion: v1
kind: Config
current-context: ci
clusters: [{name: ci, cluster: {server: "https://127.0.0.1:16443", insecure-skip-tls-verify: true}}]
users: [{name: ci, user: {token: "$token"}}]
contexts: [{name: ci, context: {cluster: ci, user: ci}}]
EOF

for _ in $(seq 60); do
  if curl -fsk -H "Authorization: Bearer $token" https://127.0.0.1:16443/readyz >/dev/null; then ready=1; break; fi
  sleep 1
done
[[ "${ready:-}" ]] || { echo "the API server did not become ready" >&2; exit 1; }

KAI_TEST_KUBECONFIG="$(pwd -W 2>/dev/null || pwd)/kubeconfig"
export KAI_TEST_KUBECONFIG
cd "$repo"
"$@"
