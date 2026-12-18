/*
Copyright 2026 Patryk Rostkowski.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package hostnet

import (
	"encoding/binary"
	"fmt"
	"net/netip"
)

// maxPodCIDRBits leaves room for the gateway and at least one pod.
const maxPodCIDRBits = 29

// addressPlan splits the pod CIDR of a node.
type addressPlan struct {
	// gateway carries the cluster prefix length, so all pods are on-link.
	gateway  netip.Prefix
	firstPod netip.Addr
	lastPod  netip.Addr
}

func newAddressPlan(clusterCIDR netip.Prefix, podCIDR string) (addressPlan, error) {
	if podCIDR == "" {
		return addressPlan{}, fmt.Errorf("node has no IPv4 podCIDR, enable --allocate-node-cidrs: %w", ErrNotReady)
	}
	pods, err := netip.ParsePrefix(podCIDR)
	if err != nil {
		return addressPlan{}, fmt.Errorf("parse podCIDR: %w", err)
	}
	pods = pods.Masked()
	if !pods.Addr().Is4() || !clusterCIDR.Contains(pods.Addr()) || pods.Bits() < clusterCIDR.Bits() {
		return addressPlan{}, fmt.Errorf("podCIDR %s is not inside the cluster CIDR %s", pods, clusterCIDR)
	}
	if pods.Bits() > maxPodCIDRBits {
		return addressPlan{}, fmt.Errorf("podCIDR %s is too small", pods)
	}

	gateway := pods.Addr().Next()
	return addressPlan{
		gateway:  netip.PrefixFrom(gateway, clusterCIDR.Bits()),
		firstPod: gateway.Next(),
		lastPod:  broadcast(pods).Prev(),
	}, nil
}

func broadcast(prefix netip.Prefix) netip.Addr {
	first := prefix.Addr().As4()
	hostMask := uint32(1)<<(32-prefix.Bits()) - 1
	var last [4]byte
	binary.BigEndian.PutUint32(last[:], binary.BigEndian.Uint32(first[:])|hostMask)
	return netip.AddrFrom4(last)
}
