// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package crdwatch

import (
	"os"

	istiov1 "istio.io/client-go/pkg/apis/networking/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"k8s.io/client-go/discovery"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/manager"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	gatewayapisv1 "sigs.k8s.io/gateway-api/apis/v1"

	"github.com/gardener/external-dns-management/pkg/dnsman2/apis/config"
)

const (
	// ControllerName is the name of this controller.
	ControllerName = "crdwatch-source"

	gatewayAPIGatewaysName     = "gateways." + gatewayapisv1.GroupName
	gatewayAPIHTTPRoutesName   = "httproutes." + gatewayapisv1.GroupName
	gatewayAPIGRPCRoutesName   = "grpcroutes." + gatewayapisv1.GroupName
	gatewayAPITLSRoutesName    = "tlsroutes." + gatewayapisv1.GroupName
	gatewayAPIListenerSetsName = "listenersets." + gatewayapisv1.GroupName
	istioGatewaysName          = "gateways." + istiov1.GroupName
	istioVirtualServicesName   = "virtualservices." + istiov1.GroupName
)

// AddToManager adds Reconciler to the given manager.
func (r *Reconciler) AddToManager(mgr manager.Manager, cfg *config.DNSManagerConfiguration) error {
	r.Config = cfg.Controllers.Source
	dc, err := discovery.NewDiscoveryClientForConfig(mgr.GetConfig())
	if err != nil {
		return err
	}
	r.Discovery = dc
	r.Exit = os.Exit

	return builder.
		ControllerManagedBy(mgr).
		Named(ControllerName).
		For(&apiextensionsv1.CustomResourceDefinition{}, builder.WithPredicates(relevantCRDPredicate())).
		WithOptions(controller.Options{
			MaxConcurrentReconciles: 1,
			SkipNameValidation:      cfg.Controllers.SkipNameValidation,
		}).
		Complete(r)
}

func relevantCRDPredicate() predicate.Funcs {
	return predicate.Funcs{
		CreateFunc: func(e event.CreateEvent) bool {
			return isRelevantCRD(e.Object.GetName())
		},
		UpdateFunc: func(e event.UpdateEvent) bool {
			return isRelevantCRD(e.ObjectNew.GetName())
		},
		DeleteFunc: func(e event.DeleteEvent) bool {
			return isRelevantCRD(e.Object.GetName())
		},
		GenericFunc: func(_ event.GenericEvent) bool {
			return false
		},
	}
}

func isRelevantCRD(name string) bool {
	return name == gatewayAPIGatewaysName ||
		name == gatewayAPIHTTPRoutesName ||
		name == gatewayAPIGRPCRoutesName ||
		name == gatewayAPITLSRoutesName ||
		name == gatewayAPIListenerSetsName ||
		name == istioGatewaysName ||
		name == istioVirtualServicesName
}
