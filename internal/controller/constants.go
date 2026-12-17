package controller

const (
	ovsName             = "ovs"
	agentName           = "agent"
	agentServiceAccount = "ovs-agent"

	initContainerName    = "check-host-ovs"
	checkHostOVSCommand  = "/usr/local/bin/check-host-ovs"
	priorityNodeCritical = "system-node-critical"

	labelName      = "app.kubernetes.io/name"
	labelManagedBy = "app.kubernetes.io/managed-by"

	volumeRun     = "run-openvswitch"
	volumeModules = "lib-modules"
	modulesDir    = "/lib/modules"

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
