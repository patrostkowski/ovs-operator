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

# Shared helpers. Every test that sends traffic must call check_no_relay first, and limit_bridge unless it restarts OVS.

cluster="${KIND_CLUSTER:-ovs-operator}"
namespace=ovs-operator-system
label=ovs-operator.dev/enabled
bridge=br-ovs
# 1450 byte MTU minus the IPv4 and ICMP headers.
full_payload=1422

kc() { kubectl --context "kind-$cluster" -n "$namespace" "$@"; }
pass() { echo "PASS: $*"; }
fail() { echo "FAIL: $*" >&2; exit 1; }

mapfile -t nodes < <(kc get nodes -o name | cut -d/ -f2 | sort)
[ "${#nodes[@]}" -ge 3 ] || fail "need at least 3 nodes, loops do not show with fewer"
pod_on() {
  kc get pods -l app.kubernetes.io/name=ovs --field-selector "spec.nodeName=$1" -o jsonpath='{.items[0].metadata.name}'
}
on() { local node="$1"; shift; kc exec "$(pod_on "$node")" -c ovs -- "$@"; }

# Caps forwarding in the kernel, so a loop cannot take down the host.
max_pps=1000
limit_bridge() {
  on "$1" ovs-ofctl -O OpenFlow13 add-meter "$bridge" "meter=1,pktps,band=type=drop,rate=$max_pps"
  on "$1" ovs-ofctl -O OpenFlow13 add-flow "$bridge" "priority=1,actions=meter:1,NORMAL"
}

# Traces a broadcast from every tunnel without sending a packet.
check_no_relay() {
  local node="$1" tunnel ofport trace actions
  for tunnel in $(on "$node" ovs-vsctl --bare --columns=name find port "external_ids:\"ovs-operator.dev/node\"!=\"\""); do
    [ "$(on "$node" ovs-vsctl get port "$tunnel" protected)" = true ] || fail "$node: $tunnel is not protected"
    ofport="$(on "$node" ovs-vsctl get interface "$tunnel" ofport)"
    trace="$(on "$node" ovs-appctl ofproto/trace "$bridge" "in_port=$ofport,dl_src=02:00:00:00:00:01,dl_dst=ff:ff:ff:ff:ff:ff")"
    # No pipes into grep -q here, with pipefail they can hide a match.
    actions="$(grep 'Datapath actions:' <<<"$trace")" || fail "$node: cannot trace $tunnel"
    [[ "$actions" != *"set(tunnel"* ]] || fail "$node relays broadcasts from $tunnel to another node"
  done
}

unlimit_bridge() {
  on "$1" ovs-ofctl -O OpenFlow13 --strict del-flows "$bridge" "priority=1"
  on "$1" ovs-ofctl -O OpenFlow13 del-meters "$bridge"
}

stop_forwarding() {
  local node
  echo "test failed, stopping all forwarding on $bridge" >&2
  for node in "${nodes[@]}"; do on "$node" ovs-ofctl del-flows "$bridge" || true; done
}

# Unlabeling removes the bridge, so pods must leave the node first.
drain_and_unlabel() {
  kc drain "$1" --ignore-daemonsets --delete-emptydir-data --force --timeout=90s >/dev/null 2>&1 || fail "cannot drain $1"
  kc label node "$1" "$label-" >/dev/null
}

relabel_and_uncordon() {
  kc label node "$1" "$label=true" >/dev/null
  kc uncordon "$1" >/dev/null
}
