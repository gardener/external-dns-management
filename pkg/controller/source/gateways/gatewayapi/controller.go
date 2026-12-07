// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package gatewayapi

import (
	"strings"

	"github.com/gardener/controller-manager-library/pkg/controllermanager/cluster"
	"github.com/gardener/controller-manager-library/pkg/controllermanager/controller/watches"
	"github.com/gardener/controller-manager-library/pkg/resources"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/gardener/external-dns-management/pkg/dns/source"
)

const Group = "gateway.networking.k8s.io"

var (
	GroupKindGateway     = resources.NewGroupKind(Group, "Gateway")
	GroupKindHTTPRoute   = resources.NewGroupKind(Group, "HTTPRoute")
	GroupKindGRPCRoute   = resources.NewGroupKind(Group, "GRPCRoute")
	GroupKindTLSRoute    = resources.NewGroupKind(Group, "TLSRoute")
	GroupKindListenerSet = resources.NewGroupKind(Group, "ListenerSet")
	Deactivated          bool
)

func init() {
	source.DNSSourceController(source.NewDNSSouceTypeForCreator("k8s-gateways-dns", GroupKindGateway, NewGatewaySource), nil).
		FinalizerDomain("dns.gardener.cloud").
		DeactivateOnCreationErrorCheck(deactivateOnMissingMainResource).
		Reconciler(HTTPRoutesReconciler, "httproutes").
		Reconciler(GRPCRoutesReconciler, "grpcroutes").
		Reconciler(TLSRoutesReconciler, "tlsroutes").
		Reconciler(ListenerSetsReconciler, "listenersets").
		Cluster(cluster.DEFAULT).
		WorkerPool("httproutes", 2, 0).
		ReconcilerWatchesByGK("httproutes", GroupKindHTTPRoute).
		WorkerPool("grpcroutes", 2, 0).
		FlavoredReconcilerWatch("grpcroutes", watchIfAvailable(GroupKindGRPCRoute)).
		WorkerPool("tlsroutes", 2, 0).
		FlavoredReconcilerWatch("tlsroutes", watchIfAvailable(GroupKindTLSRoute)).
		WorkerPool("listenersets", 2, 0).
		FlavoredReconcilerWatch("listenersets", watchIfAvailable(GroupKindListenerSet)).
		MustRegister(source.CONTROLLER_GROUP_DNS_SOURCES)
}

// watchIfAvailable skips the watch if the resource is unknown to the cluster (CRD not deployed at startup).
func watchIfAvailable(gk schema.GroupKind) watches.ResourceFlavor {
	return watches.ResourceFlavorByGK(gk, watches.NewFunctionWatchConstraint(
		func(wctx watches.WatchContext) bool { return hasCRD(wctx.Cluster(), gk) },
		"available "+gk.String()))
}

func hasCRD(c cluster.Interface, gk schema.GroupKind) bool {
	_, err := c.Resources().GetByGK(gk)
	return err == nil
}

func deactivateOnMissingMainResource(err error) bool {
	Deactivated = isMissingResource(err, GroupKindGateway) || isMissingResource(err, GroupKindHTTPRoute)
	return Deactivated
}

func isMissingResource(err error, groupKind schema.GroupKind) bool {
	msg := err.Error()
	if !strings.Contains(msg, "gardener/cml/resources/UNKNOWN_RESOURCE") {
		return false
	}
	// either "<Kind>.<group>" or `"<group>/<version>, Kind=<Kind>"`
	return strings.Contains(msg, groupKind.String()) ||
		(strings.Contains(msg, groupKind.Group+"/") && strings.Contains(msg, "Kind="+groupKind.Kind+`"`))
}
