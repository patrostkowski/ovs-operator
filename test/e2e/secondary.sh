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

# Checks that pods in labeled namespaces reach each other over ovs-net.
set -euo pipefail

# shellcheck source=test/e2e/lib.sh
source "$(dirname "$0")/lib.sh"

image="${OVS_IMG:-ovs-operator-ovs:dev}"
nad=ovs-net
ns_a=e2e-a
ns_b=e2e-b
ns_foreign=e2e-foreign
node_a="${nodes[-2]}"
node_b="${nodes[-1]}"

cluster_kc() { kubectl --context "kind-$cluster" "$@"; }
eventually() {
  local what="$1"; shift
  for _ in $(seq 60); do
    "$@" >/dev/null 2>&1 && return
    sleep 1
  done
  fail "timed out waiting for $what"
}
has_nad() { cluster_kc -n "$1" get net-attach-def "$nad"; }
conflict_events=(events -n default --field-selector "reason=NetworkAttachmentDefinitionConflict")
has_conflict_event() { [ -n "$(cluster_kc get "${conflict_events[@]}" -o name)" ]; }
no_nad() { ! has_nad "$1"; }

passed=false
cleanup() {
  [ "$passed" = true ] || stop_forwarding
  cluster_kc delete namespace "$ns_a" "$ns_b" "$ns_foreign" --ignore-not-found >/dev/null
  [ "$passed" = true ] || return 0
  for node in "${nodes[@]}"; do unlimit_bridge "$node"; done
}
trap cleanup EXIT

run_pod() {
  cluster_kc apply -f - >/dev/null <<YAML
apiVersion: v1
kind: Pod
metadata:
  name: $2
  namespace: $1
  annotations:
    k8s.v1.cni.cncf.io/networks: $nad
spec:
  nodeName: $3
  terminationGracePeriodSeconds: 0
  containers:
    - name: test
      image: $image
      command: [sleep, infinity]
YAML
}
net1_ip() { cluster_kc -n "$1" exec "$2" -- ip -4 -o addr show net1 | grep -oP 'inet \K[0-9.]+'; }
ping_from() { cluster_kc -n "$1" exec "$2" -- ping -q -I net1 -c 3 -W 2 -M do -s "$full_payload" "$3" >/dev/null; }

kc label node --all "$label=true" --overwrite >/dev/null
for ds in ovs ovs-cni kube-multus-ds whereabouts; do
  eventually "daemonset $ds" kc get ds "$ds"
  kc rollout status "ds/$ds" --timeout=180s >/dev/null || fail "$ds is not ready"
done
pass "ovs, ovs-cni, Multus and whereabouts are ready"

for node in "${nodes[@]}"; do
  limit_bridge "$node"
  check_no_relay "$node"
done
pass "no node relays broadcasts between tunnels (traced, no traffic sent)"

for ns in "$ns_a" "$ns_b"; do
  cluster_kc create namespace "$ns" >/dev/null
  cluster_kc label namespace "$ns" "$label=true" >/dev/null
  eventually "nad in $ns" has_nad "$ns"
done
pass "labeled namespaces get the NAD"

run_pod "$ns_a" pod-a1 "$node_a"
run_pod "$ns_a" pod-a2 "$node_a"
run_pod "$ns_b" pod-b "$node_b"
cluster_kc -n "$ns_a" wait --for=condition=Ready pod/pod-a1 pod/pod-a2 --timeout=120s >/dev/null
cluster_kc -n "$ns_b" wait --for=condition=Ready pod/pod-b --timeout=120s >/dev/null
a1="$(net1_ip "$ns_a" pod-a1)"; a2="$(net1_ip "$ns_a" pod-a2)"; b="$(net1_ip "$ns_b" pod-b)"
[ "$(printf '%s\n' "$a1" "$a2" "$b" | sort -u | wc -l)" = 3 ] || fail "duplicate IPs: $a1 $a2 $b"
pass "pods get unique IPs across nodes and namespaces: $a1 $a2 $b"

ping_from "$ns_a" pod-a1 "$a2" || fail "same node ping failed"
ping_from "$ns_a" pod-a1 "$b" || fail "cross node ping failed"
ping_from "$ns_b" pod-b "$a1" || fail "reverse cross node ping failed"
pass "pods ping each other on one node, and across nodes and namespaces, with 1450 byte packets"

cluster_kc -n "$ns_a" exec pod-a1 -- getent hosts kubernetes.default.svc.cluster.local >/dev/null || fail "cluster DNS broke"
pass "the default pod network still works"

cluster_kc -n "$ns_a" delete net-attach-def "$nad" >/dev/null
eventually "nad to be recreated" has_nad "$ns_a"
cluster_kc label namespace "$ns_a" "$label-" >/dev/null
eventually "nad to be deleted" no_nad "$ns_a"
pass "the NAD is recreated when deleted, and removed with the label"

cluster_kc delete "${conflict_events[@]}" >/dev/null
cluster_kc create namespace "$ns_foreign" >/dev/null
cluster_kc -n "$ns_foreign" apply -f - >/dev/null <<YAML
apiVersion: k8s.cni.cncf.io/v1
kind: NetworkAttachmentDefinition
metadata:
  name: $nad
spec:
  config: '{"cniVersion": "0.4.0", "type": "bridge"}'
YAML
cluster_kc label namespace "$ns_foreign" "$label=true" >/dev/null
eventually "conflict event" has_conflict_event
cluster_kc label namespace "$ns_foreign" "$label-" >/dev/null
sleep 3
[[ "$(cluster_kc -n "$ns_foreign" get net-attach-def "$nad" -o jsonpath='{.spec.config}')" == *'"bridge"'* ]] || fail "a foreign NAD was changed"
pass "a NAD the operator did not create is left alone"
passed=true
