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

	appsv1 "k8s.io/api/apps/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/patrostkowski/ovs-operator/internal/meta"
)

func TestReconcileAppliesAndRestoresDaemonSet(t *testing.T) {
	ctx := t.Context()
	params := DaemonSetParams{Namespace: "test", OVSImage: "ovs:test", AgentImage: "agent:test"}
	cl := fake.NewClientBuilder().Build()
	r := &OVSReconciler{Client: cl, Params: params}
	key := client.ObjectKey{Namespace: params.Namespace, Name: ovsName}

	reconcileAndGet := func() *appsv1.DaemonSet {
		t.Helper()
		if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: key}); err != nil {
			t.Fatal(err)
		}
		ds := &appsv1.DaemonSet{}
		if err := cl.Get(ctx, key, ds); err != nil {
			t.Fatal(err)
		}
		return ds
	}

	ds := reconcileAndGet()
	spec := ds.Spec.Template.Spec
	if got := spec.NodeSelector[meta.LabelEnabled]; got != meta.LabelEnabledValue {
		t.Errorf("node selector %s = %q", meta.LabelEnabled, got)
	}
	if !spec.HostNetwork {
		t.Error("expected hostNetwork")
	}
	if len(spec.Containers) != 2 || spec.Containers[0].Name != ovsName || spec.Containers[1].Name != agentName {
		t.Fatalf("unexpected containers: %+v", spec.Containers)
	}

	ds.Spec.Template.Spec.Containers[0].Image = "drifted:test"
	if err := cl.Update(ctx, ds); err != nil {
		t.Fatal(err)
	}
	if got := reconcileAndGet().Spec.Template.Spec.Containers[0].Image; got != params.OVSImage {
		t.Errorf("image after drift = %q, want %q", got, params.OVSImage)
	}
}
