// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package gatewayapi

import (
	"context"
	"fmt"
	"slices"
	"strings"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/discovery"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	gatewayapisv1 "sigs.k8s.io/gateway-api/apis/v1"
	gatewayapisv1beta1 "sigs.k8s.io/gateway-api/apis/v1beta1"

	"github.com/gardener/external-dns-management/pkg/dnsman2/controller/source/common"
	"github.com/gardener/external-dns-management/pkg/dnsman2/dns/utils"
)

// APIVersion represents the Gateway API version.
type APIVersion string

const (
	// V1Beta1 represents Gateway API v1beta1.
	V1Beta1 APIVersion = "v1beta1"
	// V1 represents Gateway API v1.
	V1 APIVersion = "v1"
)

// GetGVKV1beta1 returns the GroupVersionKind for Gateway API v1beta1 Gateway resource.
func GetGVKV1beta1() schema.GroupVersionKind {
	resource := gatewayapisv1beta1.Resource("Gateway").WithVersion(string(V1Beta1))
	return schema.GroupVersionKind{
		Group:   resource.Group,
		Version: resource.Version,
		Kind:    resource.Resource,
	}
}

// GetGVKV1 returns the GroupVersionKind for Gateway API v1 Gateway resource.
func GetGVKV1() schema.GroupVersionKind {
	resource := gatewayapisv1beta1.Resource("Gateway").WithVersion(string(V1))
	return schema.GroupVersionKind{
		Group:   resource.Group,
		Version: resource.Version,
		Kind:    resource.Resource,
	}
}

// GetDNSSpecInput constructs a DNSSpecInput from the given Gateway resource.
func GetDNSSpecInput[T client.Object](ctx context.Context, r *common.SourceReconciler[T], gatewayObj client.Object) (*common.DNSSpecInput, error) {
	annotations := common.GetMergedAnnotation(r.GVK, r.State, gatewayObj)

	names, err := getDNSNames(ctx, r, gatewayObj, annotations)
	if err != nil {
		return nil, err
	}
	if names == nil {
		return nil, nil
	}

	targets, err := getTargets(gatewayObj)
	if err != nil {
		return nil, err
	}

	return common.AugmentFromCommonAnnotations(annotations, common.DNSSpecInput{
		Names:   names,
		Targets: targets,
	})
}

// ExtractGatewayKeys extracts the gateway keys from the given HTTPRoute resource
func ExtractGatewayKeys(gvk schema.GroupVersionKind, route *gatewayapisv1.HTTPRoute) []client.ObjectKey {
	var keys []client.ObjectKey
	for _, ref := range route.Spec.ParentRefs {
		if key, ok := parentRefGatewayKey(gvk, route.Namespace, ref); ok {
			keys = append(keys, key)
		}
	}
	return keys
}

func parentRefGatewayKey(gvk schema.GroupVersionKind, routeNamespace string, ref gatewayapisv1.ParentReference) (client.ObjectKey, bool) {
	if (ref.Group != nil && string(*ref.Group) != gvk.Group) || (ref.Kind != nil && string(*ref.Kind) != gvk.Kind) {
		return client.ObjectKey{}, false
	}
	namespace := routeNamespace
	if ref.Namespace != nil {
		namespace = string(*ref.Namespace)
	}
	return client.ObjectKey{Namespace: namespace, Name: string(ref.Name)}, true
}

// referencedListeners returns the gateway listeners the route's parentRefs to gatewayKey
// attach to: a parentRef with sectionName and/or port only targets the matching listeners,
// otherwise all of them. ok is false if the route does not attach to the gateway at all.
func referencedListeners(gvk schema.GroupVersionKind, route *gatewayapisv1.HTTPRoute, gatewayKey client.ObjectKey, all []gatewayapisv1.Listener) ([]gatewayapisv1.Listener, bool) {
	selected := make([]bool, len(all))
	for _, ref := range route.Spec.ParentRefs {
		if key, ok := parentRefGatewayKey(gvk, route.Namespace, ref); !ok || key != gatewayKey {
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

// DetermineAPIVersion determines the Gateway API version supported by the API server.
// It prefers v1 over v1beta1 if both are available and returns nil if neither is supported.
func DetermineAPIVersion(dc discovery.DiscoveryInterface) (*APIVersion, error) {
	v1, err := dc.ServerResourcesForGroupVersion(GetGVKV1().GroupVersion().String())
	if err != nil && !apierrors.IsNotFound(err) {
		return nil, err
	}
	if v1 != nil && hasRelevantCRDs(v1.APIResources) {
		return new(V1), nil // v1 CRDs found, no need to check for v1beta1
	}

	v1beta1, err := dc.ServerResourcesForGroupVersion(GetGVKV1beta1().GroupVersion().String())
	if err != nil && !apierrors.IsNotFound(err) {
		return nil, err
	}
	if v1beta1 != nil && hasRelevantCRDs(v1beta1.APIResources) {
		return new(V1Beta1), nil // v1beta1 CRDs found
	}

	return nil, nil // no relevant CRDs found
}

func hasRelevantCRDs(apiResources []metav1.APIResource) bool {
	for _, requiredKind := range []string{"Gateway", "HTTPRoute"} {
		if !slices.ContainsFunc(apiResources, func(r metav1.APIResource) bool {
			return r.Kind == requiredKind
		}) {
			return false
		}
	}
	return true
}

func getDNSNames[T client.Object](ctx context.Context, r *common.SourceReconciler[T], gatewayObj client.Object, annotations map[string]string) (*utils.UniqueStrings, error) {
	annotatedNames, err := common.GetDNSNamesFromAnnotations(annotations)
	if err != nil {
		return nil, err
	}
	if annotatedNames == nil {
		return nil, nil
	}

	hosts, err := extractHosts(ctx, r.Client, gatewayObj)
	if err != nil {
		return nil, err
	}
	all := common.HasDNSNamesWildcard(annotatedNames)
	dnsNames := utils.NewUniqueStrings()
	for _, host := range hosts {
		if all || annotatedNames.Contains(host) {
			dnsNames.Add(host)
		}
	}

	common.RemoveDNSNamesWildcard(annotatedNames)
	diff := annotatedNames.Difference(dnsNames)
	if len(diff) > 0 {
		return nil, fmt.Errorf("annotated dns names %s not declared by gateway.spec.listeners[].hostname", strings.Join(diff, ", "))
	}
	return dnsNames, nil
}

func extractHosts(ctx context.Context, c client.Client, gatewayObj client.Object) ([]string, error) {
	listeners, err := getListeners(gatewayObj)
	if err != nil {
		return nil, err
	}
	var hosts []string
	for _, listener := range listeners {
		if listener.Hostname != nil {
			hosts = append(hosts, string(*listener.Hostname))
		}
	}

	routes, err := listHTTPRoutes(ctx, c, gatewayObj)
	if err != nil {
		return nil, err
	}

	addHost := func(hosts []string, host string) []string {
		for _, h := range hosts {
			if h == host {
				return hosts
			}
			if common.MatchesWildcardSingleSubdomain(host, h) {
				return hosts
			}
		}
		return append(hosts, host)
	}

	for _, route := range routes {
		for _, host := range route.Spec.Hostnames {
			hosts = addHost(hosts, string(host))
		}
	}
	return hosts, nil
}

func getListeners(gatewayObj client.Object) ([]gatewayapisv1.Listener, error) {
	switch gateway := gatewayObj.(type) {
	case *gatewayapisv1beta1.Gateway:
		return gateway.Spec.Listeners, nil
	case *gatewayapisv1.Gateway:
		return gateway.Spec.Listeners, nil
	default:
		return nil, fmt.Errorf("unknown gateway object: %T", gateway)
	}
}

func listHTTPRoutes(ctx context.Context, c client.Client, gatewayObj client.Object) ([]gatewayapisv1.HTTPRoute, error) {
	routes, gvk, err := listHTTPRoutesFor(ctx, c, gatewayObj)
	if err != nil {
		return nil, err
	}

	allListeners, err := getListeners(gatewayObj)
	if err != nil {
		return nil, err
	}
	gatewayKey := client.ObjectKeyFromObject(gatewayObj)
	var gatewayRoutes []gatewayapisv1.HTTPRoute
	for _, route := range routes {
		// multiple parentRefs may resolve to the same gateway; check admission once per route
		listeners, ok := referencedListeners(*gvk, &route, gatewayKey, allListeners)
		if !ok {
			continue
		}
		attached, err := attachedListeners(ctx, c, gatewayObj, listeners, route.Namespace)
		if err != nil {
			return nil, err
		}
		if len(attached) == 0 {
			continue
		}
		if len(route.Spec.Hostnames) > 0 {
			hostnames := attachedHostnames(route.Spec.Hostnames, attached)
			if len(hostnames) == 0 {
				continue // no hostname intersects the listeners: the route is not accepted
			}
			route.Spec.Hostnames = hostnames
		}
		gatewayRoutes = append(gatewayRoutes, route)
	}
	return gatewayRoutes, nil
}

// attachedListeners returns the subset of the given (referenced) listeners that accept the
// HTTPRoute from routeNamespace per Gateway API allowedRoutes semantics (kinds and namespaces).
// The namespace default (unset allowedRoutes) is "Same", i.e. only the gateway's own namespace.
// Without this check, a tenant could attach a cross-namespace HTTPRoute to a foreign gateway
// and inject DNS names into its zone.
func attachedListeners(ctx context.Context, c client.Client, gatewayObj client.Object, listeners []gatewayapisv1.Listener, routeNamespace string) ([]gatewayapisv1.Listener, error) {
	var (
		attached []gatewayapisv1.Listener
		nsLabels labels.Set // lazily fetched, only for the Selector case
	)
	for _, listener := range listeners {
		if !listenerAllowsHTTPRoute(listener) {
			continue
		}
		// shortcut: default/All/Selector listeners all admit same-namespace routes; only a
		// Selector listener whose selector excludes its own namespace is mishandled here.
		// Upgrade to evaluating the selector if that config must be honored.
		if routeNamespace == gatewayObj.GetNamespace() {
			attached = append(attached, listener)
			continue
		}
		from := gatewayapisv1.NamespacesFromSame
		if ar := listener.AllowedRoutes; ar != nil && ar.Namespaces != nil && ar.Namespaces.From != nil {
			from = *ar.Namespaces.From
		}
		switch from {
		case gatewayapisv1.NamespacesFromAll:
			attached = append(attached, listener)
		case gatewayapisv1.NamespacesFromSelector:
			selector, err := metav1.LabelSelectorAsSelector(listener.AllowedRoutes.Namespaces.Selector)
			if err != nil {
				// the CRD does not validate selector operators; an invalid one admits nothing
				// instead of aborting the reconcile, which would block cleanup
				logf.FromContext(ctx).Info("ignoring listener with invalid allowedRoutes namespace selector", "gateway", client.ObjectKeyFromObject(gatewayObj), "listener", listener.Name, "error", err.Error())
				continue
			}
			if nsLabels == nil {
				ns := &corev1.Namespace{}
				if err := c.Get(ctx, client.ObjectKey{Name: routeNamespace}, ns); err != nil {
					if !apierrors.IsNotFound(err) {
						return nil, err
					}
					nsLabels = labels.Set{} // deleted namespace matches no selector; don't abort (would block cleanup)
				} else {
					nsLabels = ns.Labels
				}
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

func listHTTPRoutesFor(ctx context.Context, c client.Client, gatewayObj client.Object) ([]gatewayapisv1.HTTPRoute, *schema.GroupVersionKind, error) {
	switch gateway := gatewayObj.(type) {
	case *gatewayapisv1beta1.Gateway:
		list := &gatewayapisv1beta1.HTTPRouteList{}
		err := c.List(ctx, list)
		if err != nil {
			return nil, nil, err
		}
		routes := make([]gatewayapisv1.HTTPRoute, len(list.Items))
		for i, route := range list.Items {
			routes[i] = gatewayapisv1.HTTPRoute(route)
		}
		return routes, new(GetGVKV1beta1()), nil
	case *gatewayapisv1.Gateway:
		list := &gatewayapisv1.HTTPRouteList{}
		err := c.List(ctx, list)
		if err != nil {
			return nil, nil, err
		}
		return list.Items, new(GetGVKV1()), nil
	default:
		return nil, nil, fmt.Errorf("unknown gateway object: %T", gateway)
	}
}

func getTargets(gatewayObj client.Object) (*utils.UniqueStrings, error) {
	addresses, err := getStatusAddresses(gatewayObj)
	if err != nil {
		return nil, err
	}
	ips := utils.NewUniqueStrings()
	hosts := utils.NewUniqueStrings()
	for _, address := range addresses {
		switch *address.Type {
		case gatewayapisv1.IPAddressType:
			ips.Add(address.Value)
		case gatewayapisv1.HostnameAddressType:
			hosts.Add(address.Value)
		}
	}
	if ips.Len() > 0 {
		return ips, nil
	}
	return hosts, nil
}

func getStatusAddresses(gatewayObj client.Object) ([]gatewayapisv1.GatewayStatusAddress, error) {
	switch gateway := gatewayObj.(type) {
	case *gatewayapisv1beta1.Gateway:
		return gateway.Status.Addresses, nil
	case *gatewayapisv1.Gateway:
		return gateway.Status.Addresses, nil
	default:
		return nil, fmt.Errorf("unknown gateway object: %T", gateway)
	}
}
