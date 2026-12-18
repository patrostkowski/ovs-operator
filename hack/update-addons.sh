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

# Downloads the pinned upstream add-on manifests into internal/addons/manifests.
set -euo pipefail

ovs_cni=v0.40.0
multus=v4.3.2
whereabouts=v0.9.4

raw=https://raw.githubusercontent.com/k8snetworkplumbingwg
images=ghcr.io/k8snetworkplumbingwg
out="$(dirname "$0")/../internal/addons/manifests"

# The image is multi-arch, so the amd64 name and selector are dropped.
curl -fsSL "$raw/ovs-cni/$ovs_cni/manifests/ovs-cni.yml.in" | sed \
  -e 's|${NAMESPACE}|kube-system|' \
  -e "s|\${OVS_CNI_PLUGIN_IMAGE_REPO}/\${OVS_CNI_PLUGIN_IMAGE_NAME}:\${OVS_CNI_PLUGIN_IMAGE_VERSION}|$images/ovs-cni-plugin:$ovs_cni|" \
  -e 's|${OVS_CNI_PLUGIN_IMAGE_PULL_POLICY}|IfNotPresent|' \
  -e 's|${CNI_MOUNT_PATH}|/opt/cni/bin|g' \
  -e 's|${OVS_CNI_MARKER_HEALTHCHECK_INTERVAL}|5|' \
  -e 's|name: ovs-cni-amd64|name: ovs-cni|' \
  -e '/kubernetes.io\/arch: amd64/d' > "$out/ovs-cni.yaml"

curl -fsSL "$raw/multus-cni/$multus/deployments/multus-daemonset.yml" |
  sed "s|$images/multus-cni:snapshot|$images/multus-cni:$multus|" > "$out/multus.yaml"

for file in \
  whereabouts.cni.cncf.io_ippools \
  whereabouts.cni.cncf.io_nodeslicepools \
  whereabouts.cni.cncf.io_overlappingrangeipreservations \
  daemonset-install; do
  echo "---"
  curl -fsSL "$raw/whereabouts/$whereabouts/doc/crds/$file.yaml"
done | sed "s|$images/whereabouts:latest|$images/whereabouts:$whereabouts|" > "$out/whereabouts.yaml"

if grep -nE '\$\{[A-Z_]+\}|:latest|:snapshot' "$out"/*.yaml; then
  echo "unresolved values left in the manifests" >&2
  exit 1
fi
