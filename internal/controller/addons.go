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
	"fmt"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/util/workqueue"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
	"sigs.k8s.io/controller-runtime/pkg/source"

	"github.com/patrostkowski/ovs-operator/internal/addons"
	"github.com/patrostkowski/ovs-operator/internal/meta"
)

const (
	addonsControllerName = "addons"

	// addonResyncInterval repairs the objects that are not watched.
	addonResyncInterval = 10 * time.Minute
)

// AddonReconciler keeps the enabled add-ons applied.
type AddonReconciler struct {
	Client client.Client
	// APIReader reads add-on objects, because their types are not watched.
	APIReader client.Reader
	Namespace string
	Enabled   []addons.Addon
}

// Reconcile applies the add-on named by the request.
func (r *AddonReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	objects, err := addons.Render(addons.Addon(req.Name), r.Namespace)
	if err != nil {
		return ctrl.Result{}, reconcile.TerminalError(err)
	}

	// Check everything first, so a conflict leaves the existing installation untouched.
	for _, obj := range objects {
		if err := r.checkOwned(ctx, obj); err != nil {
			return ctrl.Result{}, err
		}
	}
	for _, obj := range objects {
		err := r.Client.Apply(ctx, client.ApplyConfigurationFromUnstructured(obj),
			client.FieldOwner(meta.OperatorName), client.ForceOwnership)
		if err != nil {
			return ctrl.Result{}, fmt.Errorf("apply %s %s: %w", obj.GetKind(), obj.GetName(), err)
		}
	}

	ctrl.LoggerFrom(ctx).Info("applied addon")
	return ctrl.Result{RequeueAfter: addonResyncInterval}, nil
}

// checkOwned refuses to take over an object that someone else installed.
func (r *AddonReconciler) checkOwned(ctx context.Context, desired *unstructured.Unstructured) error {
	current := &unstructured.Unstructured{}
	current.SetGroupVersionKind(desired.GroupVersionKind())

	// APIReader: these types are not in the cache.
	err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(desired), current)
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get %s %s: %w", desired.GetKind(), desired.GetName(), err)
	}
	if current.GetLabels()[meta.LabelManagedBy] != meta.OperatorName {
		return fmt.Errorf("%s %s already exists and is not managed by %s, disable this add-on to use the existing one",
			desired.GetKind(), desired.GetName(), meta.OperatorName)
	}
	return nil
}

// SetupWithManager registers the reconciler.
func (r *AddonReconciler) SetupWithManager(mgr ctrl.Manager) error {
	toAddon := func(_ context.Context, obj client.Object) []reconcile.Request {
		return []reconcile.Request{addonRequest(addons.Addon(obj.GetLabels()[addons.LabelAddon]))}
	}
	isAddon := predicate.NewPredicateFuncs(func(obj client.Object) bool {
		for _, addon := range r.Enabled {
			if obj.GetLabels()[addons.LabelAddon] == string(addon) {
				return true
			}
		}
		return false
	})

	return ctrl.NewControllerManagedBy(mgr).
		Named(addonsControllerName).
		Watches(&appsv1.DaemonSet{}, handler.EnqueueRequestsFromMapFunc(toAddon),
			builder.WithPredicates(isAddon, predicate.GenerationChangedPredicate{})).
		WatchesRawSource(source.Func(func(_ context.Context, queue workqueue.TypedRateLimitingInterface[reconcile.Request]) error {
			for _, addon := range r.Enabled {
				queue.Add(addonRequest(addon))
			}
			return nil
		})).
		Complete(r)
}

func addonRequest(addon addons.Addon) reconcile.Request {
	return reconcile.Request{NamespacedName: client.ObjectKey{Name: string(addon)}}
}
