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

// Package addons renders the pinned upstream manifests the operator installs.
package addons

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/yaml"

	"github.com/patrostkowski/ovs-operator/internal/meta"
)

// Addon names one of the embedded manifests.
type Addon string

const (
	OVSCNI      Addon = "ovs-cni"
	Multus      Addon = "multus"
	Whereabouts Addon = "whereabouts"

	// LabelAddon names the add-on an object belongs to.
	LabelAddon = meta.Domain + "/addon"

	kindDaemonSet          = "DaemonSet"
	kindClusterRoleBinding = "ClusterRoleBinding"

	manifestDir     = "manifests/"
	manifestExt     = ".yaml"
	yamlBufferBytes = 4096
)

//go:embed manifests/*.yaml
var manifests embed.FS

// Render returns the objects of addon, adapted to run in namespace.
func Render(addon Addon, namespace string) ([]*unstructured.Unstructured, error) {
	data, err := manifests.ReadFile(manifestDir + string(addon) + manifestExt)
	if err != nil {
		return nil, fmt.Errorf("read %s manifest: %w", addon, err)
	}

	var objects []*unstructured.Unstructured
	decoder := yaml.NewYAMLOrJSONDecoder(bytes.NewReader(data), yamlBufferBytes)
	for {
		obj := &unstructured.Unstructured{}
		err := decoder.Decode(obj)
		if errors.Is(err, io.EOF) {
			return objects, nil
		}
		if err != nil {
			return nil, fmt.Errorf("decode %s manifest: %w", addon, err)
		}
		if len(obj.Object) == 0 {
			continue
		}
		if err := adapt(obj, addon, namespace); err != nil {
			return nil, fmt.Errorf("adapt %s %s: %w", obj.GetKind(), obj.GetName(), err)
		}
		objects = append(objects, obj)
	}
}

func adapt(obj *unstructured.Unstructured, addon Addon, namespace string) error {
	labels := obj.GetLabels()
	if labels == nil {
		labels = map[string]string{}
	}
	labels[meta.LabelManagedBy] = meta.OperatorName
	labels[LabelAddon] = string(addon)
	obj.SetLabels(labels)

	if obj.GetNamespace() != "" {
		obj.SetNamespace(namespace)
	}

	switch obj.GetKind() {
	case kindClusterRoleBinding:
		return setSubjectNamespace(obj, namespace)
	case kindDaemonSet:
		return setScheduling(obj, addon)
	}
	return nil
}

func setSubjectNamespace(obj *unstructured.Unstructured, namespace string) error {
	subjects, _, err := unstructured.NestedSlice(obj.Object, "subjects")
	if err != nil {
		return err
	}
	for _, s := range subjects {
		subject, ok := s.(map[string]any)
		if !ok {
			return errors.New("subject is not an object")
		}
		subject["namespace"] = namespace
	}
	return unstructured.SetNestedSlice(obj.Object, subjects, "subjects")
}

// setScheduling tolerates every taint, and keeps ovs-cni on the nodes that run OVS.
func setScheduling(obj *unstructured.Unstructured, addon Addon) error {
	podSpec := []string{"spec", "template", "spec"}

	tolerations := []any{map[string]any{"operator": "Exists"}}
	if err := unstructured.SetNestedSlice(obj.Object, tolerations, append(podSpec, "tolerations")...); err != nil {
		return err
	}
	if addon != OVSCNI {
		return nil
	}
	return unstructured.SetNestedField(obj.Object, meta.LabelEnabledValue, append(podSpec, "nodeSelector", meta.LabelEnabled)...)
}
