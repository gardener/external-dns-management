// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package gatewayapi

import (
	"github.com/gardener/controller-manager-library/pkg/controllermanager/controller"
	"github.com/gardener/controller-manager-library/pkg/controllermanager/controller/reconcile"
	"github.com/gardener/controller-manager-library/pkg/logger"
	"github.com/gardener/controller-manager-library/pkg/resources"
	gatewayapisv1 "sigs.k8s.io/gateway-api/apis/v1"
	gatewayapisv1alpha2 "sigs.k8s.io/gateway-api/apis/v1alpha2"
	gatewayapisv1beta1 "sigs.k8s.io/gateway-api/apis/v1beta1"
)

// HTTPRoutesReconciler triggers the gateways referenced by HTTPRoutes.
func HTTPRoutesReconciler(c controller.Interface) (reconcile.Interface, error) {
	return newRoutesReconciler(c, GroupKindHTTPRoute.Kind)
}

// GRPCRoutesReconciler triggers the gateways referenced by GRPCRoutes.
func GRPCRoutesReconciler(c controller.Interface) (reconcile.Interface, error) {
	return newRoutesReconciler(c, GroupKindGRPCRoute.Kind)
}

// TLSRoutesReconciler triggers the gateways referenced by TLSRoutes.
func TLSRoutesReconciler(c controller.Interface) (reconcile.Interface, error) {
	return newRoutesReconciler(c, GroupKindTLSRoute.Kind)
}

// ListenerSetsReconciler triggers the gateways referenced by ListenerSets.
func ListenerSetsReconciler(c controller.Interface) (reconcile.Interface, error) {
	return newRoutesReconciler(c, GroupKindListenerSet.Kind)
}

func newRoutesReconciler(c controller.Interface, kind string) (reconcile.Interface, error) {
	state, err := getOrCreateSharedState(c)
	if err != nil {
		return nil, err
	}
	return &routesReconciler{controller: c, state: state, kind: kind}, nil
}

var _ reconcile.Interface = &routesReconciler{}

// routesReconciler tracks the gateway parents of routes and listener sets of one kind.
// State names are prefixed with the kind to avoid clashes between kinds (see routeStateName).
type routesReconciler struct {
	reconcile.DefaultReconciler
	controller controller.Interface
	state      *routesState
	kind       string
}

func (r *routesReconciler) Reconcile(log logger.LogContext, obj resources.Object) reconcile.Status {
	gateways := extractGatewayNames(obj.Data())
	oldGateways := r.state.AddRoute(routeStateName(obj.Data()), gateways)
	gateways.Add(oldGateways...)
	r.triggerGateways(obj.ClusterKey().Cluster(), gateways)
	return reconcile.Succeeded(log)
}

func (r *routesReconciler) Delete(log logger.LogContext, obj resources.Object) reconcile.Status {
	r.state.RemoveRoute(routeStateName(obj.Data()))
	r.triggerGateways(obj.ClusterKey().Cluster(), extractGatewayNames(obj.Data()))
	return reconcile.Succeeded(log)
}

func (r *routesReconciler) Deleted(log logger.LogContext, key resources.ClusterObjectKey) reconcile.Status {
	name := kindedStateName(r.kind, key.ObjectName())
	gateways := r.state.MatchingGatewaysByRoute(name)
	r.state.RemoveRoute(name)
	r.triggerGateways(key.Cluster(), resources.NewObjectNameSetByArray(gateways))
	return reconcile.Succeeded(log)
}

func (r *routesReconciler) triggerGateways(cluster string, gateways resources.ObjectNameSet) {
	for gateway := range gateways {
		_ = r.controller.EnqueueKey(resources.NewClusterKeyForObject(cluster, gateway.ForGroupKind(GroupKindGateway)))
	}
}

func routeStateName(route resources.ObjectData) resources.ObjectName {
	name := resources.NewObjectNameForData(route)
	switch route.(type) {
	case *gatewayapisv1.HTTPRoute, *gatewayapisv1beta1.HTTPRoute:
		return kindedStateName(GroupKindHTTPRoute.Kind, name)
	case *gatewayapisv1.GRPCRoute:
		return kindedStateName(GroupKindGRPCRoute.Kind, name)
	case *gatewayapisv1.TLSRoute, *gatewayapisv1alpha2.TLSRoute:
		return kindedStateName(GroupKindTLSRoute.Kind, name)
	case *gatewayapisv1.ListenerSet:
		return kindedStateName(GroupKindListenerSet.Kind, name)
	}
	return name
}

func kindedStateName(kind string, name resources.ObjectName) resources.ObjectName {
	return resources.NewObjectName(name.Namespace(), kind+"/"+name.Name())
}

func extractGatewayNames(route resources.ObjectData) resources.ObjectNameSet {
	gatewayNames := resources.NewObjectNameSet()
	add := func(namespace *gatewayapisv1.Namespace, name gatewayapisv1.ObjectName) {
		ns := route.GetNamespace()
		if namespace != nil {
			ns = string(*namespace)
		}
		gatewayNames.Add(resources.NewObjectName(ns, string(name)))
	}
	if ls, ok := route.(*gatewayapisv1.ListenerSet); ok {
		ref := ls.Spec.ParentRef
		if isGatewayRef(ref.Group, ref.Kind) {
			add(ref.Namespace, ref.Name)
		}
		return gatewayNames
	}
	for _, ref := range routeParentRefs(route) {
		if isGatewayParentRef(ref) {
			add(ref.Namespace, ref.Name)
		}
	}
	return gatewayNames
}

func isGatewayParentRef(ref gatewayapisv1.ParentReference) bool {
	return isGatewayRef(ref.Group, ref.Kind)
}

func isGatewayRef(group *gatewayapisv1.Group, kind *gatewayapisv1.Kind) bool {
	return (group == nil || string(*group) == GroupKindGateway.Group) &&
		(kind == nil || string(*kind) == GroupKindGateway.Kind)
}
