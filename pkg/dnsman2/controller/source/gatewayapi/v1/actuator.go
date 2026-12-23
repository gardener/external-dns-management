// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package v1

import (
	"context"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/discovery"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
	gatewayapisv1 "sigs.k8s.io/gateway-api/apis/v1"
	gatewayapisv1alpha2 "sigs.k8s.io/gateway-api/apis/v1alpha2"

	"github.com/gardener/external-dns-management/pkg/dnsman2/controller/source/common"
	"github.com/gardener/external-dns-management/pkg/dnsman2/controller/source/gatewayapi"
	"github.com/gardener/external-dns-management/pkg/dnsman2/dns"
)

// ControllerName is the name of this controller.
const ControllerName = "gatewayapiv1-source"

// Actuator is an actuator for provided Gateway resources.
type Actuator struct {
	Discovery discovery.DiscoveryInterface
	// Optional are the optional Gateway API resources (GRPCRoute, TLSRoute, ListenerSet) to consider.
	Optional gatewayapi.OptionalResources
}

var (
	// Activated indicates whether this source controller is activated.
	Activated bool
	// ActivatedOptionalResources are the optional Gateway API resources the activated source controller considers.
	ActivatedOptionalResources gatewayapi.OptionalResources
	_                          common.SourceActuator[*gatewayapisv1.Gateway] = &Actuator{}
)

// ReconcileSourceObject reconciles the given Gateway resource.
func (a *Actuator) ReconcileSourceObject(
	ctx context.Context,
	r *common.SourceReconciler[*gatewayapisv1.Gateway],
	gateway *gatewayapisv1.Gateway,
) (
	reconcile.Result,
	error,
) {
	logf.FromContext(ctx).Info("reconcile")

	var input *common.DNSSpecInput
	if a.IsRelevantSourceObject(r, gateway) {
		var err error
		input, err = gatewayapi.GetDNSSpecInput(ctx, r, gateway, a.Optional)
		if err != nil {
			r.Recorder.DedupEventf(gateway, corev1.EventTypeWarning, "Invalid", "Reconcile", "%s", err)
			return reconcile.Result{}, err
		}
	}

	res, err := r.DoReconcile(ctx, gateway, input)
	if err != nil {
		r.Recorder.DedupEventf(gateway, corev1.EventTypeWarning, "ReconcileError", "Reconcile", "%s", err)
	}
	return res, err
}

// ControllerName returns the name of this controller.
func (a *Actuator) ControllerName() string {
	return ControllerName
}

// FinalizerLocalName returns the local name of the finalizer for Gateway resources.
func (a *Actuator) FinalizerLocalName() string {
	return "gatewayapi-dns"
}

// GetGVK returns the GVK of Gateway resources.
func (a *Actuator) GetGVK() schema.GroupVersionKind {
	return gatewayapi.GetGVKV1()
}

// IsRelevantSourceObject checks whether the given Gateway resource is relevant for processing.
func (a *Actuator) IsRelevantSourceObject(r *common.SourceReconciler[*gatewayapisv1.Gateway], gateway *gatewayapisv1.Gateway) bool {
	if gateway == nil {
		return false
	}
	annotations := common.GetMergedAnnotation(r.GVK, r.State, gateway)
	if !dns.EquivalentClass(annotations[dns.AnnotationClass], r.SourceClass) {
		return false
	}
	_, ok := annotations[dns.AnnotationDNSNames]
	return ok
}

// NewSourceObject creates a new Gateway resource.
func (a *Actuator) NewSourceObject() *gatewayapisv1.Gateway {
	return &gatewayapisv1.Gateway{}
}

// ShouldSetTargetEntryAnnotation indicates whether the target DNSEntry annotation should be set on the source object.
func (a *Actuator) ShouldSetTargetEntryAnnotation() bool {
	return false
}

// OnDelete is called when a Gateway is deleted. No action is needed in this case.
func (a *Actuator) OnDelete(_ client.ObjectKey) {}

// ShouldActivate checks whether the required Gateway API v1 CRDs are present in the cluster.
func (a *Actuator) ShouldActivate() (bool, error) {
	apiVersion, err := gatewayapi.DetermineAPIVersion(a.Discovery)
	if err != nil {
		return false, err
	}
	return apiVersion != nil && *apiVersion == gatewayapi.V1, nil
}

// WatchRoutes adds watches for HTTPRoute and the optional GRPCRoute, TLSRoute and ListenerSet resources
// to the given builder that map them to Gateway reconciliation requests.
func (a *Actuator) WatchRoutes(b *builder.Builder) *builder.Builder {
	h := handler.EnqueueRequestsFromMapFunc(a.mapToGatewayRequests)
	b = b.Watches(&gatewayapisv1.HTTPRoute{}, h)
	if a.Optional.GRPCRoute {
		b = b.Watches(&gatewayapisv1.GRPCRoute{}, h)
	}
	switch a.Optional.TLSRoute {
	case gatewayapi.V1:
		b = b.Watches(&gatewayapisv1.TLSRoute{}, h)
	case gatewayapi.V1Alpha2:
		b = b.Watches(&gatewayapisv1alpha2.TLSRoute{}, h)
	}
	if a.Optional.ListenerSet {
		b = b.Watches(&gatewayapisv1.ListenerSet{}, h)
	}
	return b
}

func (a *Actuator) mapToGatewayRequests(_ context.Context, obj client.Object) []reconcile.Request {
	gatewayKeys := gatewayapi.ExtractGatewayKeysFromObject(a.GetGVK(), obj)
	requests := make([]reconcile.Request, len(gatewayKeys))
	for i, gatewayKey := range gatewayKeys {
		requests[i] = reconcile.Request{NamespacedName: gatewayKey}
	}
	return requests
}
