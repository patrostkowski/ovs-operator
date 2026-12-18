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

// Package controller provides the controller subcommand.
package controller

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strconv"

	nadv1 "github.com/k8snetworkplumbingwg/network-attachment-definition-client/pkg/apis/k8s.cni.cncf.io/v1"
	"github.com/spf13/cobra"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	"github.com/patrostkowski/ovs-operator/internal/addons"
	"github.com/patrostkowski/ovs-operator/internal/config"
	"github.com/patrostkowski/ovs-operator/internal/controller"
	"github.com/patrostkowski/ovs-operator/internal/meta"
)

const (
	envPodNamespace  = "POD_NAMESPACE"
	leaderElectionID = "controller." + meta.Domain
	metricsDisabled  = "0"

	flagNamespace  = "namespace"
	flagOVSImage   = "ovs-image"
	flagAgentImage = "agent-image"
	flagLeaderElec = "leader-elect"

	flagSecondaryRange     = "secondary-range"
	flagInstallOVSCNI      = "install-ovs-cni"
	flagInstallMultus      = "install-multus"
	flagInstallWhereabouts = "install-whereabouts"

	defaultSecondaryRange = "192.168.100.0/24"
)

type options struct {
	network      config.Network
	namespace    string
	ovsImage     string
	agentImage   string
	probeAddress string
	leaderElect  bool

	secondaryRange     string
	installOVSCNI      bool
	installMultus      bool
	installWhereabouts bool
}

func (o options) enabledAddons() []addons.Addon {
	var enabled []addons.Addon
	if o.installOVSCNI {
		enabled = append(enabled, addons.OVSCNI)
	}
	if o.network.Mode == config.ModePrimary {
		return enabled
	}
	if o.installMultus {
		enabled = append(enabled, addons.Multus)
	}
	if o.installWhereabouts {
		enabled = append(enabled, addons.Whereabouts)
	}
	return enabled
}

func (o options) validate() error {
	if o.namespace == "" {
		return errors.New("--" + flagNamespace + " or " + envPodNamespace + " must be set")
	}
	if _, err := netip.ParsePrefix(o.secondaryRange); err != nil {
		return fmt.Errorf("--%s: %w", flagSecondaryRange, err)
	}
	return o.network.Validate()
}

// NewCommand returns the controller subcommand.
func NewCommand() *cobra.Command {
	var opts options

	cmd := &cobra.Command{
		Use:   "controller",
		Short: "Run the controller manager",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return run(cmd.Context(), opts)
		},
	}

	defaultProbe := net.JoinHostPort(meta.LoopbackAddress, strconv.Itoa(meta.ControllerHealthPort))
	flags := cmd.Flags()
	opts.network.BindFlags(flags)
	flags.StringVar(&opts.namespace, flagNamespace, os.Getenv(envPodNamespace), "namespace the operator manages its workloads in")
	flags.StringVar(&opts.ovsImage, flagOVSImage, "", "Open vSwitch image")
	flags.StringVar(&opts.agentImage, flagAgentImage, "", "agent image, normally the same image as the controller")
	flags.StringVar(&opts.probeAddress, meta.FlagHealthProbeBindAddress, defaultProbe, "address of the health endpoint")
	flags.BoolVar(&opts.leaderElect, flagLeaderElec, true, "use leader election")
	flags.StringVar(&opts.secondaryRange, flagSecondaryRange, defaultSecondaryRange, "IP range of the secondary network, must not overlap other networks")
	flags.BoolVar(&opts.installOVSCNI, flagInstallOVSCNI, true, "install ovs-cni, disable if the cluster already has it")
	flags.BoolVar(&opts.installMultus, flagInstallMultus, true, "install Multus in secondary mode, disable if the cluster already has it")
	flags.BoolVar(&opts.installWhereabouts, flagInstallWhereabouts, true, "install whereabouts in secondary mode, disable if the cluster already has it")

	for _, name := range []string{flagOVSImage, flagAgentImage} {
		if err := cmd.MarkFlagRequired(name); err != nil {
			panic(err)
		}
	}

	return cmd
}

func run(ctx context.Context, opts options) error {
	if err := opts.validate(); err != nil {
		return err
	}

	scheme := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(scheme); err != nil {
		return fmt.Errorf("build scheme: %w", err)
	}
	if err := nadv1.AddToScheme(scheme); err != nil {
		return fmt.Errorf("build scheme: %w", err)
	}

	cfg, err := ctrl.GetConfig()
	if err != nil {
		return fmt.Errorf("load kubeconfig: %w", err)
	}

	enabledNamespaces := labels.SelectorFromSet(labels.Set{meta.LabelEnabled: meta.LabelEnabledValue})
	mgr, err := ctrl.NewManager(cfg, ctrl.Options{
		Scheme: scheme,
		Cache: cache.Options{ByObject: map[client.Object]cache.ByObject{
			&appsv1.DaemonSet{}: {Namespaces: map[string]cache.Config{opts.namespace: {}}},
			&corev1.Namespace{}: {Label: enabledNamespaces},
		}},
		Metrics:                       metricsserver.Options{BindAddress: metricsDisabled},
		HealthProbeBindAddress:        opts.probeAddress,
		LeaderElection:                opts.leaderElect,
		LeaderElectionID:              leaderElectionID,
		LeaderElectionNamespace:       opts.namespace,
		LeaderElectionReleaseOnCancel: true,
	})
	if err != nil {
		return fmt.Errorf("create manager: %w", err)
	}

	if err := mgr.AddHealthzCheck("ping", healthz.Ping); err != nil {
		return fmt.Errorf("add health check: %w", err)
	}
	if err := mgr.AddReadyzCheck("ping", healthz.Ping); err != nil {
		return fmt.Errorf("add readiness check: %w", err)
	}

	reconciler := &controller.OVSReconciler{
		Client: mgr.GetClient(),
		Params: controller.DaemonSetParams{
			Namespace:  opts.namespace,
			OVSImage:   opts.ovsImage,
			AgentImage: opts.agentImage,
			Network:    opts.network,
		},
	}
	if err := reconciler.SetupWithManager(mgr); err != nil {
		return fmt.Errorf("set up ovs reconciler: %w", err)
	}

	addonReconciler := &controller.AddonReconciler{
		Client:    mgr.GetClient(),
		APIReader: mgr.GetAPIReader(),
		Namespace: opts.namespace,
		Enabled:   opts.enabledAddons(),
	}
	if err := addonReconciler.SetupWithManager(mgr); err != nil {
		return fmt.Errorf("set up addon reconciler: %w", err)
	}

	if opts.installOVSCNI {
		nodeReconciler := &controller.NodeResourceReconciler{Client: mgr.GetClient()}
		if err := nodeReconciler.SetupWithManager(mgr); err != nil {
			return fmt.Errorf("set up node resource reconciler: %w", err)
		}
	}

	if opts.network.Mode == config.ModePrimary {
		return mgr.Start(ctx)
	}

	nadReconciler := &controller.NADReconciler{
		Client:   mgr.GetClient(),
		Recorder: mgr.GetEventRecorder(meta.OperatorName),
		Params: controller.NADParams{
			Bridge: opts.network.Bridge,
			MTU:    opts.network.MTU,
			Range:  opts.secondaryRange,
		},
	}
	if err := nadReconciler.SetupWithManager(mgr); err != nil {
		return fmt.Errorf("set up nad reconciler: %w", err)
	}

	return mgr.Start(ctx)
}
