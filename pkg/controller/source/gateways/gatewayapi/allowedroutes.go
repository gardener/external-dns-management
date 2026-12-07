// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package gatewayapi

import (
	"slices"
	"strings"

	"github.com/gardener/controller-manager-library/pkg/controllermanager/controller"
	"github.com/gardener/controller-manager-library/pkg/logger"
	"github.com/gardener/controller-manager-library/pkg/resources"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	gatewayapisv1 "sigs.k8s.io/gateway-api/apis/v1"
	gatewayapisv1alpha2 "sigs.k8s.io/gateway-api/apis/v1alpha2"
	gatewayapisv1beta1 "sigs.k8s.io/gateway-api/apis/v1beta1"
)

// namespaceLister fetches the labels of a namespace, needed for the
// allowedRoutes "Selector" case.
type namespaceLister interface {
	NamespaceLabels(name string) (labels.Set, error)
}

var _ namespaceLister = &cachedNamespaceLister{}

type cachedNamespaceLister struct {
	namespaces resources.Interface
}

func newNamespaceLister(c controller.Interface) (*cachedNamespaceLister, error) {
	nsResources, err := c.GetMainCluster().Resources().GetByExample(&corev1.Namespace{})
	if err != nil {
		return nil, err
	}
	return &cachedNamespaceLister{namespaces: nsResources}, nil
}

func (l *cachedNamespaceLister) NamespaceLabels(name string) (labels.Set, error) {
	obj, err := l.namespaces.GetCached(name)
	if err != nil {
		return nil, err
	}
	return obj.GetLabels(), nil
}

// attachedListeners returns the subset of the given (referenced) listeners that accept the
// route per Gateway API allowedRoutes semantics (kinds and namespaces).
// The namespace default (unset allowedRoutes) is "Same", i.e. only the gateway's own namespace.
func attachedListeners(log logger.LogContext, nsLister namespaceLister, gatewayNamespace string, route resources.ObjectData, listeners []gatewayapisv1.Listener) ([]gatewayapisv1.Listener, error) {
	var attached []gatewayapisv1.Listener
	for _, listener := range listeners {
		if !listenerAllowsRoute(listener, routeKind(route)) {
			continue
		}
		ar := listener.AllowedRoutes
		from := gatewayapisv1.NamespacesFromSame
		var selector *metav1.LabelSelector
		if ar != nil && ar.Namespaces != nil {
			if ar.Namespaces.From != nil {
				from = *ar.Namespaces.From
			}
			selector = ar.Namespaces.Selector
		}
		ok, err := namespaceAllowed(log, nsLister, from, selector, gatewayNamespace, route.GetNamespace())
		if err != nil {
			return nil, err
		}
		if ok {
			attached = append(attached, listener)
		}
	}
	return attached, nil
}

// listenerSetAllowed reports whether the gateway admits the ListenerSet per spec.allowedListeners.
// The default (unset allowedListeners) is "None", i.e. no ListenerSets.
func listenerSetAllowed(log logger.LogContext, nsLister namespaceLister, gateway resources.ObjectData, ls *gatewayapisv1.ListenerSet) (bool, error) {
	al := gatewayAllowedListeners(gateway)
	if al == nil || al.Namespaces == nil || al.Namespaces.From == nil {
		return false, nil
	}
	return namespaceAllowed(log, nsLister, *al.Namespaces.From, al.Namespaces.Selector, gateway.GetNamespace(), ls.Namespace)
}

// namespaceAllowed evaluates a Same/All/Selector/None namespace restriction of the gateway for an object in namespace.
func namespaceAllowed(log logger.LogContext, nsLister namespaceLister, from gatewayapisv1.FromNamespaces, sel *metav1.LabelSelector, gatewayNamespace, namespace string) (bool, error) {
	switch from {
	case gatewayapisv1.NamespacesFromSame:
		return namespace == gatewayNamespace, nil
	case gatewayapisv1.NamespacesFromAll:
		return true, nil
	case gatewayapisv1.NamespacesFromSelector:
		if sel == nil {
			return false, nil
		}
		selector, err := metav1.LabelSelectorAsSelector(sel)
		if err != nil {
			// the CRD does not validate selector operators; an invalid one admits nothing
			// instead of aborting the reconcile, which would block cleanup
			log.Warnf("ignoring invalid namespace selector: %s", err)
			return false, nil
		}
		nsLabels, err := nsLister.NamespaceLabels(namespace)
		if err != nil {
			if apierrors.IsNotFound(err) {
				return false, nil // deleted namespace matches no selector; let cleanup proceed
			}
			return false, err
		}
		return selector.Matches(nsLabels), nil
	}
	return false, nil
}

// listenerAllowsRoute reports whether the listener's allowedRoutes.kinds permit routes of the given kind.
func listenerAllowsRoute(listener gatewayapisv1.Listener, kind string) bool {
	if listener.AllowedRoutes == nil || len(listener.AllowedRoutes.Kinds) == 0 {
		// the default kinds follow the protocol: TLSRoutes need TLS listeners,
		// HTTPRoutes and GRPCRoutes cannot use TLS/TCP/UDP listeners
		switch listener.Protocol {
		case gatewayapisv1.TLSProtocolType:
			return kind == GroupKindTLSRoute.Kind
		case gatewayapisv1.TCPProtocolType, gatewayapisv1.UDPProtocolType:
			return false
		}
		return kind == GroupKindHTTPRoute.Kind || kind == GroupKindGRPCRoute.Kind
	}
	for _, k := range listener.AllowedRoutes.Kinds {
		if (k.Group == nil || *k.Group == gatewayapisv1.GroupName) && string(k.Kind) == kind {
			return true
		}
	}
	return false
}

// attachedHostnames returns the route hostnames within the hostname of at least one attached
// listener. A hostname broader than the listener's (e.g. route "*.example.com" on listener
// "foo.example.com") is dropped, as its intersection is the listener hostname, which is
// published anyway.
func attachedHostnames(hostnames []gatewayapisv1.Hostname, listeners []gatewayapisv1.Listener) []gatewayapisv1.Hostname {
	var result []gatewayapisv1.Hostname
	for _, h := range hostnames {
		if slices.ContainsFunc(listeners, func(l gatewayapisv1.Listener) bool {
			return l.Hostname == nil || hostnameWithin(string(h), string(*l.Hostname))
		}) {
			result = append(result, h)
		}
	}
	return result
}

// hostnameWithin reports whether host (possibly a wildcard) is covered by the listener hostname.
// A listener wildcard "*.example.com" covers any subdomain depth, but not "example.com".
func hostnameWithin(host, listenerHost string) bool {
	return host == listenerHost || (strings.HasPrefix(listenerHost, "*.") && strings.HasSuffix(host, listenerHost[1:]))
}

// routeHostnames returns the hostnames of a route of any supported kind and API version
// (v1beta1/v1alpha2 Hostname is an alias for v1.Hostname).
func routeHostnames(route resources.ObjectData) []gatewayapisv1.Hostname {
	switch data := route.(type) {
	case *gatewayapisv1.HTTPRoute:
		return data.Spec.Hostnames
	case *gatewayapisv1beta1.HTTPRoute:
		return data.Spec.Hostnames
	case *gatewayapisv1.GRPCRoute:
		return data.Spec.Hostnames
	case *gatewayapisv1.TLSRoute:
		return data.Spec.Hostnames
	case *gatewayapisv1alpha2.TLSRoute:
		return data.Spec.Hostnames
	}
	return nil
}

// routeKind returns the kind of a route, or "" for unsupported objects.
func routeKind(route resources.ObjectData) string {
	switch route.(type) {
	case *gatewayapisv1.HTTPRoute, *gatewayapisv1beta1.HTTPRoute:
		return GroupKindHTTPRoute.Kind
	case *gatewayapisv1.GRPCRoute:
		return GroupKindGRPCRoute.Kind
	case *gatewayapisv1.TLSRoute, *gatewayapisv1alpha2.TLSRoute:
		return GroupKindTLSRoute.Kind
	}
	return ""
}

// gatewayListeners returns the listeners of a gateway of either API version
// (v1beta1.Listener is an alias for v1.Listener).
func gatewayListeners(obj resources.ObjectData) []gatewayapisv1.Listener {
	switch data := obj.(type) {
	case *gatewayapisv1.Gateway:
		return data.Spec.Listeners
	case *gatewayapisv1beta1.Gateway:
		return data.Spec.Listeners
	}
	return nil
}

// gatewayAllowedListeners returns spec.allowedListeners of a gateway of either API version.
func gatewayAllowedListeners(obj resources.ObjectData) *gatewayapisv1.AllowedListeners {
	switch data := obj.(type) {
	case *gatewayapisv1.Gateway:
		return data.Spec.AllowedListeners
	case *gatewayapisv1beta1.Gateway:
		return data.Spec.AllowedListeners
	}
	return nil
}

// routeParentRefs returns the parentRefs of a route of any supported kind and API version
// (v1beta1/v1alpha2 ParentReference is an alias for v1.ParentReference).
func routeParentRefs(route resources.ObjectData) []gatewayapisv1.ParentReference {
	switch data := route.(type) {
	case *gatewayapisv1.HTTPRoute:
		return data.Spec.ParentRefs
	case *gatewayapisv1beta1.HTTPRoute:
		return data.Spec.ParentRefs
	case *gatewayapisv1.GRPCRoute:
		return data.Spec.ParentRefs
	case *gatewayapisv1.TLSRoute:
		return data.Spec.ParentRefs
	case *gatewayapisv1alpha2.TLSRoute:
		return data.Spec.ParentRefs
	}
	return nil
}

// referencedListeners returns the gateway listeners the route's parentRefs to the gateway
// attach to: a parentRef with sectionName and/or port only targets the matching listeners,
// otherwise all of them. ok is false if the route does not attach to the gateway at all.
func referencedListeners(route resources.ObjectData, gateway resources.ObjectName, all []gatewayapisv1.Listener) ([]gatewayapisv1.Listener, bool) {
	selected := make([]bool, len(all))
	for _, ref := range routeParentRefs(route) {
		if !isGatewayParentRef(ref) {
			continue
		}
		namespace := route.GetNamespace()
		if ref.Namespace != nil {
			namespace = string(*ref.Namespace)
		}
		if resources.NewObjectName(namespace, string(ref.Name)) != gateway {
			continue
		}
		if ref.SectionName == nil && ref.Port == nil {
			return all, true
		}
		for i, l := range all {
			if (ref.SectionName == nil || l.Name == *ref.SectionName) && (ref.Port == nil || l.Port == *ref.Port) {
				selected[i] = true
			}
		}
	}
	var listeners []gatewayapisv1.Listener
	for i, l := range all {
		if selected[i] {
			listeners = append(listeners, l)
		}
	}
	return listeners, len(listeners) > 0
}
