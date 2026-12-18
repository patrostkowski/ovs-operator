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

// Package controller reconciles the cluster side of ovs-operator.
package controller

import (
	"context"
	"fmt"

	appsv1 "k8s.io/api/apps/v1"
	"k8s.io/client-go/util/workqueue"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
	"sigs.k8s.io/controller-runtime/pkg/source"

	"github.com/patrostkowski/ovs-operator/internal/meta"
)

// OVSReconciler keeps the ovs DaemonSet applied.
type OVSReconciler struct {
	Client client.Client
	Params DaemonSetParams
}

// Reconcile applies the ovs DaemonSet.
func (r *OVSReconciler) Reconcile(ctx context.Context, _ ctrl.Request) (ctrl.Result, error) {
	err := r.Client.Apply(ctx, ovsDaemonSet(r.Params), client.FieldOwner(meta.OperatorName), client.ForceOwnership)
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("apply ovs daemonset: %w", err)
	}

	ctrl.LoggerFrom(ctx).Info("applied ovs daemonset")
	return ctrl.Result{}, nil
}

// SetupWithManager registers the reconciler.
func (r *OVSReconciler) SetupWithManager(mgr ctrl.Manager) error {
	key := client.ObjectKey{Namespace: r.Params.Namespace, Name: ovsName}
	isOVS := predicate.NewPredicateFuncs(func(obj client.Object) bool {
		return client.ObjectKeyFromObject(obj) == key
	})

	return ctrl.NewControllerManagedBy(mgr).
		Named(ovsName).
		For(&appsv1.DaemonSet{}, builder.WithPredicates(isOVS, predicate.GenerationChangedPredicate{})).
		WatchesRawSource(enqueueOnStart(reconcile.Request{NamespacedName: key})).
		Complete(r)
}

// enqueueOnStart triggers the first reconcile, before the DaemonSet exists.
func enqueueOnStart(req reconcile.Request) source.Source {
	return source.Func(func(_ context.Context, queue workqueue.TypedRateLimitingInterface[reconcile.Request]) error {
		queue.Add(req)
		return nil
	})
}
