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
