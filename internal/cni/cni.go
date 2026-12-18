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

// Package cni holds the parts of the CNI configuration formats that we write.
package cni

const (
	// Version is supported by ovs-cni, Multus and containerd.
	Version = "0.4.0"

	TypeOVS         = "ovs"
	TypeWhereabouts = "whereabouts"
	TypeHostLocal   = "host-local"
	TypeLoopback    = "loopback"

	// ConfDir and BinDir are the default CNI directories on a node.
	ConfDir = "/etc/cni/net.d"
	BinDir  = "/opt/cni/bin"
)

// OVS configures ovs-cni, with I as the IPAM configuration.
type OVS[I any] struct {
	CNIVersion string `json:"cniVersion,omitempty"`
	Type       string `json:"type"`
	Bridge     string `json:"bridge"`
	MTU        int    `json:"mtu"`
	IPAM       I      `json:"ipam"`
}

// Whereabouts configures cluster-wide IPAM.
type Whereabouts struct {
	Type  string `json:"type"`
	Range string `json:"range"`
}

// HostLocal configures IPAM from a range owned by the node.
type HostLocal struct {
	Type    string    `json:"type"`
	DataDir string    `json:"dataDir"`
	Ranges  [][]Range `json:"ranges"`
	Routes  []Route   `json:"routes"`
}

// Range is a host-local address range.
type Range struct {
	Subnet     string `json:"subnet"`
	RangeStart string `json:"rangeStart"`
	RangeEnd   string `json:"rangeEnd"`
	Gateway    string `json:"gateway"`
}

// Route is a route installed in the pod.
type Route struct {
	Dst string `json:"dst"`
}

// ConfList is a CNI network configuration list.
type ConfList[P any] struct {
	CNIVersion string `json:"cniVersion"`
	Name       string `json:"name"`
	Plugins    []P    `json:"plugins"`
}
