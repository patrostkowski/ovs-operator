// Package agent configures Open vSwitch on the local node.
package agent

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"sync/atomic"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/util/workqueue"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
	"sigs.k8s.io/controller-runtime/pkg/source"

	"github.com/patrostkowski/ovs-operator/internal/config"
	"github.com/patrostkowski/ovs-operator/internal/ovsdb"
)

const (
	controllerName = "tunnels"

	// resyncInterval bounds how long manual changes in OVS survive.
	resyncInterval = 30 * time.Second

	tunnelNamePrefix    = "tun-"
	tunnelNameHashBytes = 4
)

// OVS is the local Open vSwitch.
type OVS interface {
	Sync(ctx context.Context, desired ovsdb.State) (bool, error)
	Check(ctx context.Context, desired ovsdb.State) error
}

// TunnelReconciler keeps the bridge and a tunnel to every other enabled node.
type TunnelReconciler struct {
	// Client must only see enabled nodes.
	Client   client.Reader
	OVS      OVS
	Network  config.Network
	NodeName string

	synced atomic.Pointer[ovsdb.State]
}

// Reconcile syncs all tunnels at once, whatever node triggered it.
func (r *TunnelReconciler) Reconcile(ctx context.Context, _ ctrl.Request) (ctrl.Result, error) {
	log := ctrl.LoggerFrom(ctx)

	var nodes corev1.NodeList
	if err := r.Client.List(ctx, &nodes); err != nil {
		return ctrl.Result{}, fmt.Errorf("list nodes: %w", err)
	}

	desired := ovsdb.State{Bridge: r.Network.Bridge, MTU: r.Network.MTU, Tunnels: r.tunnels(nodes.Items)}
	changed, err := r.OVS.Sync(ctx, desired)
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("sync ovs: %w", err)
	}
	r.synced.Store(&desired)

	if changed {
		log.Info("updated ovs", "bridge", desired.Bridge, "tunnels", len(desired.Tunnels))
		return ctrl.Result{RequeueAfter: resyncInterval}, nil
	}
	if err := r.OVS.Check(ctx, desired); err != nil {
		log.Error(err, "ovs is not healthy")
	}
	return ctrl.Result{RequeueAfter: resyncInterval}, nil
}

// Ready passes once the bridge and all tunnels are up in OVS.
func (r *TunnelReconciler) Ready(req *http.Request) error {
	desired := r.synced.Load()
	if desired == nil {
		return errors.New("ovs is not configured yet")
	}
	return r.OVS.Check(req.Context(), *desired)
}

func (r *TunnelReconciler) tunnels(nodes []corev1.Node) []ovsdb.Tunnel {
	tunnels := make([]ovsdb.Tunnel, 0, len(nodes))
	for i := range nodes {
		ip := internalIPv4(&nodes[i])
		if nodes[i].Name == r.NodeName || ip == "" {
			continue
		}
		tunnels = append(tunnels, ovsdb.Tunnel{
			Name:     tunnelName(nodes[i].Name),
			Node:     nodes[i].Name,
			Type:     r.Network.TunnelType,
			RemoteIP: ip,
			Key:      r.Network.TunnelKey,
			Port:     r.Network.EffectiveTunnelPort(),
		})
	}
	slices.SortFunc(tunnels, func(a, b ovsdb.Tunnel) int { return cmp.Compare(a.Name, b.Name) })
	return tunnels
}

// tunnelName hashes the node name to fit the 15 character interface name limit.
func tunnelName(node string) string {
	sum := sha256.Sum256([]byte(node))
	return tunnelNamePrefix + hex.EncodeToString(sum[:tunnelNameHashBytes])
}

func internalIPv4(node *corev1.Node) string {
	for _, address := range node.Status.Addresses {
		if address.Type != corev1.NodeInternalIP {
			continue
		}
		if ip, err := netip.ParseAddr(address.Address); err == nil && ip.Is4() {
			return address.Address
		}
	}
	return ""
}

// SetupWithManager registers the reconciler.
func (r *TunnelReconciler) SetupWithManager(mgr ctrl.Manager) error {
	request := reconcile.Request{NamespacedName: client.ObjectKey{Name: r.NodeName}}
	toRequest := func(context.Context, client.Object) []reconcile.Request {
		return []reconcile.Request{request}
	}

	return ctrl.NewControllerManagedBy(mgr).
		Named(controllerName).
		Watches(&corev1.Node{}, handler.EnqueueRequestsFromMapFunc(toRequest), builder.WithPredicates(addressChanged())).
		WatchesRawSource(source.Func(func(_ context.Context, queue workqueue.TypedRateLimitingInterface[reconcile.Request]) error {
			queue.Add(request)
			return nil
		})).
		Complete(r)
}

// addressChanged drops the frequent node status heartbeats.
func addressChanged() predicate.Predicate {
	return predicate.Funcs{UpdateFunc: func(e event.UpdateEvent) bool {
		before, okBefore := e.ObjectOld.(*corev1.Node)
		after, okAfter := e.ObjectNew.(*corev1.Node)
		return okBefore && okAfter && internalIPv4(before) != internalIPv4(after)
	}}
}
