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

// Package meta holds names shared by the controller and the agent.
package meta

const (
	// Domain prefixes every label and annotation owned by ovs-operator.
	Domain = "ovs-operator.dev"

	// LabelEnabled opts a node or namespace in to ovs-operator.
	LabelEnabled = Domain + "/enabled"
	// LabelEnabledValue is the only value of LabelEnabled that opts in.
	LabelEnabledValue = "true"

	// LabelManagedBy marks every object the operator owns.
	LabelManagedBy = "app.kubernetes.io/managed-by"

	// OperatorName is the field manager and managed-by value.
	OperatorName = "ovs-operator"

	// EnvNodeName tells the agent which node it runs on.
	EnvNodeName = "NODE_NAME"

	// CommandAgent is the agent subcommand name.
	CommandAgent = "agent"
	// FlagHealthProbeBindAddress is the health endpoint flag of both subcommands.
	FlagHealthProbeBindAddress = "health-probe-bind-address"

	// OVSRunDir holds the OVS sockets and conf.db, on the host and in containers.
	OVSRunDir = "/var/run/openvswitch"
	// OVSDBSocket is the local OVSDB server socket.
	OVSDBSocket = OVSRunDir + "/db.sock"

	// AgentStoppingFile exists while the agent shuts down and still needs OVS.
	AgentStoppingFile = OVSRunDir + "/agent.stopping"

	// LoopbackAddress keeps health endpoints off the node network.
	LoopbackAddress = "127.0.0.1"
	// ControllerHealthPort is the controller's health port on the host network.
	ControllerHealthPort = 9440
	// AgentHealthPort is the agent's health port on the host network.
	AgentHealthPort = 9441
)
