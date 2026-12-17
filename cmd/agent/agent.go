// Package agent provides the agent subcommand.
package agent

import (
	"context"
	"fmt"
	"net"
	"strconv"

	"github.com/spf13/cobra"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	"github.com/patrostkowski/ovs-operator/internal/agent"
	"github.com/patrostkowski/ovs-operator/internal/meta"
)

const (
	flagOVSDBSocket = "ovsdb-socket"
	metricsDisabled = "0"
)

type options struct {
	ovsdbSocket  string
	probeAddress string
}

// NewCommand returns the agent subcommand.
func NewCommand() *cobra.Command {
	var opts options

	cmd := &cobra.Command{
		Use:   meta.CommandAgent,
		Short: "Run the node agent that configures Open vSwitch",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return run(cmd.Context(), opts)
		},
	}

	defaultProbe := net.JoinHostPort(meta.LoopbackAddress, strconv.Itoa(meta.AgentHealthPort))
	flags := cmd.Flags()
	flags.StringVar(&opts.ovsdbSocket, flagOVSDBSocket, meta.OVSDBSocket, "path of the local OVSDB socket")
	flags.StringVar(&opts.probeAddress, meta.FlagHealthProbeBindAddress, defaultProbe, "address of the health endpoint")

	return cmd
}

func run(ctx context.Context, opts options) error {
	cfg, err := ctrl.GetConfig()
	if err != nil {
		return fmt.Errorf("load kubeconfig: %w", err)
	}

	mgr, err := ctrl.NewManager(cfg, ctrl.Options{
		Metrics:                metricsserver.Options{BindAddress: metricsDisabled},
		HealthProbeBindAddress: opts.probeAddress,
	})
	if err != nil {
		return fmt.Errorf("create manager: %w", err)
	}

	if err := mgr.AddHealthzCheck("ping", healthz.Ping); err != nil {
		return fmt.Errorf("add health check: %w", err)
	}
	if err := mgr.AddReadyzCheck("ovsdb", agent.OVSDBCheck(opts.ovsdbSocket)); err != nil {
		return fmt.Errorf("add readiness check: %w", err)
	}

	return mgr.Start(ctx)
}
