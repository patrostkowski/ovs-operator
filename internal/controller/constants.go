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

package controller

const (
	ovsName             = "ovs"
	agentName           = "agent"
	agentServiceAccount = "ovs-agent"

	initContainerName    = "check-host-ovs"
	checkHostOVSCommand  = "/usr/local/bin/check-host-ovs"
	waitForAgentCommand  = "/usr/local/bin/wait-for-agent"
	priorityNodeCritical = "system-node-critical"

	labelName = "app.kubernetes.io/name"

	volumeRun     = "run-openvswitch"
	volumeModules = "lib-modules"
	modulesDir    = "/lib/modules"
	volumeCNIConf = "cni-conf"
	volumeCNIBin  = "cni-bin"

	// envTunnelType tells start-ovs which tunnel kernel module to load.
	envTunnelType     = "TUNNEL_TYPE"
	fieldPathNodeName = "spec.nodeName"

	healthzPath = "/healthz"
	readyzPath  = "/readyz"

	rootUser = 0

	probePeriodSeconds         = 10
	probeTimeoutSeconds        = 6
	ovsLivenessInitialDelay    = 15
	terminationGracePeriodSecs = 30
)

// ovsAlive asks ovs-vswitchd itself, so a hung daemon fails the probe.
var ovsAlive = []string{"ovs-appctl", "--timeout=5", "version"}
