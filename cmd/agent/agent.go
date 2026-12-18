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

// Package agent provides the agent subcommand.
package agent

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strconv"

	"github.com/spf13/cobra"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	"github.com/patrostkowski/ovs-operator/internal/agent"
	"github.com/patrostkowski/ovs-operator/internal/config"
	"github.com/patrostkowski/ovs-operator/internal/hostnet"
	"github.com/patrostkowski/ovs-operator/internal/meta"
	"github.com/patrostkowski/ovs-operator/internal/ovsdb"
)

const (
	flagNodeName    = "node-name"
	flagOVSDBSocket = "ovsdb-socket"
	metricsDisabled = "0"
)

type options struct {
	network      config.Network
	nodeName     string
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
	opts.network.BindFlags(flags)
	flags.StringVar(&opts.nodeName, flagNodeName, os.Getenv(meta.EnvNodeName), "name of the node the agent runs on")
	flags.StringVar(&opts.ovsdbSocket, flagOVSDBSocket, meta.OVSDBSocket, "path of the local OVSDB socket")
	flags.StringVar(&opts.probeAddress, meta.FlagHealthProbeBindAddress, defaultProbe, "address of the health endpoint")

	return cmd
}

func run(ctx context.Context, opts options) error {
	if opts.nodeName == "" {
		return errors.New("--" + flagNodeName + " or " + meta.EnvNodeName + " must be set")
	}
	if err := opts.network.Validate(); err != nil {
		return err
	}

	cfg, err := ctrl.GetConfig()
	if err != nil {
		return fmt.Errorf("load kubeconfig: %w", err)
	}

	enabledNodes := labels.SelectorFromSet(labels.Set{meta.LabelEnabled: meta.LabelEnabledValue})
	mgr, err := ctrl.NewManager(cfg, ctrl.Options{
		Cache: cache.Options{ByObject: map[client.Object]cache.ByObject{
			&corev1.Node{}: {Label: enabledNodes},
		}},
		Metrics:                metricsserver.Options{BindAddress: metricsDisabled},
		HealthProbeBindAddress: opts.probeAddress,
	})
	if err != nil {
		return fmt.Errorf("create manager: %w", err)
	}

	ovs, err := ovsdb.NewClient(opts.ovsdbSocket, ctrl.Log.WithName("ovsdb"))
	if err != nil {
		return err
	}
	defer ovs.Close()

	reconciler := &agent.TunnelReconciler{
		Client:   mgr.GetClient(),
		OVS:      ovs,
		Network:  opts.network,
		NodeName: opts.nodeName,
	}
	cleaner := &agent.Cleaner{
		APIReader: mgr.GetAPIReader(),
		NodeName:  opts.nodeName,
		Bridge:    opts.network.Bridge,
		OVS:       ovs,
		Marker:    meta.AgentStoppingFile,
	}
	if opts.network.Mode == config.ModePrimary {
		clusterCIDR, err := netip.ParsePrefix(opts.network.ClusterCIDR)
		if err != nil {
			return fmt.Errorf("parse cluster cidr: %w", err)
		}
		primary := hostnet.Network{
			Bridge:      opts.network.Bridge,
			ClusterCIDR: clusterCIDR,
			MTU:         opts.network.MTU,
		}
		reconciler.Primary = primary
		cleaner.Primary = primary
	}
	if err := reconciler.SetupWithManager(mgr); err != nil {
		return fmt.Errorf("set up tunnel reconciler: %w", err)
	}

	if err := mgr.AddHealthzCheck("ping", healthz.Ping); err != nil {
		return fmt.Errorf("add health check: %w", err)
	}
	if err := mgr.AddReadyzCheck("ovs", reconciler.Ready); err != nil {
		return fmt.Errorf("add readiness check: %w", err)
	}

	defer cleaner.HoldOVS(ctx)()
	if err := mgr.Start(ctx); err != nil {
		return err
	}
	// ctx is already canceled here, and the cleanup has its own timeout.
	return cleaner.Run(context.WithoutCancel(ctx))
}
