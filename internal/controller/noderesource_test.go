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
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/patrostkowski/ovs-operator/internal/meta"
)

func TestNodeResourceReconciler(t *testing.T) {
	const bridgeResource = ovsCNIResourcePrefix + "br-ovs"
	for _, labeled := range []bool{true, false} {
		resources := corev1.ResourceList{
			bridgeResource:     resource.MustParse("1k"),
			corev1.ResourceCPU: resource.MustParse("4"),
		}
		node := &corev1.Node{
			ObjectMeta: metav1.ObjectMeta{Name: "node1"},
			Status:     corev1.NodeStatus{Capacity: resources, Allocatable: resources.DeepCopy()},
		}
		if labeled {
			node.Labels = map[string]string{meta.LabelEnabled: meta.LabelEnabledValue}
		}
		cl := fake.NewClientBuilder().WithObjects(node).WithStatusSubresource(node).Build()
		key := client.ObjectKeyFromObject(node)
		if _, err := (&NodeResourceReconciler{Client: cl}).Reconcile(t.Context(), ctrl.Request{NamespacedName: key}); err != nil {
			t.Fatal(err)
		}
		if err := cl.Get(t.Context(), key, node); err != nil {
			t.Fatal(err)
		}
		for _, list := range []corev1.ResourceList{node.Status.Capacity, node.Status.Allocatable} {
			if _, kept := list[bridgeResource]; kept != labeled {
				t.Errorf("labeled=%v: bridge resource kept=%v", labeled, kept)
			}
			if _, ok := list[corev1.ResourceCPU]; !ok {
				t.Error("cpu was removed")
			}
		}
	}
}
