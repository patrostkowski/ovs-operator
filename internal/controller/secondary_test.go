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
	"encoding/json"
	"testing"

	nadv1 "github.com/k8snetworkplumbingwg/network-attachment-definition-client/pkg/apis/k8s.cni.cncf.io/v1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/events"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/patrostkowski/ovs-operator/internal/addons"
	"github.com/patrostkowski/ovs-operator/internal/cni"
	"github.com/patrostkowski/ovs-operator/internal/meta"
)

func testScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{
		clientgoscheme.AddToScheme, nadv1.AddToScheme, apiextensionsv1.AddToScheme,
	} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	return scheme
}

func TestNADReconciler(t *testing.T) {
	const ns = "apps"
	ctx := t.Context()
	recorder := events.NewFakeRecorder(1)
	cl := fake.NewClientBuilder().WithScheme(testScheme(t)).
		WithObjects(&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}}).Build()
	r := &NADReconciler{
		Client: cl, Recorder: recorder,
		Params: NADParams{Bridge: "br-ovs", MTU: 1450, Range: "192.168.100.0/24"},
	}
	run := func() {
		t.Helper()
		if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKey{Name: ns}}); err != nil {
			t.Fatal(err)
		}
	}
	get := func() (*nadv1.NetworkAttachmentDefinition, error) {
		nad := &nadv1.NetworkAttachmentDefinition{}
		return nad, cl.Get(ctx, client.ObjectKey{Namespace: ns, Name: nadName}, nad)
	}

	run()
	nad, err := get()
	if err != nil {
		t.Fatal(err)
	}
	var got cni.OVS[cni.Whereabouts]
	if err := json.Unmarshal([]byte(nad.Spec.Config), &got); err != nil {
		t.Fatal(err)
	}
	want := cni.OVS[cni.Whereabouts]{
		CNIVersion: "0.4.0", Type: "ovs", Bridge: "br-ovs", MTU: 1450,
		IPAM: cni.Whereabouts{Type: "whereabouts", Range: "192.168.100.0/24"},
	}
	if got != want {
		t.Errorf("config = %+v, want %+v", got, want)
	}

	nad.Spec.Config = "{}"
	if err := cl.Update(ctx, nad); err != nil {
		t.Fatal(err)
	}
	run()
	if nad, _ = get(); nad.Spec.Config == "{}" {
		t.Error("drift was not repaired")
	}

	// The cache drops a namespace once its label is gone, which looks like a deletion.
	if err := cl.Delete(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}}); err != nil {
		t.Fatal(err)
	}
	run()
	if _, err := get(); !apierrors.IsNotFound(err) {
		t.Errorf("nad must be deleted, got %v", err)
	}
}

func TestNADReconcilerLeavesForeignNAD(t *testing.T) {
	const ns = "apps"
	ctx := t.Context()
	foreign := &nadv1.NetworkAttachmentDefinition{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: nadName},
		Spec:       nadv1.NetworkAttachmentDefinitionSpec{Config: "theirs"},
	}
	namespace := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}}
	recorder := events.NewFakeRecorder(1)
	cl := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(namespace, foreign).Build()
	r := &NADReconciler{Client: cl, Recorder: recorder}
	req := ctrl.Request{NamespacedName: client.ObjectKey{Name: ns}}

	if _, err := r.Reconcile(ctx, req); err != nil {
		t.Fatal(err)
	}
	if len(recorder.Events) != 1 {
		t.Error("expected a warning event")
	}
	if err := cl.Delete(ctx, namespace); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Reconcile(ctx, req); err != nil {
		t.Fatal(err)
	}
	if err := cl.Get(ctx, client.ObjectKeyFromObject(foreign), foreign); err != nil || foreign.Spec.Config != "theirs" {
		t.Errorf("foreign nad was touched: %v %q", err, foreign.Spec.Config)
	}
}

func TestAddonReconciler(t *testing.T) {
	const ns = "test"
	ctx := t.Context()
	req := addonRequest(addons.Multus)
	dsKey := client.ObjectKey{Namespace: ns, Name: "kube-multus-ds"}

	t.Run("installs", func(t *testing.T) {
		cl := fake.NewClientBuilder().WithScheme(testScheme(t)).Build()
		r := &AddonReconciler{Client: cl, APIReader: cl, Namespace: ns}
		for range 2 {
			if _, err := r.Reconcile(ctx, req); err != nil {
				t.Fatal(err)
			}
		}
		if err := cl.Get(ctx, dsKey, &appsv1.DaemonSet{}); err != nil {
			t.Error(err)
		}
	})

	t.Run("refuses to take over", func(t *testing.T) {
		existing := &rbacv1.ClusterRole{ObjectMeta: metav1.ObjectMeta{Name: "multus"}}
		cl := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(existing).Build()
		r := &AddonReconciler{Client: cl, APIReader: cl, Namespace: ns}
		if _, err := r.Reconcile(ctx, req); err == nil {
			t.Error("expected an error")
		}
		if err := cl.Get(ctx, dsKey, &appsv1.DaemonSet{}); !apierrors.IsNotFound(err) {
			t.Errorf("nothing may be installed, got %v", err)
		}
		if err := cl.Get(ctx, client.ObjectKeyFromObject(existing), existing); err != nil || existing.Labels[meta.LabelManagedBy] != "" {
			t.Errorf("existing role was touched: %v %v", err, existing.Labels)
		}
	})
}
