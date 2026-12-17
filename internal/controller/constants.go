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
