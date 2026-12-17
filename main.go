package main

import (
	"os"

	"github.com/spf13/cobra"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"

	"github.com/patrostkowski/ovs-operator/cmd/agent"
	"github.com/patrostkowski/ovs-operator/cmd/controller"
)

func main() {
	root := &cobra.Command{
		Use:          "ovs-operator",
		Short:        "Deploy and configure Open vSwitch on Kubernetes nodes",
		SilenceUsage: true,
		PersistentPreRun: func(*cobra.Command, []string) {
			ctrl.SetLogger(zap.New())
		},
	}
	root.AddCommand(controller.NewCommand(), agent.NewCommand())

	if err := root.ExecuteContext(ctrl.SetupSignalHandler()); err != nil {
		os.Exit(1)
	}
}
