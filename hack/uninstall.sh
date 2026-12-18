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

# Removes ovs-operator and what it left on the nodes. In primary mode the cluster has no pod network afterwards.
# Usage: uninstall.sh [kustomize directory]. Without a directory, run "helm uninstall" afterwards.
set -euo pipefail

manifests="${1:-}"
read -ra kubectl <<<"${KUBECTL:-kubectl}"
namespace="${NAMESPACE:-ovs-operator-system}"
label=ovs-operator.dev/enabled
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
kc scale deploy -l app.kubernetes.io/name=ovs-operator --replicas=0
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
if [ -n "$manifests" ]; then
  "${kubectl[@]}" delete -k "$manifests" --ignore-not-found
else
  echo "the nodes are clean, now run: helm -n $namespace uninstall <release>"
fi
echo "done, the Multus and whereabouts CRDs were kept because deleting them deletes everyone's objects"
