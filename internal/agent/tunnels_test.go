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

package agent

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/patrostkowski/ovs-operator/internal/config"
	"github.com/patrostkowski/ovs-operator/internal/hostnet"
	"github.com/patrostkowski/ovs-operator/internal/ovsdb"
)

type fakeOVS struct {
	state    ovsdb.State
	syncErr  error
	checkErr error
}

func (f *fakeOVS) Sync(_ context.Context, desired ovsdb.State) (bool, error) {
	f.state = desired
	return true, f.syncErr
}

func (f *fakeOVS) Changes() <-chan struct{} { return nil }

func (f *fakeOVS) Check(context.Context, ovsdb.State) error { return f.checkErr }

func node(name string, ips ...string) *corev1.Node {
	n := &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: name}}
	for _, ip := range ips {
		n.Status.Addresses = append(n.Status.Addresses, corev1.NodeAddress{Type: corev1.NodeInternalIP, Address: ip})
	}
	return n
}

func TestReconcileBuildsOneTunnelPerPeer(t *testing.T) {
	ovs := &fakeOVS{}
	r := &TunnelReconciler{
		Client: fake.NewClientBuilder().WithObjects(
			node("node1", "10.0.0.11"),
			node("node2", "fd00::2", "10.0.0.12"),
			node("node3"),
		).Build(),
		OVS:      ovs,
		Network:  config.Network{Bridge: "br-ovs", TunnelType: config.TunnelGeneve, TunnelKey: 100, MTU: 1450},
		NodeName: "node1",
	}
	ready := func() error { return r.Ready(httptest.NewRequest("GET", "/readyz", nil)) }

	if ready() == nil {
		t.Error("must not be ready before the first sync")
	}

	ovs.syncErr = errors.New("down")
	if _, err := r.Reconcile(t.Context(), ctrl.Request{}); err == nil || ready() == nil {
		t.Error("a failed sync must return an error and stay not ready")
	}

	ovs.syncErr = nil
	if _, err := r.Reconcile(t.Context(), ctrl.Request{}); err != nil {
		t.Fatal(err)
	}
	if len(ovs.state.Tunnels) != 1 {
		t.Fatalf("expected only node2, got %+v", ovs.state.Tunnels)
	}
	want := ovsdb.Tunnel{
		Name: tunnelName("node2"), Node: "node2", Type: config.TunnelGeneve,
		RemoteIP: "10.0.0.12", Key: 100, Port: 6081,
	}
	if got := ovs.state.Tunnels[0]; got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if err := ready(); err != nil {
		t.Errorf("expected ready, got %v", err)
	}

	ovs.checkErr = errors.New("tunnel down")
	if ready() == nil {
		t.Error("must not be ready while a tunnel is down")
	}
}

type fakePrimary struct {
	podCIDR string
	err     error
}

func (f *fakePrimary) Ensure(podCIDR string) error {
	f.podCIDR = podCIDR
	return f.err
}

func TestReconcilePrimary(t *testing.T) {
	self := node("node1", "10.0.0.11")
	self.Spec.PodCIDRs = []string{"fd00::/64", "10.244.1.0/24"}
	primary := &fakePrimary{err: hostnet.ErrNotReady}
	r := &TunnelReconciler{
		Client:   fake.NewClientBuilder().WithObjects(self).Build(),
		OVS:      &fakeOVS{},
		NodeName: "node1",
		Primary:  primary,
	}
	ready := func() error { return r.Ready(httptest.NewRequest("GET", "/readyz", nil)) }

	result, err := r.Reconcile(t.Context(), ctrl.Request{})
	if err != nil || result.RequeueAfter != notReadyInterval || ready() == nil {
		t.Errorf("must retry and stay not ready: %+v %v", result, err)
	}
	primary.err = nil
	if _, err := r.Reconcile(t.Context(), ctrl.Request{}); err != nil || ready() != nil {
		t.Errorf("must become ready: %v", err)
	}
	if primary.podCIDR != "10.244.1.0/24" {
		t.Errorf("podCIDR = %q, want the IPv4 one", primary.podCIDR)
	}
}

func TestTunnelNameFitsInterfaceLimit(t *testing.T) {
	if got := len(tunnelName("a-very-long-node-name.example.internal")); got > 15 {
		t.Errorf("tunnel name has %d characters", got)
	}
}
