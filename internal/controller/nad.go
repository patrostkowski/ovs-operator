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

	nadv1 "github.com/k8snetworkplumbingwg/network-attachment-definition-client/pkg/apis/k8s.cni.cncf.io/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/events"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/patrostkowski/ovs-operator/internal/cni"
	"github.com/patrostkowski/ovs-operator/internal/meta"
)

const (
	nadControllerName = "nad"
	nadName           = "ovs-net"

	// annotationResourceName makes Multus request the bridge resource advertised by the ovs-cni marker.
	annotationResourceName = "k8s.v1.cni.cncf.io/resourceName"
	ovsCNIResourcePrefix   = "ovs-cni.network.kubevirt.io/"

	reasonNADConflict = "NetworkAttachmentDefinitionConflict"
	actionCreateNAD   = "CreateNetworkAttachmentDefinition"
)

// NADParams are the inputs for the NetworkAttachmentDefinition.
type NADParams struct {
	Bridge string
	MTU    int
	Range  string
}

func networkAttachmentDefinition(namespace string, p NADParams) (*nadv1.NetworkAttachmentDefinition, error) {
	cniConfig, err := json.Marshal(cni.OVS[cni.Whereabouts]{
		CNIVersion: cni.Version,
		Type:       cni.TypeOVS,
		Bridge:     p.Bridge,
		MTU:        p.MTU,
		IPAM:       cni.Whereabouts{Type: cni.TypeWhereabouts, Range: p.Range},
	})
	if err != nil {
		return nil, fmt.Errorf("marshal cni config: %w", err)
	}

	return &nadv1.NetworkAttachmentDefinition{
		ObjectMeta: metav1.ObjectMeta{
			Name:        nadName,
			Namespace:   namespace,
			Labels:      map[string]string{meta.LabelManagedBy: meta.OperatorName},
			Annotations: map[string]string{annotationResourceName: ovsCNIResourcePrefix + p.Bridge},
		},
		Spec: nadv1.NetworkAttachmentDefinitionSpec{Config: string(cniConfig)},
	}, nil
}

// NADReconciler keeps a NetworkAttachmentDefinition in every enabled namespace.
type NADReconciler struct {
	// Client must only see enabled namespaces.
	Client   client.Client
	Recorder events.EventRecorder
	Params   NADParams
}

// Reconcile handles the namespace named by the request.
func (r *NADReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var namespace corev1.Namespace
	err := r.Client.Get(ctx, req.NamespacedName, &namespace)
	if client.IgnoreNotFound(err) != nil {
		return ctrl.Result{}, fmt.Errorf("get namespace: %w", err)
	}
	enabled := err == nil && namespace.DeletionTimestamp.IsZero()

	var current nadv1.NetworkAttachmentDefinition
	err = r.Client.Get(ctx, client.ObjectKey{Namespace: req.Name, Name: nadName}, &current)
	if client.IgnoreNotFound(err) != nil {
		return ctrl.Result{}, fmt.Errorf("get nad: %w", err)
	}
	exists := err == nil
	owned := exists && current.Labels[meta.LabelManagedBy] == meta.OperatorName

	if !enabled {
		return ctrl.Result{}, r.remove(ctx, &current, owned)
	}
	if exists && !owned {
		r.Recorder.Eventf(&namespace, &current, corev1.EventTypeWarning, reasonNADConflict, actionCreateNAD,
			"NetworkAttachmentDefinition %s already exists and is not managed by %s", nadName, meta.OperatorName)
		return ctrl.Result{}, nil
	}
	return ctrl.Result{}, r.ensure(ctx, &current, exists, req.Name)
}

func (r *NADReconciler) remove(ctx context.Context, nad *nadv1.NetworkAttachmentDefinition, owned bool) error {
	if !owned {
		return nil
	}
	if err := r.Client.Delete(ctx, nad, client.Preconditions{UID: &nad.UID}); client.IgnoreNotFound(err) != nil {
		return fmt.Errorf("delete nad: %w", err)
	}
	ctrl.LoggerFrom(ctx).Info("deleted nad")
	return nil
}

func (r *NADReconciler) ensure(ctx context.Context, current *nadv1.NetworkAttachmentDefinition, exists bool, namespace string) error {
	desired, err := networkAttachmentDefinition(namespace, r.Params)
	if err != nil {
		return err
	}

	if !exists {
		// Create, unlike apply, never takes over an object missing from a stale cache.
		err := r.Client.Create(ctx, desired)
		if apierrors.IsAlreadyExists(err) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("create nad: %w", err)
		}
		ctrl.LoggerFrom(ctx).Info("created nad")
		return nil
	}

	if current.Spec == desired.Spec && current.Annotations[annotationResourceName] == desired.Annotations[annotationResourceName] {
		return nil
	}
	updated := current.DeepCopy()
	updated.Spec = desired.Spec
	if updated.Annotations == nil {
		updated.Annotations = map[string]string{}
	}
	updated.Annotations[annotationResourceName] = desired.Annotations[annotationResourceName]
	if err := r.Client.Update(ctx, updated); err != nil {
		return fmt.Errorf("update nad: %w", err)
	}
	ctrl.LoggerFrom(ctx).Info("updated nad")
	return nil
}

// SetupWithManager registers the reconciler.
func (r *NADReconciler) SetupWithManager(mgr ctrl.Manager) error {
	toNamespace := func(_ context.Context, obj client.Object) []reconcile.Request {
		return []reconcile.Request{{NamespacedName: client.ObjectKey{Name: obj.GetNamespace()}}}
	}
	isOurs := predicate.NewPredicateFuncs(func(obj client.Object) bool { return obj.GetName() == nadName })

	return ctrl.NewControllerManagedBy(mgr).
		Named(nadControllerName).
		For(&corev1.Namespace{}).
		Watches(&nadv1.NetworkAttachmentDefinition{}, handler.EnqueueRequestsFromMapFunc(toNamespace), builder.WithPredicates(isOurs)).
		Complete(r)
}
