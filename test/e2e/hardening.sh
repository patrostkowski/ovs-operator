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

# Checks restarts, repair, node removal and reboot on a primary mode cluster.
set -euo pipefail

# shellcheck source=test/e2e/lib.sh
source "$(dirname "$0")/lib.sh"

image="${OVS_IMG:-ovs-operator-ovs:dev}"
ns=e2e-hardening
stable="${nodes[-2]}"
victim="${nodes[-1]}"
log="$(mktemp)"

tc() { kubectl --context "kind-$cluster" -n "$ns" "$@"; }
eventually() {
  local what="$1" tries="$2"; shift 2
  for _ in $(seq "$tries"); do
    "$@" >/dev/null 2>&1 && return
    sleep 1
  done
  fail "timed out waiting for $what"
}

passed=false
cleanup() {
  [ "$passed" = true ] || stop_forwarding
  rm -f "$log"
  kubectl --context "kind-$cluster" delete namespace "$ns" --ignore-not-found >/dev/null
}
trap cleanup EXIT

run_pod() {
  tc apply -f - >/dev/null <<YAML
apiVersion: v1
kind: Pod
metadata: {name: $1}
spec:
  nodeName: $2
  terminationGracePeriodSeconds: 0
  containers:
    - {name: test, image: $image, command: [sleep, infinity]}
YAML
}
reaches() { tc exec "$1" -- ping -q -c 1 -W 1 "$(tc get pod "$2" -o jsonpath='{.status.podIP}')"; }
# Pings during a disruption and fails if a single packet is lost.
without_loss() {
  local what="$1"; shift
  tc exec a -- ping -i 0.1 -w 30 -W 1 "$(tc get pod b -o jsonpath='{.status.podIP}')" >"$log" 2>&1 &
  local ping=$!
  sleep 2
  "$@" >/dev/null 2>&1
  kc rollout status ds/ovs --timeout=60s >/dev/null
  wait "$ping" || true
  for node in "${nodes[@]}"; do check_no_relay "$node"; done
  [[ "$(<"$log")" == *" 0% packet loss"* ]] || fail "$what lost packets: $(grep 'packet loss' "$log")"
  pass "$what loses no packets"
}

kc label node --all "$label=true" --overwrite >/dev/null
kc rollout status ds/ovs --timeout=120s >/dev/null
# No rate cap here: an OVS restart drops it, and can lose a packet with it. The trace is repeated instead.
for node in "${nodes[@]}"; do check_no_relay "$node"; done
pass "no node relays broadcasts between tunnels (traced, no traffic sent)"

kubectl --context "kind-$cluster" create namespace "$ns" >/dev/null
run_pod a "$stable"
run_pod b "$victim"
tc wait --for=condition=Ready pod --all --timeout=60s >/dev/null
without_loss "an OVS pod restart" kc delete pod "$(pod_on "$stable")"
without_loss "a killed ovs-vswitchd" on "$stable" bash -c 'kill -9 "$(cat /var/run/openvswitch/ovs-vswitchd.pid)"'
without_loss "a rolling restart of all nodes" kc rollout restart ds/ovs

# One unprotected tunnel is not enough for a loop, so this is safe.
tunnel="$(on "$stable" ovs-vsctl --bare --columns=name find port "external_ids:\"ovs-operator.dev/node\"=\"$victim\"")"
repaired="$(on "$stable" bash -c "ovs-vsctl set port $tunnel protected=false
  for i in \$(seq 50); do [ \"\$(ovs-vsctl get port $tunnel protected)\" = true ] && echo \$((i * 100)) && exit; sleep 0.1; done")"
[ -n "$repaired" ] || fail "protected was not restored within 5 seconds"
pass "a tunnel that lost its protection is repaired within $repaired ms"

drain_and_unlabel "$victim"
no_bridge() { ! docker exec "$victim" test -e "/sys/class/net/$bridge"; }
no_cni_config() { ! docker exec "$victim" test -e /etc/cni/net.d/10-ovs.conflist; }
node_not_ready() { [ "$(kc get node "$victim" -o jsonpath='{.status.conditions[?(@.type=="Ready")].status}')" = False ]; }
no_bridge_resource() { [[ "$(kc get node "$victim" -o jsonpath='{.status.capacity}')" != *ovs-cni* ]]; }
eventually "the bridge to be removed" 30 no_bridge
eventually "the CNI config to be removed" 10 no_cni_config
eventually "the node to report NotReady" 60 node_not_ready
eventually "the bridge resource to be removed" 90 no_bridge_resource
pass "unlabeling a node removes its bridge, CNI config and node resource"

relabel_and_uncordon "$victim"
kc wait --for=condition=Ready "node/$victim" --timeout=120s >/dev/null
eventually "ovs on the relabeled node" 60 check_no_relay "$victim"
run_pod b "$victim"
tc wait --for=condition=Ready pod/b --timeout=60s >/dev/null
eventually "the relabeled node to reach others" 30 reaches b a
pass "a relabeled node works again"

before="$(tc get pod b -o jsonpath='{.status.containerStatuses[0].restartCount}')"
docker restart "$victim" >/dev/null
restarted() { [ "$(tc get pod b -o jsonpath='{.status.containerStatuses[0].restartCount}')" -gt "$before" ]; }
eventually "pods to restart after the reboot" 120 restarted
kc wait --for=condition=Ready "node/$victim" --timeout=120s >/dev/null
kc rollout status ds/ovs --timeout=120s >/dev/null
tc wait --for=condition=Ready pod/b --timeout=60s >/dev/null
for node in "${nodes[@]}"; do check_no_relay "$node"; done
eventually "the rebooted node to reach others" 30 reaches b a
eventually "others to reach the rebooted node" 30 reaches a b
pass "pods work again after a node reboot"
passed=true
