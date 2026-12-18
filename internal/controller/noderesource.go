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
	"context"
	"encoding/json"
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	"github.com/patrostkowski/ovs-operator/internal/meta"
)

const (
	nodeResourceControllerName = "node-resource"
	subresourceStatus          = "status"
)

// NodeResourceReconciler removes the bridge resource that ovs-cni leaves on unlabeled nodes.
type NodeResourceReconciler struct {
	Client client.Client
}

type nodeStatusPatch struct {
	Status nodeResources `json:"status"`
}

// nodeResources uses null values, which a merge patch treats as removal.
type nodeResources struct {
	Capacity    map[corev1.ResourceName]*string `json:"capacity"`
	Allocatable map[corev1.ResourceName]*string `json:"allocatable"`
}

// Reconcile handles the node named by the request.
func (r *NodeResourceReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var node corev1.Node
	if err := r.Client.Get(ctx, req.NamespacedName, &node); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	stale := staleResources(&node)
	if len(stale) == 0 {
		return ctrl.Result{}, nil
	}

	patch, err := json.Marshal(nodeStatusPatch{Status: nodeResources{Capacity: stale, Allocatable: stale}})
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("marshal node patch: %w", err)
	}
	err = r.Client.SubResource(subresourceStatus).Patch(ctx, &node, client.RawPatch(types.MergePatchType, patch))
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("remove stale resources: %w", err)
	}
	ctrl.LoggerFrom(ctx).Info("removed bridge resource from unlabeled node")
	return ctrl.Result{}, nil
}

func staleResources(node *corev1.Node) map[corev1.ResourceName]*string {
	if node.Labels[meta.LabelEnabled] == meta.LabelEnabledValue {
		return nil
	}
	stale := map[corev1.ResourceName]*string{}
	for name := range node.Status.Capacity {
		if strings.HasPrefix(string(name), ovsCNIResourcePrefix) {
			stale[name] = nil
		}
	}
	return stale
}

// SetupWithManager registers the reconciler.
func (r *NodeResourceReconciler) SetupWithManager(mgr ctrl.Manager) error {
	isStale := predicate.NewPredicateFuncs(func(obj client.Object) bool {
		node, ok := obj.(*corev1.Node)
		return ok && len(staleResources(node)) > 0
	})
	return ctrl.NewControllerManagedBy(mgr).
		Named(nodeResourceControllerName).
		For(&corev1.Node{}, builder.WithPredicates(isStale)).
		Complete(r)
}
