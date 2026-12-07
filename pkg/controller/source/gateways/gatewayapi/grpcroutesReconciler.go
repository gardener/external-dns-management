// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package gatewayapi

import (
	"github.com/gardener/controller-manager-library/pkg/controllermanager/controller"
	"github.com/gardener/controller-manager-library/pkg/controllermanager/controller/reconcile"
	"github.com/gardener/controller-manager-library/pkg/logger"
	"github.com/gardener/controller-manager-library/pkg/resources"
)

func GRPCRoutesReconciler(c controller.Interface) (reconcile.Interface, error) {
	state, err := getOrCreateSharedState(c)
	if err != nil {
		return nil, err
	}
	return &grpcRoutesReconciler{controller: c, state: state}, nil
}

var _ reconcile.Interface = &grpcRoutesReconciler{}

type grpcRoutesReconciler struct {
	reconcile.DefaultReconciler
	controller controller.Interface
	state      *routesState
}

func (r *grpcRoutesReconciler) Reconcile(log logger.LogContext, obj resources.Object) reconcile.Status {
	gateways := extractGatewayNames(obj.Data())
	oldGateways := r.state.AddRoute(routeStateName(obj.Data()), gateways)
	gateways.Add(oldGateways...)
	r.triggerGateways(obj.ClusterKey().Cluster(), gateways)
	return reconcile.Succeeded(log)
}

func (r *grpcRoutesReconciler) Delete(log logger.LogContext, obj resources.Object) reconcile.Status {
	r.state.RemoveRoute(routeStateName(obj.Data()))
	r.triggerGateways(obj.ClusterKey().Cluster(), extractGatewayNames(obj.Data()))
	return reconcile.Succeeded(log)
}

func (r *grpcRoutesReconciler) Deleted(log logger.LogContext, key resources.ClusterObjectKey) reconcile.Status {
	routeName := key.ObjectName()
	gateways := r.state.MatchingGatewaysByRoute(resources.NewObjectName(routeName.Namespace(), "GRPCRoute/"+routeName.Name()))
	r.state.RemoveRoute(resources.NewObjectName(routeName.Namespace(), "GRPCRoute/"+routeName.Name()))
	r.triggerGateways(key.Cluster(), resources.NewObjectNameSetByArray(gateways))
	return reconcile.Succeeded(log)
}

func (r *grpcRoutesReconciler) triggerGateways(cluster string, gateways resources.ObjectNameSet) {
	for gateway := range gateways {
		_ = r.controller.EnqueueKey(resources.NewClusterKeyForObject(cluster, gateway.ForGroupKind(GroupKindGateway)))
	}
}
