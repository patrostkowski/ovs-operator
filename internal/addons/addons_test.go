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

package addons

import (
	"slices"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/patrostkowski/ovs-operator/internal/meta"
)

func TestRender(t *testing.T) {
	const namespace = "test"
	wantKinds := map[Addon][]string{
		OVSCNI:      {"ClusterRole", "ClusterRoleBinding", "DaemonSet", "ServiceAccount"},
		Multus:      {"ClusterRole", "ClusterRoleBinding", "ConfigMap", "CustomResourceDefinition", "DaemonSet", "ServiceAccount"},
		Whereabouts: {"ClusterRole", "ClusterRoleBinding", "ConfigMap", "CustomResourceDefinition", "DaemonSet", "ServiceAccount"},
	}

	for addon, want := range wantKinds {
		t.Run(string(addon), func(t *testing.T) {
			objects, err := Render(addon, namespace)
			if err != nil {
				t.Fatal(err)
			}

			var kinds []string
			for _, obj := range objects {
				kinds = append(kinds, obj.GetKind())
				if obj.GetLabels()[meta.LabelManagedBy] != meta.OperatorName || obj.GetLabels()[LabelAddon] != string(addon) {
					t.Errorf("%s %s is not labeled", obj.GetKind(), obj.GetName())
				}
				if ns := obj.GetNamespace(); ns != "" && ns != namespace {
					t.Errorf("%s %s is in namespace %s", obj.GetKind(), obj.GetName(), ns)
				}

				switch obj.GetKind() {
				case kindClusterRoleBinding:
					var binding rbacv1.ClusterRoleBinding
					convert(t, obj.Object, &binding)
					if len(binding.Subjects) != 1 || binding.Subjects[0].Namespace != namespace {
						t.Errorf("unexpected subjects %+v", binding.Subjects)
					}
				case kindDaemonSet:
					var ds appsv1.DaemonSet
					convert(t, obj.Object, &ds)
					_, onOVSNodes := ds.Spec.Template.Spec.NodeSelector[meta.LabelEnabled]
					if onOVSNodes != (addon == OVSCNI) {
						t.Errorf("node selector = %v", ds.Spec.Template.Spec.NodeSelector)
					}
				}
			}
			slices.Sort(kinds)
			if got := slices.Compact(kinds); !slices.Equal(got, want) {
				t.Errorf("kinds = %v, want %v", got, want)
			}
		})
	}
}

func convert(t *testing.T, from map[string]any, to any) {
	t.Helper()
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(from, to); err != nil {
		t.Fatal(err)
	}
}
