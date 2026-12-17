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
