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

// Package hostnet turns the OVS bridge into the primary pod network of a node.
package hostnet

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"

	"github.com/vishvananda/netlink"

	"github.com/patrostkowski/ovs-operator/internal/cni"
)

const (
	sysctlDir      = "/proc/sys/net/ipv4"
	sysctlEnabled  = "1"
	sysctlDisabled = "0"

	// pluginSourceDir holds the CNI plugins shipped in our image.
	pluginSourceDir = "/cni-plugins"
)

// ErrNotReady means that something outside the agent still has to start.
var ErrNotReady = errors.New("not ready")

// Network configures the node once its bridge exists.
type Network struct {
	Bridge      string
	ClusterCIDR netip.Prefix
	MTU         int
}

// Ensure configures gateway, NAT and finally the CNI config, which lets pods start.
func (n Network) Ensure(podCIDR string) error {
	addresses, err := newAddressPlan(n.ClusterCIDR, podCIDR)
	if err != nil {
		return err
	}
	if err := n.ensureGateway(addresses.gateway); err != nil {
		return err
	}
	if err := n.ensureSysctls(); err != nil {
		return err
	}
	if err := n.ensureNAT(); err != nil {
		return err
	}
	if err := installPlugins(pluginSourceDir, cni.BinDir); err != nil {
		return err
	}
	return n.writeConfList(cni.ConfDir, cni.BinDir, addresses)
}

func (n Network) ensureGateway(gateway netip.Prefix) error {
	link, err := netlink.LinkByName(n.Bridge)
	var notFound netlink.LinkNotFoundError
	if errors.As(err, &notFound) {
		return fmt.Errorf("interface %s: %w", n.Bridge, ErrNotReady)
	}
	if err != nil {
		return fmt.Errorf("get interface %s: %w", n.Bridge, err)
	}

	current, err := netlink.AddrList(link, netlink.FAMILY_V4)
	if err != nil {
		return fmt.Errorf("list addresses of %s: %w", n.Bridge, err)
	}
	want := &netlink.Addr{IPNet: &net.IPNet{
		IP:   gateway.Addr().AsSlice(),
		Mask: net.CIDRMask(gateway.Bits(), gateway.Addr().BitLen()),
	}}
	for i := range current {
		if current[i].IPNet.String() == want.IPNet.String() {
			continue
		}
		if err := netlink.AddrDel(link, &current[i]); err != nil {
			return fmt.Errorf("remove old address from %s: %w", n.Bridge, err)
		}
	}
	if err := netlink.AddrReplace(link, want); err != nil {
		return fmt.Errorf("set address of %s: %w", n.Bridge, err)
	}
	if err := netlink.LinkSetUp(link); err != nil {
		return fmt.Errorf("bring up %s: %w", n.Bridge, err)
	}
	return nil
}

func (n Network) ensureSysctls() error {
	// The kernel sends redirects if either the global or the interface setting is on.
	for _, s := range []struct{ key, value string }{
		{"ip_forward", sysctlEnabled},
		{"conf/all/send_redirects", sysctlDisabled},
		{filepath.Join("conf", n.Bridge, "send_redirects"), sysctlDisabled},
	} {
		path := filepath.Join(sysctlDir, s.key)
		current, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read sysctl: %w", err)
		}
		if strings.TrimSpace(string(current)) == s.value {
			continue
		}
		if err := os.WriteFile(path, []byte(s.value), 0o644); err != nil {
			return fmt.Errorf("write sysctl: %w", err)
		}
	}
	return nil
}
