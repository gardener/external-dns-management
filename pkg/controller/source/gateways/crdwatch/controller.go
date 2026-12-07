// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package crdwatch

import (
	"bytes"
	"fmt"
	"os"
	"reflect"
	"time"

	"github.com/gardener/controller-manager-library/pkg/controllermanager/controller"
	"github.com/gardener/controller-manager-library/pkg/controllermanager/controller/reconcile"
	"github.com/gardener/controller-manager-library/pkg/logger"
	"github.com/gardener/controller-manager-library/pkg/resources"
	"github.com/gardener/external-dns-management/pkg/controller/source/gateways/gatewayapi"
	"github.com/gardener/external-dns-management/pkg/controller/source/gateways/istio"
	"github.com/gardener/external-dns-management/pkg/dns/source"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"k8s.io/apimachinery/pkg/labels"
)

const CONTROLLER = "watch-gateways-crds"

func init() {
	controller.Configure(CONTROLLER).
		Reconciler(Create).
		DefaultWorkerPool(1, 0*time.Second).
		MainResource(apiextensionsv1.GroupName, "CustomResourceDefinition").
		MustRegister(source.CONTROLLER_GROUP_DNS_SOURCES)
}

type reconciler struct {
	reconcile.DefaultReconciler
	controller controller.Interface

	currentActivated *activeCustomResourceDefinitions
}

type activeCustomResourceDefinitions struct {
	istioPresent        bool
	gatewayapiPresent   bool
	grcpRoutePresent    bool
	tlsRoutePresent     bool
	listenerSetsPresent bool
}

func (a activeCustomResourceDefinitions) String() string {
	buf := bytes.Buffer{}
	if a.istioPresent {
		buf.WriteString("istio ")
	}
	if a.gatewayapiPresent {
		buf.WriteString("gatewayAPI ")
		if a.grcpRoutePresent {
			buf.WriteString("w/GRPCRoute ")
		}
		if a.tlsRoutePresent {
			buf.WriteString("w/TLSRoute ")
		}
		if a.listenerSetsPresent {
			buf.WriteString("w/ListenerSets")
		}
	}
	return buf.String()
}

var _ reconcile.Interface = &reconciler{}

///////////////////////////////////////////////////////////////////////////////

func Create(controller controller.Interface) (reconcile.Interface, error) {
	return &reconciler{
		controller: controller,
	}, nil
}

func (r *reconciler) Setup() error {
	r.controller.Infof("### setup crds watch resources")
	toBeActivated, err := r.checkRelevantCRDs()
	if err != nil {
		return fmt.Errorf("could not check for relevant CRDs: %w", err)
	}

	if gatewayapi.Deactivated && toBeActivated.gatewayapiPresent {
		r.controller.Info("### k8s gateway relevant CRDs found but gatewayapi source controller deactivated: need to restart to initialise controller")
		os.Exit(3)
	}

	if istio.Deactivated && toBeActivated.istioPresent {
		r.controller.Info("### istio relevant CRDs found but istio source controller deactivated: need to restart to initialise controller")
		os.Exit(3)
	}

	r.currentActivated = toBeActivated

	return nil
}

///////////////////////////////////////////////////////////////////////////////

func (r *reconciler) Reconcile(logger logger.LogContext, obj resources.Object) reconcile.Status {
	return r.checkRelevantCRDChange(logger, obj)
}

func (r *reconciler) Delete(logger logger.LogContext, obj resources.Object) reconcile.Status {
	return r.checkRelevantCRDChange(logger, obj)
}

func (r *reconciler) checkRelevantCRDChange(logger logger.LogContext, obj resources.Object) reconcile.Status {
	crd := obj.Data().(*apiextensionsv1.CustomResourceDefinition)
	if crd.Spec.Group == "gateway.networking.k8s.io" || crd.Spec.Group == "networking.istio.io" {
		toBeActivated, err := r.checkRelevantCRDs()
		if err != nil {
			return reconcile.Failed(logger, fmt.Errorf("could not check for relevant CRDs: %w", err))
		}
		if !reflect.DeepEqual(toBeActivated, r.currentActivated) {
			from := "nil"
			to := "nil"
			if r.currentActivated != nil {
				from = fmt.Sprintf("%v", r.currentActivated)
			}
			if toBeActivated != nil {
				to = fmt.Sprintf("%v", toBeActivated)
			}
			logger.Infof("activated groups changed from %s to %s: need to restart to update controllers", from, to)
			os.Exit(3)
		}
	}
	return reconcile.Succeeded(logger)
}

func (r *reconciler) Deleted(logger logger.LogContext, _ resources.ClusterObjectKey) reconcile.Status {
	return reconcile.Succeeded(logger)
}

func (r *reconciler) checkRelevantCRDs() (*activeCustomResourceDefinitions, error) {
	res, err := r.controller.GetMainCluster().Resources().GetByExample(&apiextensionsv1.CustomResourceDefinition{})
	if err != nil {
		return nil, err
	}
	list, err := res.ListCached(labels.Everything())
	if err != nil {
		return nil, err
	}
	countGatewayapiCRDs := 0
	countIstioCRDs := 0
	var result activeCustomResourceDefinitions
	for _, item := range list {
		crd := item.Data().(*apiextensionsv1.CustomResourceDefinition)
		switch crdName(crd) {
		case "gateways.networking.istio.io", "virtualservices.networking.istio.io":
			countIstioCRDs++
		case "gateways.gateway.networking.k8s.io", "httproutes.gateway.networking.k8s.io":
			countGatewayapiCRDs++
		case "grpcroutes.gateway.networking.k8s.io":
			result.grcpRoutePresent = true
		case "tlsroutes.gateway.networking.k8s.io":
			result.tlsRoutePresent = true
		case "listenersets.gateway.networking.k8s.io":
			result.listenerSetsPresent = true
		}
	}

	result.gatewayapiPresent = countGatewayapiCRDs == 2
	result.istioPresent = countIstioCRDs == 2
	return &result, nil
}

func crdName(crd *apiextensionsv1.CustomResourceDefinition) string {
	return crd.Spec.Names.Plural + "." + crd.Spec.Group
}
