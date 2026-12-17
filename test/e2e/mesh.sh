#!/bin/bash
# Checks the tunnel mesh on a kind cluster that already runs the operator.
set -euo pipefail

cluster="${KIND_CLUSTER:-ovs-operator}"
namespace=ovs-operator-system
label=ovs-operator.dev/enabled
bridge=br-ovs
test_port=e2e0
subnet=192.168.100
unused_ip="$subnet.250"
# 1450 byte MTU minus the IPv4 and ICMP headers.
full_payload=1422

kc() { kubectl --context "kind-$cluster" -n "$namespace" "$@"; }
pass() { echo "PASS: $*"; }
fail() { echo "FAIL: $*" >&2; exit 1; }

mapfile -t nodes < <(kc get nodes -o name | cut -d/ -f2 | sort)
[ "${#nodes[@]}" -ge 3 ] || fail "need at least 3 nodes, loops do not show with fewer"
last="${nodes[-1]}"

pod_on() {
  kc get pods -l app.kubernetes.io/name=ovs --field-selector "spec.nodeName=$1" -o jsonpath='{.items[0].metadata.name}'
}
on() { local node="$1"; shift; kc exec "$(pod_on "$node")" -c ovs -- "$@"; }

tunnel_count() {
  on "$1" ovs-vsctl --bare --columns=name find port "external_ids:\"ovs-operator.dev/node\"!=\"\"" | grep -c . || true
}
wait_tunnels() {
  local node="$1" want="$2" got=
  for _ in $(seq 45); do
    got="$(tunnel_count "$node")"
    [ "$got" = "$want" ] && return
    sleep 1
  done
  fail "$node has $got tunnels, expected $want"
}

# Caps forwarding in the kernel, so a loop cannot take down the host.
max_pps=1000
limit_bridge() {
  on "$1" ovs-ofctl -O OpenFlow13 add-meter "$bridge" "meter=1,pktps,band=type=drop,rate=$max_pps"
  on "$1" ovs-ofctl -O OpenFlow13 add-flow "$bridge" "priority=1,actions=meter:1,NORMAL"
}

# Traces a broadcast from every tunnel without sending a packet.
check_no_relay() {
  local node="$1" tunnel ofport trace
  for tunnel in $(on "$node" ovs-vsctl --bare --columns=name find port "external_ids:\"ovs-operator.dev/node\"!=\"\""); do
    [ "$(on "$node" ovs-vsctl get port "$tunnel" protected)" = true ] || fail "$node: $tunnel is not protected"
    ofport="$(on "$node" ovs-vsctl get interface "$tunnel" ofport)"
    trace="$(on "$node" ovs-appctl ofproto/trace "$bridge" "in_port=$ofport,dl_src=02:00:00:00:00:01,dl_dst=ff:ff:ff:ff:ff:ff")"
    grep -q 'Datapath actions:' <<<"$trace" || fail "$node: cannot trace $tunnel"
    ! grep 'Datapath actions:' <<<"$trace" | grep -q 'set(tunnel' || fail "$node relays broadcasts from $tunnel to another node"
  done
}

passed=false
cleanup() {
  if [ "$passed" != true ]; then
    echo "test failed, stopping all forwarding on $bridge" >&2
    for node in "${nodes[@]}"; do on "$node" ovs-ofctl del-flows "$bridge" || true; done
  fi
  for node in "${nodes[@]}"; do
    on "$node" ovs-vsctl --if-exists del-port "$bridge" "$test_port" 2>/dev/null || true
  done
  [ "$passed" = true ] || return 0
  for node in "${nodes[@]}"; do
    on "$node" ovs-ofctl del-flows "$bridge" "arp,arp_tpa=$unused_ip"
    on "$node" ovs-ofctl -O OpenFlow13 --strict del-flows "$bridge" "priority=1"
    on "$node" ovs-ofctl -O OpenFlow13 del-meters "$bridge"
  done
}
trap cleanup EXIT

kc label node --all "$label=true" --overwrite >/dev/null
for _ in $(seq 30); do
  [ "$(kc get ds ovs -o jsonpath='{.status.desiredNumberScheduled}')" = "${#nodes[@]}" ] && break
  sleep 1
done
kc rollout status ds/ovs --timeout=120s >/dev/null
for node in "${nodes[@]}"; do wait_tunnels "$node" $((${#nodes[@]} - 1)); done
pass "every node is ready with $((${#nodes[@]} - 1)) tunnels"

for node in "${nodes[@]}"; do
  limit_bridge "$node"
  check_no_relay "$node"
done
pass "no node relays broadcasts between tunnels (traced, no traffic sent)"

for i in "${!nodes[@]}"; do
  on "${nodes[$i]}" ovs-vsctl --timeout=10 --may-exist add-port "$bridge" "$test_port" \
    -- set interface "$test_port" type=internal mtu_request=1450
  on "${nodes[$i]}" sysctl -qw "net.ipv6.conf.$test_port.disable_ipv6=1"
  on "${nodes[$i]}" ip address replace "$subnet.$((i + 1))/24" dev "$test_port"
  on "${nodes[$i]}" ip link set "$test_port" up
done
for i in "${!nodes[@]}"; do
  for j in "${!nodes[@]}"; do
    [ "$i" = "$j" ] && continue
    on "${nodes[$i]}" ping -q -c 3 -W 2 -M do -s "$full_payload" "$subnet.$((j + 1))" >/dev/null ||
      fail "${nodes[$i]} cannot reach ${nodes[$j]} with full-size packets"
  done
done
pass "all pairs reach each other with 1450 byte packets"

for node in "${nodes[@]}"; do
  on "$node" ovs-ofctl -O OpenFlow13 add-flow "$bridge" "priority=10,arp,arp_tpa=$unused_ip,actions=meter:1,NORMAL"
done
on "${nodes[0]}" ping -q -c 3 -W 1 "$unused_ip" >/dev/null 2>&1 || true
sleep 3
sent=
for node in "${nodes[@]}"; do
  seen="$(on "$node" ovs-ofctl dump-flows "$bridge" "arp,arp_tpa=$unused_ip" | grep -oP 'n_packets=\K[0-9]+')"
  [ -n "$sent" ] || sent="$seen"
  [ "$seen" -gt 0 ] && [ "$seen" = "$sent" ] || fail "$node saw $seen broadcasts, ${nodes[0]} sent $sent"
done
pass "each of $sent broadcasts reached every node exactly once"

tunnel="$(on "${nodes[0]}" ovs-vsctl --bare --columns=name find port "external_ids:\"ovs-operator.dev/node\"=\"$last\"")"
on "${nodes[0]}" ovs-vsctl del-port "$bridge" "$tunnel"
wait_tunnels "${nodes[0]}" $((${#nodes[@]} - 1))
pass "a deleted tunnel is recreated"

on "${nodes[0]}" ovs-vsctl set port "$tunnel" protected=false
for _ in $(seq 45); do
  [ "$(on "${nodes[0]}" ovs-vsctl get port "$tunnel" protected)" = true ] && break
  sleep 1
done
check_no_relay "${nodes[0]}"
pass "a changed tunnel is repaired"

on "$last" ovs-vsctl --if-exists del-port "$bridge" "$test_port"
kc label node "$last" "$label-" >/dev/null
for node in "${nodes[@]:0:${#nodes[@]}-1}"; do wait_tunnels "$node" $((${#nodes[@]} - 2)); done
on "${nodes[0]}" ovs-vsctl list-ports "$bridge" | grep -qx "$test_port" || fail "cleanup removed a port it does not own"
pass "peers drop the tunnel of an unlabeled node and keep other ports"

kc label node "$last" "$label=true" >/dev/null
for node in "${nodes[@]:0:${#nodes[@]}-1}"; do wait_tunnels "$node" $((${#nodes[@]} - 1)); done
kc rollout status ds/ovs --timeout=120s >/dev/null
wait_tunnels "$last" $((${#nodes[@]} - 1))
pass "a relabeled node rejoins the mesh"
passed=true
