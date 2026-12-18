{{- define "ovs-operator.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "ovs-operator.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 40 | trimSuffix "-" }}
{{- else if contains (include "ovs-operator.name" .) .Release.Name }}
{{- .Release.Name | trunc 40 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name (include "ovs-operator.name" .) | trunc 40 | trimSuffix "-" }}
{{- end }}
{{- end }}

{{- define "ovs-operator.managerName" -}}
{{ include "ovs-operator.fullname" . }}-controller-manager
{{- end }}

{{- define "ovs-operator.agentRoleName" -}}
{{ include "ovs-operator.fullname" . }}-agent
{{- end }}

{{/* The operator puts this name into the ovs DaemonSet, so it is not configurable. */}}
{{- define "ovs-operator.agentServiceAccountName" -}}
ovs-agent
{{- end }}

{{/* hack/uninstall.sh finds the controller manager by the fixed app.kubernetes.io/name. */}}
{{- define "ovs-operator.selectorLabels" -}}
app.kubernetes.io/name: ovs-operator
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- define "ovs-operator.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{ include "ovs-operator.selectorLabels" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{- define "ovs-operator.operatorImage" -}}
{{ .Values.images.operator.repository }}:{{ .Values.images.operator.tag | default .Chart.AppVersion }}
{{- end }}

{{- define "ovs-operator.ovsImage" -}}
{{ .Values.images.ovs.repository }}:{{ .Values.images.ovs.tag | default .Chart.AppVersion }}
{{- end }}

{{/* Names of the cluster-wide objects that the enabled add-ons need, as YAML. */}}
{{- define "ovs-operator.addonObjects" -}}
{{- $roles := list }}{{- $bindings := list }}{{- $crds := list }}
{{- if .Values.addons.ovsCNI.install }}
{{- $roles = append $roles "ovs-cni-marker-cr" }}
{{- $bindings = append $bindings "ovs-cni-marker-crb" }}
{{- end }}
{{- if and (eq .Values.mode "secondary") .Values.addons.multus.install }}
{{- $roles = append $roles "multus" }}
{{- $bindings = append $bindings "multus" }}
{{- $crds = append $crds "network-attachment-definitions.k8s.cni.cncf.io" }}
{{- end }}
{{- if and (eq .Values.mode "secondary") .Values.addons.whereabouts.install }}
{{- $roles = append $roles "whereabouts-cni" }}
{{- $bindings = append $bindings "whereabouts" }}
{{- $crds = concat $crds (list "ippools.whereabouts.cni.cncf.io" "nodeslicepools.whereabouts.cni.cncf.io" "overlappingrangeipreservations.whereabouts.cni.cncf.io") }}
{{- end }}
{{- dict "roles" $roles "bindings" $bindings "crds" $crds | toYaml }}
{{- end }}
