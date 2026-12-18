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
	"fmt"
	"net"

	"github.com/google/nftables"
	"github.com/google/nftables/binaryutil"
	"github.com/google/nftables/expr"

	"github.com/patrostkowski/ovs-operator/internal/meta"
)

const (
	natChain = "postrouting"

	ipv4SourceOffset      = 12
	ipv4DestinationOffset = 16
	ipv4Length            = 4

	ifNameLength = 16

	// ctStatusDNAT is IPS_DST_NAT from the kernel's nf_conntrack_common.h.
	ctStatusDNAT = 1 << 5

	register = 1
)

// ensureNAT replaces our own nftables table in one transaction:
//
//	ip saddr CLUSTER ip daddr != CLUSTER masquerade
//	ip saddr CLUSTER oifname BRIDGE ct status dnat masquerade
//
// The second rule makes Service replies return through this node, where kube-proxy did the DNAT.
func (n Network) ensureNAT() error {
	conn, err := nftables.New()
	if err != nil {
		return fmt.Errorf("open nftables: %w", err)
	}

	table := &nftables.Table{Family: nftables.TableFamilyIPv4, Name: meta.OperatorName}
	// Adding first makes the delete succeed when the table does not exist.
	conn.AddTable(table)
	conn.DelTable(table)
	conn.AddTable(table)
	chain := conn.AddChain(&nftables.Chain{
		Name:     natChain,
		Table:    table,
		Type:     nftables.ChainTypeNAT,
		Hooknum:  nftables.ChainHookPostrouting,
		Priority: nftables.ChainPriorityNATSource,
	})

	fromPods := n.matchCluster(ipv4SourceOffset, expr.CmpOpEq)
	egress := append(append([]expr.Any{}, fromPods...), n.matchCluster(ipv4DestinationOffset, expr.CmpOpNeq)...)
	service := append(append([]expr.Any{}, fromPods...), matchOutInterface(n.Bridge)...)
	service = append(service, matchDNAT()...)
	for _, match := range [][]expr.Any{egress, service} {
		conn.AddRule(&nftables.Rule{Table: table, Chain: chain, Exprs: append(match, &expr.Masq{})})
	}

	if err := conn.Flush(); err != nil {
		return fmt.Errorf("apply nat rules: %w", err)
	}
	return nil
}

func (n Network) matchCluster(offset uint32, op expr.CmpOp) []expr.Any {
	return []expr.Any{
		&expr.Payload{DestRegister: register, Base: expr.PayloadBaseNetworkHeader, Offset: offset, Len: ipv4Length},
		&expr.Bitwise{
			SourceRegister: register,
			DestRegister:   register,
			Len:            ipv4Length,
			Mask:           net.CIDRMask(n.ClusterCIDR.Bits(), 8*ipv4Length),
			Xor:            make([]byte, ipv4Length),
		},
		&expr.Cmp{Op: op, Register: register, Data: n.ClusterCIDR.Addr().AsSlice()},
	}
}

func matchOutInterface(name string) []expr.Any {
	padded := make([]byte, ifNameLength)
	copy(padded, name)
	return []expr.Any{
		&expr.Meta{Key: expr.MetaKeyOIFNAME, Register: register},
		&expr.Cmp{Op: expr.CmpOpEq, Register: register, Data: padded},
	}
}

func matchDNAT() []expr.Any {
	zero := make([]byte, 4)
	return []expr.Any{
		&expr.Ct{Key: expr.CtKeySTATUS, Register: register},
		&expr.Bitwise{
			SourceRegister: register,
			DestRegister:   register,
			Len:            uint32(len(zero)),
			Mask:           binaryutil.NativeEndian.PutUint32(ctStatusDNAT),
			Xor:            zero,
		},
		&expr.Cmp{Op: expr.CmpOpNeq, Register: register, Data: zero},
	}
}
