// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package gatewayapi

import (
	"fmt"
	"strings"

	"github.com/gardener/controller-manager-library/pkg/controllermanager/controller"
	"github.com/gardener/controller-manager-library/pkg/logger"
	"github.com/gardener/controller-manager-library/pkg/resources"
	"github.com/gardener/controller-manager-library/pkg/utils"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	gatewayapisv1 "sigs.k8s.io/gateway-api/apis/v1"
	gatewayapisv1beta1 "sigs.k8s.io/gateway-api/apis/v1beta1"

	"github.com/gardener/external-dns-management/pkg/dns"
	"github.com/gardener/external-dns-management/pkg/dns/source"
)

type routeLister interface {
	// ListAttached lists routes and listener sets attached to the gateway (all if gateway is nil).
	ListAttached(gateway *resources.ObjectName) ([]resources.ObjectData, error)
}

type gatewaySource struct {
	source.DefaultDNSSource
	lister   routeLister
	nsLister namespaceLister
	state    *routesState
}

// NewGatewaySource is the DNSSource for gateways.gateway.networking.k8s.io resources.
func NewGatewaySource(c controller.Interface) (source.DNSSource, error) {
	lister, err := newServiceLister(c)
	if err != nil {
		return nil, err
	}
	nsLister, err := newNamespaceLister(c)
	if err != nil {
		return nil, err
	}
	state, err := getOrCreateSharedState(c)
	if err != nil {
		return nil, err
	}
	return newGatewaySourceWithRouteLister(lister, nsLister, state)
}

func newGatewaySourceWithRouteLister(lister routeLister, nsLister namespaceLister, state *routesState) (source.DNSSource, error) {
	return &gatewaySource{lister: lister, nsLister: nsLister, DefaultDNSSource: source.NewDefaultDNSSource(nil), state: state}, nil
}

func (s *gatewaySource) Setup() error {
	routes, err := s.lister.ListAttached(nil)
	if err != nil {
		return err
	}
	for _, route := range routes {
		gateways := extractGatewayNames(route)
		s.state.AddRoute(routeStateName(route), gateways)
	}
	return nil
}

func (s *gatewaySource) GetDNSInfo(log logger.LogContext, obj resources.ObjectData, current *source.DNSCurrentState) (*source.DNSInfo, error) {
	info := &source.DNSInfo{}
	hosts, err := s.extractServerHosts(log, obj)
	if err != nil {
		return nil, err
	}
	names := utils.StringSet{}
	all := current.AnnotatedNames.Contains("all") || current.AnnotatedNames.Contains("*")
	for _, host := range hosts {
		if host != "" && (all || current.AnnotatedNames.Contains(host)) {
			names.Add(host)
		}
	}
	_, del := current.AnnotatedNames.DiffFrom(names)
	del.Remove("all")
	del.Remove("*")
	if len(del) > 0 {
		return info, fmt.Errorf("annotated dns names %s not declared by gateway.spec.listeners[].hostname", del)
	}
	info.Names = dns.NewDNSNameSetFromStringSet(names, current.GetSetIdentifier())
	info.Targets = s.getTargets(obj)
	if v := obj.GetAnnotations()[source.RESOLVE_TARGETS_TO_ADDRS_ANNOTATION]; v != "" {
		info.ResolveTargetsToAddresses = new(v == "true")
	}
	info.Ignore = obj.GetAnnotations()[dns.AnnotationIgnore]
	return info, nil
}

func (s *gatewaySource) extractServerHosts(log logger.LogContext, obj resources.ObjectData) ([]string, error) {
	var hosts []string
	switch data := obj.(type) {
	case *gatewayapisv1.Gateway:
		for _, listener := range data.Spec.Listeners {
			if listener.Hostname != nil {
				hosts = append(hosts, string(*listener.Hostname))
			}
		}
	case *gatewayapisv1beta1.Gateway:
		for _, listener := range data.Spec.Listeners {
			if listener.Hostname != nil {
				hosts = append(hosts, string(*listener.Hostname))
			}
		}
	default:
		return nil, fmt.Errorf("unexpected istio gateway type: %#v", obj)
	}

	routes, err := s.lister.ListAttached(new(resources.NewObjectNameForData(obj)))
	if err != nil {
		return nil, err
	}

	addHost := func(hosts []string, host string) []string {
		for _, h := range hosts {
			if h == host {
				return hosts
			}
			if strings.HasPrefix(h, "*.") && strings.HasSuffix(host, h[1:]) && !strings.Contains(host[:len(host)-len(h)+1], ".") {
				return hosts
			}
		}
		return append(hosts, host)
	}

	allListeners := gatewayListeners(obj)
	gatewayName := resources.NewObjectNameForData(obj)

	for _, route := range routes {
		if ls, ok := route.(*gatewayapisv1.ListenerSet); ok {
			allowed, err := listenerSetAllowed(log, s.nsLister, obj, ls)
			if err != nil {
				return nil, err
			}
			if allowed {
				for _, listener := range ls.Spec.Listeners {
					if listener.Hostname != nil {
						hosts = addHost(hosts, string(*listener.Hostname))
					}
				}
			}
			continue
		}
		listeners, ok := referencedListeners(route, gatewayName, allListeners)
		if !ok {
			continue
		}
		attached, err := attachedListeners(log, s.nsLister, gatewayName.Namespace(), route, listeners)
		if err != nil {
			return nil, err
		}
		for _, h := range attachedHostnames(routeHostnames(route), attached) {
			hosts = addHost(hosts, string(h))
		}
	}
	return hosts, nil
}

func (s *gatewaySource) getTargets(obj resources.ObjectData) utils.StringSet {
	var (
		hostnames   []string
		ipAddresses []string
	)
	switch data := obj.(type) {
	case *gatewayapisv1.Gateway:
		for _, address := range data.Status.Addresses {
			t := address.Type
			switch {
			case t != nil && *t == gatewayapisv1.HostnameAddressType:
				hostnames = append(hostnames, address.Value)
			case t == nil || *t == gatewayapisv1.IPAddressType:
				ipAddresses = append(ipAddresses, address.Value)
			}
		}
	case *gatewayapisv1beta1.Gateway:
		for _, address := range data.Status.Addresses {
			t := address.Type
			switch {
			case t != nil && *t == gatewayapisv1beta1.HostnameAddressType:
				hostnames = append(hostnames, address.Value)
			case t == nil || *t == gatewayapisv1beta1.IPAddressType:
				ipAddresses = append(ipAddresses, address.Value)
			}
		}
	}
	switch {
	case len(hostnames) == 1:
		return utils.NewStringSet(hostnames...)
	case len(ipAddresses) > 0:
		return utils.NewStringSet(ipAddresses...)
	case len(hostnames) > 1:
		return utils.NewStringSet(hostnames...)
	default:
		return nil
	}
}

var _ routeLister = &routeResources{}

type routeResources struct {
	// optional resources are nil if their CRD is not deployed
	resources []resources.Interface
}

func newServiceLister(c controller.Interface) (*routeResources, error) {
	httprouteResources, err := c.GetMainCluster().Resources().GetByGK(GroupKindHTTPRoute)
	if err != nil {
		return nil, err
	}
	l := &routeResources{resources: []resources.Interface{httprouteResources}}
	for _, gk := range []schema.GroupKind{GroupKindGRPCRoute, GroupKindTLSRoute, GroupKindListenerSet} {
		res, err := c.GetMainCluster().Resources().GetByGK(gk)
		if err != nil {
			if isMissingResource(err, gk) {
				continue
			}
			return nil, fmt.Errorf("newServiceLister() failed for %s: %s", gk, err)
		}
		l.resources = append(l.resources, res)
	}
	return l, nil
}

func (l *routeResources) ListAttached(gateway *resources.ObjectName) ([]resources.ObjectData, error) {
	var all []resources.ObjectData
	for _, res := range l.resources {
		objs, err := res.List(metav1.ListOptions{})
		if err != nil {
			return nil, err
		}
		for _, obj := range objs {
			all = append(all, obj.Data())
		}
	}
	return filterAttached(all, gateway), nil
}

func filterAttached(objs []resources.ObjectData, gateway *resources.ObjectName) []resources.ObjectData {
	if gateway == nil {
		return objs
	}
	var array []resources.ObjectData
	for _, obj := range objs {
		if extractGatewayNames(obj).Contains(*gateway) {
			array = append(array, obj)
		}
	}
	return array
}
