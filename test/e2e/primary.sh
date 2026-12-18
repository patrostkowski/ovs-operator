#!/bin/bash
# Copyright 2026 Patryk Rostkowski.
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

# Checks the cluster network when ovs-operator is the only CNI.
set -euo pipefail

# shellcheck source=test/e2e/lib.sh
source "$(dirname "$0")/lib.sh"

image=registry.k8s.io/e2e-test-images/agnhost:2.53
ns=e2e-primary
node_a="${nodes[-2]}"
node_b="${nodes[-1]}"
port=8080

tc() { kubectl --context "kind-$cluster" -n "$ns" "$@"; }
in_pod() { local pod="$1"; shift; tc exec "$pod" -- "$@"; }
fetch() { in_pod "$1" curl -sS -m 5 "$2"; }
pod_ip() { tc get pod "$1" -o jsonpath='{.status.podIP}'; }

passed=false
cleanup() {
  [ "$passed" = true ] || stop_forwarding
  kubectl --context "kind-$cluster" delete namespace "$ns" --ignore-not-found >/dev/null
  [ "$passed" = true ] || return 0
  for node in "${nodes[@]}"; do unlimit_bridge "$node"; done
}
trap cleanup EXIT

kc label node --all "$label=true" --overwrite >/dev/null
kc rollout status ds/ovs --timeout=120s >/dev/null
for node in "${nodes[@]}"; do
  limit_bridge "$node"
  check_no_relay "$node"
done
pass "no node relays broadcasts between tunnels (traced, no traffic sent)"

kubectl --context "kind-$cluster" wait --for=condition=Ready node --all --timeout=60s >/dev/null
kubectl --context "kind-$cluster" -n kube-system rollout status deploy/coredns --timeout=120s >/dev/null
pass "all nodes and CoreDNS are ready without another CNI"

kubectl --context "kind-$cluster" create namespace "$ns" >/dev/null
for pod in "a1 $node_a" "a2 $node_a" "b $node_b"; do
  read -r name node <<<"$pod"
  tc apply -f - >/dev/null <<YAML
apiVersion: v1
kind: Pod
metadata:
  name: $name
  labels: {app: web, pod: $name}
spec:
  nodeName: $node
  terminationGracePeriodSeconds: 0
  containers:
    - name: web
      image: $image
      args: [netexec, --http-port=$port]
      readinessProbe:
        httpGet: {path: /healthz, port: $port}
YAML
done
for target in a1 a2 b; do
  tc expose pod "$target" --name "only-$target" --port 80 --target-port "$port" --selector "pod=$target" >/dev/null
done
tc expose pod b --name node-port --type NodePort --port 80 --target-port "$port" --selector "pod=b" >/dev/null
tc wait --for=condition=Ready pod --all --timeout=180s >/dev/null
pass "pods start and kubelet probes reach them"

a1="$(pod_ip a1)"; a2="$(pod_ip a2)"; b="$(pod_ip b)"
for target in "$a2" "$b"; do
  seen="$(fetch a1 "http://$target:$port/clientip")" || fail "a1 cannot reach $target"
  [ "${seen%:*}" = "$a1" ] || fail "$target sees ${seen%:*} instead of the pod IP $a1"
done
seen="$(fetch b "http://$a1:$port/clientip")" || fail "b cannot reach a1"
[ "${seen%:*}" = "$b" ] || fail "a1 sees ${seen%:*} instead of the pod IP $b"
pass "pods reach each other on one node and across nodes, with their real IPs"

size="$(fetch a1 "http://$b:$port/shell?cmd=head+-c+200000+/dev/zero+|+base64+-w0" | wc -c)"
[ "$size" -gt 200000 ] || fail "large response was cut to $size bytes"
pass "large responses cross nodes"

for target in a1 a2 b; do
  for _ in 1 2 3; do
    host="$(fetch a1 "http://only-$target/hostname")" || fail "a1 cannot reach Service only-$target"
    [ "$host" = "$target" ] || fail "Service only-$target answered as $host"
  done
done
pass "Services work by DNS name: same node, other node and back to the same pod"

in_pod a1 curl -sSk -m 5 -o /dev/null https://kubernetes.default.svc/healthz || fail "pod cannot reach the API server"
in_pod a1 curl -sS -m 10 -o /dev/null https://registry.k8s.io/v2/ || fail "pod cannot reach the internet"
pass "pods reach the API server and the internet"

node_port="$(tc get svc node-port -o jsonpath='{.spec.ports[0].nodePort}')"
cluster_ip="$(tc get svc only-b -o jsonpath='{.spec.clusterIP}')"
for url in "http://$b:$port" "http://$a1:$port" "http://$cluster_ip" "http://127.0.0.1:$node_port"; do
  docker exec "$node_a" curl -sS -m 5 -o /dev/null "$url/hostname" || fail "node $node_a cannot reach $url"
done
node_a_ip="$(kc get node "$node_a" -o jsonpath='{.status.addresses[?(@.type=="InternalIP")].address}')"
docker exec "$node_b" curl -sS -m 5 -o /dev/null "http://$node_a_ip:$node_port/hostname" || fail "NodePort through another node failed"
pass "nodes reach pods, Services and NodePorts"
passed=true
