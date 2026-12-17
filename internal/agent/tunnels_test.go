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

func TestTunnelNameFitsInterfaceLimit(t *testing.T) {
	if got := len(tunnelName("a-very-long-node-name.example.internal")); got > 15 {
		t.Errorf("tunnel name has %d characters", got)
	}
}
