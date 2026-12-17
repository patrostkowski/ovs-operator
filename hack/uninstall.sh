#!/bin/bash
# Removes ovs-operator and what it left on the nodes. In primary mode the cluster has no pod network afterwards.
set -euo pipefail

manifests="${1:?usage: uninstall.sh <kustomize directory>}"
read -ra kubectl <<<"${KUBECTL:-kubectl}"
namespace=ovs-operator-system
label=ovs-operator.dev/enabled
operator=deploy/ovs-operator-controller-manager
multus=kube-multus-ds

kc() { "${kubectl[@]}" -n "$namespace" "$@"; }
wait_gone() {
  for _ in $(seq 60); do
    [ -z "$(kc get pods -l "$1" -o name)" ] && return
    sleep 2
  done
  echo "timed out waiting for pods with $1 to stop" >&2
  exit 1
}

echo "removing the network from labeled namespaces and nodes"
kc label namespace -l "$label" "$label-"
kc label node -l "$label" "$label-"
wait_gone app.kubernetes.io/name=ovs
wait_gone app=ovs-cni
# Lets the operator delete the NADs and the node resources.
sleep 5

echo "stopping the operator"
kc scale "$operator" --replicas=0
wait_gone app.kubernetes.io/name=ovs-operator

if kc get ds "$multus" >/dev/null 2>&1; then
  echo "removing the Multus config from the nodes"
  kc patch ds "$multus" --type=json \
    -p '[{"op":"add","path":"/spec/template/spec/containers/0/args/-","value":"--cleanup-config-on-exit=true"}]'
  kc rollout status "ds/$multus" --timeout=180s
  kc delete ds "$multus"
  wait_gone app=multus
fi

kc delete clusterrole,clusterrolebinding -l app.kubernetes.io/managed-by=ovs-operator
"${kubectl[@]}" delete -k "$manifests" --ignore-not-found
echo "done, the Multus and whereabouts CRDs were kept because deleting them deletes everyone's objects"
