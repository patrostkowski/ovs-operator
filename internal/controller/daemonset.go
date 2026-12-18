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

import (
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	appsv1ac "k8s.io/client-go/applyconfigurations/apps/v1"
	corev1ac "k8s.io/client-go/applyconfigurations/core/v1"
	metav1ac "k8s.io/client-go/applyconfigurations/meta/v1"

	"github.com/patrostkowski/ovs-operator/internal/cni"
	"github.com/patrostkowski/ovs-operator/internal/config"
	"github.com/patrostkowski/ovs-operator/internal/meta"
)

// DaemonSetParams are the inputs for the ovs DaemonSet.
type DaemonSetParams struct {
	Namespace  string
	OVSImage   string
	AgentImage string
	Network    config.Network
}

func ovsDaemonSet(p DaemonSetParams) *appsv1ac.DaemonSetApplyConfiguration {
	selector := map[string]string{labelName: ovsName}
	labels := map[string]string{labelName: ovsName, meta.LabelManagedBy: meta.OperatorName}

	podSpec := corev1ac.PodSpec().
		WithServiceAccountName(agentServiceAccount).
		WithHostNetwork(true).
		WithPriorityClassName(priorityNodeCritical).
		WithTerminationGracePeriodSeconds(terminationGracePeriodSecs).
		WithNodeSelector(map[string]string{
			corev1.LabelOSStable: string(corev1.Linux),
			meta.LabelEnabled:    meta.LabelEnabledValue,
		}).
		WithTolerations(corev1ac.Toleration().WithOperator(corev1.TolerationOpExists)).
		WithVolumes(
			hostPathVolume(volumeRun, meta.OVSRunDir, corev1.HostPathDirectoryOrCreate),
			hostPathVolume(volumeModules, modulesDir, corev1.HostPathDirectory),
		).
		WithInitContainers(checkHostOVSContainer(p.OVSImage)).
		WithContainers(ovsContainer(p), agentContainer(p))

	if p.Network.Mode == config.ModePrimary {
		podSpec.WithVolumes(
			hostPathVolume(volumeCNIConf, cni.ConfDir, corev1.HostPathDirectoryOrCreate),
			hostPathVolume(volumeCNIBin, cni.BinDir, corev1.HostPathDirectoryOrCreate),
		)
	}

	return appsv1ac.DaemonSet(ovsName, p.Namespace).
		WithLabels(labels).
		WithSpec(appsv1ac.DaemonSetSpec().
			WithSelector(metav1ac.LabelSelector().WithMatchLabels(selector)).
			WithTemplate(corev1ac.PodTemplateSpec().
				WithLabels(labels).
				WithSpec(podSpec)))
}

func checkHostOVSContainer(image string) *corev1ac.ContainerApplyConfiguration {
	return corev1ac.Container().
		WithName(initContainerName).
		WithImage(image).
		WithCommand(checkHostOVSCommand).
		WithTerminationMessagePolicy(corev1.TerminationMessageFallbackToLogsOnError).
		WithSecurityContext(corev1ac.SecurityContext().WithPrivileged(true)).
		WithVolumeMounts(runMount())
}

func ovsContainer(p DaemonSetParams) *corev1ac.ContainerApplyConfiguration {
	return corev1ac.Container().
		WithName(ovsName).
		WithImage(p.OVSImage).
		WithEnv(corev1ac.EnvVar().WithName(envTunnelType).WithValue(p.Network.TunnelType)).
		WithSecurityContext(corev1ac.SecurityContext().WithPrivileged(true)).
		WithVolumeMounts(
			runMount(),
			corev1ac.VolumeMount().WithName(volumeModules).WithMountPath(modulesDir).WithReadOnly(true),
		).
		// The agent needs OVS to clean up an unlabeled node.
		WithLifecycle(corev1ac.Lifecycle().WithPreStop(corev1ac.LifecycleHandler().
			WithExec(corev1ac.ExecAction().WithCommand(waitForAgentCommand)))).
		WithReadinessProbe(execProbe(ovsAlive)).
		WithLivenessProbe(execProbe(ovsAlive).WithInitialDelaySeconds(ovsLivenessInitialDelay))
}

func agentContainer(p DaemonSetParams) *corev1ac.ContainerApplyConfiguration {
	mounts := []*corev1ac.VolumeMountApplyConfiguration{runMount()}
	if p.Network.Mode == config.ModePrimary {
		mounts = append(mounts,
			corev1ac.VolumeMount().WithName(volumeCNIConf).WithMountPath(cni.ConfDir),
			corev1ac.VolumeMount().WithName(volumeCNIBin).WithMountPath(cni.BinDir),
		)
	}

	return corev1ac.Container().
		WithName(agentName).
		WithImage(p.AgentImage).
		WithArgs(meta.CommandAgent).
		WithArgs(p.Network.Args()...).
		WithEnv(corev1ac.EnvVar().
			WithName(meta.EnvNodeName).
			WithValueFrom(corev1ac.EnvVarSource().
				WithFieldRef(corev1ac.ObjectFieldSelector().WithFieldPath(fieldPathNodeName)))).
		// The OVSDB socket is only accessible to root.
		WithSecurityContext(corev1ac.SecurityContext().
			WithRunAsUser(rootUser).
			WithRunAsNonRoot(false).
			WithPrivileged(true)).
		WithVolumeMounts(mounts...).
		WithReadinessProbe(agentProbe(readyzPath)).
		WithLivenessProbe(agentProbe(healthzPath))
}

func runMount() *corev1ac.VolumeMountApplyConfiguration {
	return corev1ac.VolumeMount().WithName(volumeRun).WithMountPath(meta.OVSRunDir)
}

func hostPathVolume(name, path string, pathType corev1.HostPathType) *corev1ac.VolumeApplyConfiguration {
	return corev1ac.Volume().
		WithName(name).
		WithHostPath(corev1ac.HostPathVolumeSource().WithPath(path).WithType(pathType))
}

func execProbe(command []string) *corev1ac.ProbeApplyConfiguration {
	return corev1ac.Probe().
		WithExec(corev1ac.ExecAction().WithCommand(command...)).
		WithPeriodSeconds(probePeriodSeconds).
		WithTimeoutSeconds(probeTimeoutSeconds)
}

func agentProbe(path string) *corev1ac.ProbeApplyConfiguration {
	return corev1ac.Probe().
		WithHTTPGet(corev1ac.HTTPGetAction().
			WithHost(meta.LoopbackAddress).
			WithPort(intstr.FromInt32(meta.AgentHealthPort)).
			WithPath(path)).
		WithPeriodSeconds(probePeriodSeconds).
		WithTimeoutSeconds(probeTimeoutSeconds)
}
