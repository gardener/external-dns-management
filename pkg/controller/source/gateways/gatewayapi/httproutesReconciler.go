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
	gatewayapisv1beta1 "sigs.k8s.io/gateway-api/apis/v1beta1"
)

func HTTPRoutesReconciler(c controller.Interface) (reconcile.Interface, error) {
	state, err := getOrCreateSharedState(c)
	if err != nil {
		return nil, err
	}
	return &httproutesReconciler{controller: c, state: state}, nil
}

var _ reconcile.Interface = &httproutesReconciler{}

type httproutesReconciler struct {
	reconcile.DefaultReconciler
	controller controller.Interface
	state      *routesState
}

func (r *httproutesReconciler) Reconcile(logger logger.LogContext, obj resources.Object) reconcile.Status {
	gateways := extractGatewayNames(obj.Data())
	oldGateways := r.state.AddRoute(routeStateName(obj.Data()), gateways)
	gateways.Add(oldGateways...)
	r.triggerGateways(obj.ClusterKey().Cluster(), gateways)
	return reconcile.Succeeded(logger)
}

func (r *httproutesReconciler) Delete(logger logger.LogContext, obj resources.Object) reconcile.Status {
	r.state.RemoveRoute(routeStateName(obj.Data()))
	r.triggerGateways(obj.ClusterKey().Cluster(), extractGatewayNames(obj.Data()))
	return reconcile.Succeeded(logger)
}

func (r *httproutesReconciler) Deleted(logger logger.LogContext, key resources.ClusterObjectKey) reconcile.Status {
	routeName := key.ObjectName()
	gateways := r.state.MatchingGatewaysByRoute(routeName)
	r.state.RemoveRoute(routeName)
	r.triggerGateways(key.Cluster(), resources.NewObjectNameSetByArray(gateways))
	return reconcile.Succeeded(logger)
}

func (r *httproutesReconciler) triggerGateways(cluster string, gateways resources.ObjectNameSet) {
	for g := range gateways {
		_ = r.controller.EnqueueKey(resources.NewClusterKeyForObject(cluster, g.ForGroupKind(GroupKindGateway)))
	}
}

func routeStateName(route resources.ObjectData) resources.ObjectName {
	name := resources.NewObjectNameForData(route)
	if _, ok := route.(*gatewayapisv1.GRPCRoute); ok {
		return resources.NewObjectName(name.Namespace(), "GRPCRoute/"+name.Name())
	}
	return name
}

func extractGatewayNames(route resources.ObjectData) resources.ObjectNameSet {
	gatewayNames := resources.NewObjectNameSet()
	switch data := route.(type) {
	case *gatewayapisv1.HTTPRoute:
		for _, ref := range data.Spec.ParentRefs {
			if (ref.Group == nil || string(*ref.Group) == GroupKindGateway.Group) &&
				(ref.Kind == nil || string(*ref.Kind) == GroupKindGateway.Kind) {
				namespace := data.Namespace
				if ref.Namespace != nil {
					namespace = string(*ref.Namespace)
				}
				gatewayNames.Add(resources.NewObjectName(namespace, string(ref.Name)))
			}
		}
	case *gatewayapisv1beta1.HTTPRoute:
		for _, ref := range data.Spec.ParentRefs {
			if (ref.Group == nil || string(*ref.Group) == GroupKindGateway.Group) &&
				(ref.Kind == nil || string(*ref.Kind) == GroupKindGateway.Kind) {
				namespace := data.Namespace
				if ref.Namespace != nil {
					namespace = string(*ref.Namespace)
				}
				gatewayNames.Add(resources.NewObjectName(namespace, string(ref.Name)))
			}
		}
	case *gatewayapisv1.GRPCRoute:
		for _, ref := range data.Spec.ParentRefs {
			if (ref.Group == nil || string(*ref.Group) == GroupKindGateway.Group) &&
				(ref.Kind == nil || string(*ref.Kind) == GroupKindGateway.Kind) {
				namespace := data.Namespace
				if ref.Namespace != nil {
					namespace = string(*ref.Namespace)
				}
				gatewayNames.Add(resources.NewObjectName(namespace, string(ref.Name)))
			}
		}
	}
	return gatewayNames
}
