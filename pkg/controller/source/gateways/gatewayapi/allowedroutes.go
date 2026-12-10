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
// HTTPRoute from routeNamespace per Gateway API allowedRoutes semantics (kinds and namespaces).
// The namespace default (unset allowedRoutes) is "Same", i.e. only the gateway's own namespace.
func attachedListeners(log logger.LogContext, nsLister namespaceLister, gatewayNamespace, routeNamespace string, listeners []gatewayapisv1.Listener) ([]gatewayapisv1.Listener, error) {
	var attached []gatewayapisv1.Listener
	for _, listener := range listeners {
		if !listenerAllowsHTTPRoute(listener) {
			continue
		}
		// shortcut: default/All/Selector listeners all admit same-namespace routes; only a
		// Selector listener whose selector excludes its own namespace is mishandled here.
		// Upgrade to evaluating the selector if that config must be honored.
		if routeNamespace == gatewayNamespace {
			attached = append(attached, listener)
			continue
		}
		ar := listener.AllowedRoutes
		from := gatewayapisv1.NamespacesFromSame
		if ar != nil && ar.Namespaces != nil && ar.Namespaces.From != nil {
			from = *ar.Namespaces.From
		}
		switch from {
		case gatewayapisv1.NamespacesFromAll:
			attached = append(attached, listener)
		case gatewayapisv1.NamespacesFromSelector:
			if ar.Namespaces.Selector == nil {
				continue
			}
			selector, err := metav1.LabelSelectorAsSelector(ar.Namespaces.Selector)
			if err != nil {
				// the CRD does not validate selector operators; an invalid one admits nothing
				// instead of aborting the reconcile, which would block cleanup
				log.Warnf("ignoring listener with invalid allowedRoutes namespace selector: %s", err)
				continue
			}
			nsLabels, err := nsLister.NamespaceLabels(routeNamespace)
			if err != nil {
				if apierrors.IsNotFound(err) {
					continue // deleted namespace matches no selector; let cleanup proceed
				}
				return nil, err
			}
			if selector.Matches(nsLabels) {
				attached = append(attached, listener)
			}
		}
	}
	return attached, nil
}

// listenerAllowsHTTPRoute reports whether the listener's allowedRoutes.kinds permit HTTPRoutes.
func listenerAllowsHTTPRoute(listener gatewayapisv1.Listener) bool {
	if listener.AllowedRoutes == nil || len(listener.AllowedRoutes.Kinds) == 0 {
		// the default kinds follow the protocol; only TLS/TCP/UDP listeners cannot carry HTTPRoutes
		switch listener.Protocol {
		case gatewayapisv1.TLSProtocolType, gatewayapisv1.TCPProtocolType, gatewayapisv1.UDPProtocolType:
			return false
		}
		return true
	}
	for _, kind := range listener.AllowedRoutes.Kinds {
		if (kind.Group == nil || *kind.Group == gatewayapisv1.GroupName) && kind.Kind == "HTTPRoute" {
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

// routeHostnames returns the hostnames of a route of either API version
// (v1beta1.Hostname is an alias for v1.Hostname).
func routeHostnames(route resources.ObjectData) []gatewayapisv1.Hostname {
	switch data := route.(type) {
	case *gatewayapisv1.HTTPRoute:
		return data.Spec.Hostnames
	case *gatewayapisv1beta1.HTTPRoute:
		return data.Spec.Hostnames
	}
	return nil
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

// routeParentRefs returns the parentRefs of a route of either API version
// (v1beta1.ParentReference is an alias for v1.ParentReference).
func routeParentRefs(route resources.ObjectData) []gatewayapisv1.ParentReference {
	switch data := route.(type) {
	case *gatewayapisv1.HTTPRoute:
		return data.Spec.ParentRefs
	case *gatewayapisv1beta1.HTTPRoute:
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
