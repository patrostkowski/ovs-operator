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

// Package agent configures Open vSwitch on the local node.
package agent

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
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
	"github.com/patrostkowski/ovs-operator/internal/hostnet"
	"github.com/patrostkowski/ovs-operator/internal/ovsdb"
)

const (
	controllerName = "tunnels"

	// resyncInterval repairs what does not send a change signal.
	resyncInterval = 30 * time.Second

	tunnelNamePrefix    = "tun-"
	tunnelNameHashBytes = 4

	// notReadyInterval retries while OVS or ovs-cni still start.
	notReadyInterval = time.Second

	macBytes = 6
	// macLocal marks a MAC address as locally administered.
	macLocal = 0x02
)

// OVS is the local Open vSwitch.
type OVS interface {
	Sync(ctx context.Context, desired ovsdb.State) (bool, error)
	Check(ctx context.Context, desired ovsdb.State) error
	Changes() <-chan struct{}
}

// PrimaryNetwork makes the bridge the pod network of this node.
type PrimaryNetwork interface {
	Ensure(podCIDR string) error
}

// TunnelReconciler keeps the bridge and a tunnel to every other enabled node.
type TunnelReconciler struct {
	// Client must only see enabled nodes.
	Client   client.Reader
	OVS      OVS
	Network  config.Network
	NodeName string
	// Primary is nil in secondary mode.
	Primary PrimaryNetwork

	synced atomic.Pointer[ovsdb.State]
}

// Reconcile syncs all tunnels at once, whatever node triggered it.
func (r *TunnelReconciler) Reconcile(ctx context.Context, _ ctrl.Request) (ctrl.Result, error) {
	log := ctrl.LoggerFrom(ctx)

	var nodes corev1.NodeList
	if err := r.Client.List(ctx, &nodes); err != nil {
		return ctrl.Result{}, fmt.Errorf("list nodes: %w", err)
	}

	desired := ovsdb.State{
		Bridge:  r.Network.Bridge,
		HWAddr:  bridgeMAC(r.NodeName),
		MTU:     r.Network.MTU,
		Tunnels: r.tunnels(nodes.Items),
	}
	changed, err := r.OVS.Sync(ctx, desired)
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("sync ovs: %w", err)
	}
	err = r.ensurePrimary(nodes.Items)
	if errors.Is(err, hostnet.ErrNotReady) {
		log.Info("waiting to configure the primary network", "reason", err.Error())
		return ctrl.Result{RequeueAfter: notReadyInterval}, nil
	}
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("configure primary network: %w", err)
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

func (r *TunnelReconciler) ensurePrimary(nodes []corev1.Node) error {
	if r.Primary == nil {
		return nil
	}
	for i := range nodes {
		if nodes[i].Name == r.NodeName {
			return r.Primary.Ensure(podCIDRv4(&nodes[i]))
		}
	}
	return fmt.Errorf("node %s is not labeled: %w", r.NodeName, hostnet.ErrNotReady)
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

// bridgeMAC is stable and unique per node.
func bridgeMAC(node string) string {
	sum := sha256.Sum256([]byte(node))
	mac := net.HardwareAddr(sum[:macBytes])
	mac[0] = macLocal
	return mac.String()
}

func podCIDRv4(node *corev1.Node) string {
	for _, cidr := range node.Spec.PodCIDRs {
		if prefix, err := netip.ParsePrefix(cidr); err == nil && prefix.Addr().Is4() {
			return cidr
		}
	}
	return ""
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
		WatchesRawSource(source.Func(func(ctx context.Context, queue workqueue.TypedRateLimitingInterface[reconcile.Request]) error {
			queue.Add(request)
			go forwardChanges(ctx, r.OVS.Changes(), func() { queue.Add(request) })
			return nil
		})).
		Complete(r)
}

// forwardChanges repairs changes in OVS at once, because an unprotected tunnel can loop.
func forwardChanges(ctx context.Context, changes <-chan struct{}, enqueue func()) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-changes:
			enqueue()
		}
	}
}

// addressChanged reacts to a new node IP or pod CIDR, and drops the frequent node status heartbeats.
func addressChanged() predicate.Predicate {
	return predicate.Funcs{UpdateFunc: func(e event.UpdateEvent) bool {
		before, okBefore := e.ObjectOld.(*corev1.Node)
		after, okAfter := e.ObjectNew.(*corev1.Node)
		return okBefore && okAfter && (internalIPv4(before) != internalIPv4(after) || podCIDRv4(before) != podCIDRv4(after))
	}}
}
