// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package gatewayapi

import (
	"strings"

	"github.com/gardener/controller-manager-library/pkg/controllermanager/cluster"
	"github.com/gardener/controller-manager-library/pkg/controllermanager/controller"
	"github.com/gardener/controller-manager-library/pkg/resources"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/gardener/external-dns-management/pkg/dns/source"
)

const Group = "gateway.networking.k8s.io"

var (
	GroupKindGateway   = resources.NewGroupKind(Group, "Gateway")
	GroupKindHTTPRoute = resources.NewGroupKind(Group, "HTTPRoute")
	GroupKindGRPCRoute = resources.NewGroupKind(Group, "GRPCRoute")
	Deactivated        bool
)

func init() {
	source.DNSSourceController(source.NewDNSSouceTypeForCreator("k8s-gateways-dns", GroupKindGateway, NewGatewaySource), nil).
		FinalizerDomain("dns.gardener.cloud").
		DeactivateOnCreationErrorCheck(deactivateOnMissingMainResource).
		Reconciler(HTTPRoutesReconciler, "httproutes").
		Cluster(cluster.DEFAULT).
		WorkerPool("httproutes", 2, 0).
		ReconcilerWatchesByGK("httproutes", GroupKindHTTPRoute).
		MustRegister(source.CONTROLLER_GROUP_DNS_SOURCES)
}

func deactivateOnMissingMainResource(err error) bool {
	Deactivated = isMissingResource(err, GroupKindGateway) || isMissingResource(err, GroupKindHTTPRoute)
	return Deactivated
}

func deactivateOnMissingGRPCRoute(err error) bool {
	return isMissingResource(err, GroupKindGRPCRoute)
}

func isMissingResource(err error, groupKind schema.GroupKind) bool {
	return strings.Contains(err.Error(), "gardener/cml/resources/UNKNOWN_RESOURCE") &&
		strings.Contains(err.Error(), groupKind.String())
}

func init() {
	controller.Configure("k8s-gateways-dns-grpc").
		Reconciler(GRPCRoutesReconciler).
		DeactivateOnCreationErrorCheck(deactivateOnMissingGRPCRoute).
		Cluster(cluster.DEFAULT).
		WorkerPool("grpcroutes", 2, 0).
		ReconcilerWatchesByGK("grpcroutes", GroupKindGRPCRoute).
		MustRegister(source.CONTROLLER_GROUP_DNS_SOURCES)
}
