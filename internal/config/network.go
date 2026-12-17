// Package config holds settings shared by the controller and the agent.
package config

import (
	"fmt"

	"github.com/spf13/pflag"
)

const (
	// TunnelGeneve and TunnelVXLAN are OVS interface types and kernel module names.
	TunnelGeneve = "geneve"
	TunnelVXLAN  = "vxlan"

	defaultBridge     = "br-ovs"
	defaultTunnelKey  = 100
	defaultMTU        = 1450
	defaultGenevePort = 6081
	defaultVXLANPort  = 4789

	maxTunnelKey  = 1<<24 - 1
	maxPort       = 65535
	maxMTU        = 65535
	minMTU        = 576
	maxIfaceChars = 15

	flagBridge     = "bridge"
	flagTunnelType = "tunnel-type"
	flagTunnelPort = "tunnel-port"
	flagTunnelKey  = "tunnel-key"
	flagMTU        = "mtu"
)

// Network describes the bridge and the tunnels between nodes.
type Network struct {
	Bridge     string
	TunnelType string
	// TunnelPort is the UDP port, or 0 for the default of the tunnel type.
	TunnelPort int
	TunnelKey  int
	MTU        int
}

// BindFlags registers the network flags.
func (n *Network) BindFlags(flags *pflag.FlagSet) {
	flags.StringVar(&n.Bridge, flagBridge, defaultBridge, "OVS bridge pods connect to")
	flags.StringVar(&n.TunnelType, flagTunnelType, TunnelGeneve, "tunnel type between nodes, geneve or vxlan")
	flags.IntVar(&n.TunnelPort, flagTunnelPort, 0, "tunnel UDP port, 0 for the default of the tunnel type")
	flags.IntVar(&n.TunnelKey, flagTunnelKey, defaultTunnelKey, "tunnel key (VNI)")
	flags.IntVar(&n.MTU, flagMTU, defaultMTU, "MTU of the bridge and pod interfaces")
}

// Args returns the flags that reproduce n.
func (n Network) Args() []string {
	return []string{
		fmt.Sprintf("--%s=%s", flagBridge, n.Bridge),
		fmt.Sprintf("--%s=%s", flagTunnelType, n.TunnelType),
		fmt.Sprintf("--%s=%d", flagTunnelPort, n.EffectiveTunnelPort()),
		fmt.Sprintf("--%s=%d", flagTunnelKey, n.TunnelKey),
		fmt.Sprintf("--%s=%d", flagMTU, n.MTU),
	}
}

// EffectiveTunnelPort resolves the default port of the tunnel type.
func (n Network) EffectiveTunnelPort() int {
	if n.TunnelPort != 0 {
		return n.TunnelPort
	}
	if n.TunnelType == TunnelVXLAN {
		return defaultVXLANPort
	}
	return defaultGenevePort
}

// Validate rejects values OVS or the kernel would refuse.
func (n Network) Validate() error {
	if n.Bridge == "" || len(n.Bridge) > maxIfaceChars {
		return fmt.Errorf("--%s must have 1 to %d characters", flagBridge, maxIfaceChars)
	}
	if n.TunnelType != TunnelGeneve && n.TunnelType != TunnelVXLAN {
		return fmt.Errorf("--%s must be %s or %s", flagTunnelType, TunnelGeneve, TunnelVXLAN)
	}
	if n.TunnelPort < 0 || n.TunnelPort > maxPort {
		return fmt.Errorf("--%s must be between 0 and %d", flagTunnelPort, maxPort)
	}
	if n.TunnelKey < 0 || n.TunnelKey > maxTunnelKey {
		return fmt.Errorf("--%s must be between 0 and %d", flagTunnelKey, maxTunnelKey)
	}
	if n.MTU < minMTU || n.MTU > maxMTU {
		return fmt.Errorf("--%s must be between %d and %d", flagMTU, minMTU, maxMTU)
	}
	return nil
}
