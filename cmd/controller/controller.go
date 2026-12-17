// Package controller provides the controller subcommand.
package controller

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"

	"github.com/spf13/cobra"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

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
)

type options struct {
	network      config.Network
	namespace    string
	ovsImage     string
	agentImage   string
	probeAddress string
	leaderElect  bool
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

	for _, name := range []string{flagOVSImage, flagAgentImage} {
		if err := cmd.MarkFlagRequired(name); err != nil {
			panic(err)
		}
	}

	return cmd
}

func run(ctx context.Context, opts options) error {
	if opts.namespace == "" {
		return errors.New("--" + flagNamespace + " or " + envPodNamespace + " must be set")
	}
	if err := opts.network.Validate(); err != nil {
		return err
	}

	scheme := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(scheme); err != nil {
		return fmt.Errorf("build scheme: %w", err)
	}

	cfg, err := ctrl.GetConfig()
	if err != nil {
		return fmt.Errorf("load kubeconfig: %w", err)
	}

	mgr, err := ctrl.NewManager(cfg, ctrl.Options{
		Scheme:                        scheme,
		Cache:                         cache.Options{DefaultNamespaces: map[string]cache.Config{opts.namespace: {}}},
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

	return mgr.Start(ctx)
}
