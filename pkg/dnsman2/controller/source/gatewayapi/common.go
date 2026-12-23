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
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/sets"
	"k8s.io/client-go/discovery"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	gatewayapisv1 "sigs.k8s.io/gateway-api/apis/v1"
	gatewayapisv1alpha2 "sigs.k8s.io/gateway-api/apis/v1alpha2"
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
	// V1Alpha2 represents Gateway API v1alpha2 (only relevant for TLSRoute).
	V1Alpha2 APIVersion = "v1alpha2"
)

// OptionalResources describes which optional Gateway API resources are served by the cluster
// in addition to the required Gateway and HTTPRoute.
type OptionalResources struct {
	// GRPCRoute is true if GRPCRoute v1 is served.
	GRPCRoute bool
	// TLSRoute is the served TLSRoute version (V1 preferred over V1Alpha2), or empty if not served.
	TLSRoute APIVersion
	// ListenerSet is true if ListenerSet v1 is served.
	ListenerSet bool
}

// route is the kind-independent view of an HTTPRoute, GRPCRoute or TLSRoute.
type route struct {
	kind       string
	namespace  string
	parentRefs []gatewayapisv1.ParentReference
	hostnames  []gatewayapisv1.Hostname
}

// toRoute returns the kind-independent view of a supported route object.
// v1beta1/v1alpha2 ParentReference and Hostname are aliases of the v1 types.
func toRoute(obj client.Object) (route, bool) {
	switch o := obj.(type) {
	case *gatewayapisv1.HTTPRoute:
		return route{"HTTPRoute", o.Namespace, o.Spec.ParentRefs, o.Spec.Hostnames}, true
	case *gatewayapisv1beta1.HTTPRoute:
		return route{"HTTPRoute", o.Namespace, o.Spec.ParentRefs, o.Spec.Hostnames}, true
	case *gatewayapisv1.GRPCRoute:
		return route{"GRPCRoute", o.Namespace, o.Spec.ParentRefs, o.Spec.Hostnames}, true
	case *gatewayapisv1.TLSRoute:
		return route{"TLSRoute", o.Namespace, o.Spec.ParentRefs, o.Spec.Hostnames}, true
	case *gatewayapisv1alpha2.TLSRoute:
		return route{"TLSRoute", o.Namespace, o.Spec.ParentRefs, o.Spec.Hostnames}, true
	}
	return route{}, false
}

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
// Hosts of the optional resources are only considered for v1 Gateways.
func GetDNSSpecInput[T client.Object](ctx context.Context, r *common.SourceReconciler[T], gatewayObj client.Object, optional OptionalResources) (*common.DNSSpecInput, error) {
	annotations := common.GetMergedAnnotation(r.GVK, r.State, gatewayObj)

	names, err := getDNSNames(ctx, r, gatewayObj, annotations, optional)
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
	return ExtractGatewayKeysFromObject(gvk, route)
}

// ExtractGatewayKeysFromObject extracts the gateway keys from the given route (HTTPRoute, GRPCRoute, TLSRoute)
// or ListenerSet resource.
func ExtractGatewayKeysFromObject(gvk schema.GroupVersionKind, obj client.Object) []client.ObjectKey {
	var refs []gatewayapisv1.ParentReference
	if ls, ok := obj.(*gatewayapisv1.ListenerSet); ok {
		ref := ls.Spec.ParentRef
		refs = []gatewayapisv1.ParentReference{{Group: ref.Group, Kind: ref.Kind, Namespace: ref.Namespace, Name: ref.Name}}
	} else if r, ok := toRoute(obj); ok {
		refs = r.parentRefs
	}
	var keys []client.ObjectKey
	for _, ref := range refs {
		if key, ok := parentRefGatewayKey(gvk, obj.GetNamespace(), ref); ok {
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
func referencedListeners(gvk schema.GroupVersionKind, r route, gatewayKey client.ObjectKey, all []gatewayapisv1.Listener) ([]gatewayapisv1.Listener, bool) {
	selected := make([]bool, len(all))
	for _, ref := range r.parentRefs {
		if key, ok := parentRefGatewayKey(gvk, r.namespace, ref); !ok || key != gatewayKey {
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

// DetermineOptionalResources determines the optional Gateway API resources served by the API server.
func DetermineOptionalResources(dc discovery.DiscoveryInterface) (OptionalResources, error) {
	v1Kinds, err := servedKinds(dc, V1)
	if err != nil {
		return OptionalResources{}, err
	}
	v1alpha2Kinds, err := servedKinds(dc, V1Alpha2)
	if err != nil {
		return OptionalResources{}, err
	}
	result := OptionalResources{
		GRPCRoute:   v1Kinds.Has("GRPCRoute"),
		ListenerSet: v1Kinds.Has("ListenerSet"),
	}
	switch {
	case v1Kinds.Has("TLSRoute"):
		result.TLSRoute = V1
	case v1alpha2Kinds.Has("TLSRoute"):
		result.TLSRoute = V1Alpha2
	}
	return result, nil
}

func servedKinds(dc discovery.DiscoveryInterface, version APIVersion) (sets.Set[string], error) {
	list, err := dc.ServerResourcesForGroupVersion(gatewayapisv1.GroupName + "/" + string(version))
	if err != nil && !apierrors.IsNotFound(err) {
		return nil, err
	}
	kinds := sets.New[string]()
	if list != nil {
		for _, r := range list.APIResources {
			kinds.Insert(r.Kind)
		}
	}
	return kinds, nil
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

func getDNSNames[T client.Object](ctx context.Context, r *common.SourceReconciler[T], gatewayObj client.Object, annotations map[string]string, optional OptionalResources) (*utils.UniqueStrings, error) {
	annotatedNames, err := common.GetDNSNamesFromAnnotations(annotations)
	if err != nil {
		return nil, err
	}
	if annotatedNames == nil {
		return nil, nil
	}

	hosts, err := extractHosts(ctx, r.Client, gatewayObj, optional)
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

func extractHosts(ctx context.Context, c client.Client, gatewayObj client.Object, optional OptionalResources) ([]string, error) {
	listeners, err := getListeners(gatewayObj)
	if err != nil {
		return nil, err
	}
	attached, err := listAttached(ctx, c, gatewayObj, optional)
	if err != nil {
		return nil, err
	}

	var hosts []string
	for _, listener := range listeners {
		if listener.Hostname != nil {
			hosts = append(hosts, string(*listener.Hostname))
		}
	}
	addHost := func(host string) {
		for _, h := range hosts {
			if h == host || common.MatchesWildcardSingleSubdomain(host, h) {
				return
			}
		}
		hosts = append(hosts, host)
	}
	for _, a := range attached {
		for _, h := range a.hostnames {
			addHost(string(h))
		}
	}
	return hosts, nil
}

// attachedObject is a route or ListenerSet attached to and admitted by a gateway, with the hostnames it contributes.
type attachedObject struct {
	obj       client.Object
	hostnames []gatewayapisv1.Hostname
}

// listAttached returns the routes and ListenerSets attached to and admitted by the gateway.
func listAttached(ctx context.Context, c client.Client, gatewayObj client.Object, optional OptionalResources) ([]attachedObject, error) {
	objs, err := listCandidates(ctx, c, gatewayObj, optional)
	if err != nil {
		return nil, err
	}
	allListeners, err := getListeners(gatewayObj)
	if err != nil {
		return nil, err
	}
	gvk := GetGVKV1() // only group and kind of parent references are compared
	var attached []attachedObject
	for _, obj := range objs {
		var (
			hostnames []gatewayapisv1.Hostname
			ok        bool
		)
		if ls, isListenerSet := obj.(*gatewayapisv1.ListenerSet); isListenerSet {
			hostnames, ok, err = listenerSetHostnames(ctx, c, gvk, gatewayObj, ls)
		} else {
			r, _ := toRoute(obj)
			hostnames, ok, err = attachedRouteHostnames(ctx, c, gvk, gatewayObj, allListeners, r)
		}
		if err != nil {
			return nil, err
		}
		if ok {
			attached = append(attached, attachedObject{obj: obj, hostnames: hostnames})
		}
	}
	return attached, nil
}

// listCandidates lists all HTTPRoutes of the gateway's API version and, for v1 Gateways,
// the optional GRPCRoutes, TLSRoutes and ListenerSets served by the cluster.
func listCandidates(ctx context.Context, c client.Client, gatewayObj client.Object, optional OptionalResources) ([]client.Object, error) {
	var lists []client.ObjectList
	switch gatewayObj.(type) {
	case *gatewayapisv1beta1.Gateway:
		lists = append(lists, &gatewayapisv1beta1.HTTPRouteList{})
	case *gatewayapisv1.Gateway:
		lists = append(lists, &gatewayapisv1.HTTPRouteList{})
		if optional.GRPCRoute {
			lists = append(lists, &gatewayapisv1.GRPCRouteList{})
		}
		switch optional.TLSRoute {
		case V1:
			lists = append(lists, &gatewayapisv1.TLSRouteList{})
		case V1Alpha2:
			lists = append(lists, &gatewayapisv1alpha2.TLSRouteList{})
		}
		if optional.ListenerSet {
			lists = append(lists, &gatewayapisv1.ListenerSetList{})
		}
	default:
		return nil, fmt.Errorf("unknown gateway object: %T", gatewayObj)
	}

	var objs []client.Object
	for _, list := range lists {
		if err := c.List(ctx, list); err != nil {
			return nil, err
		}
		items, err := meta.ExtractList(list)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			objs = append(objs, item.(client.Object))
		}
	}
	return objs, nil
}

// listenerSetHostnames returns the listener hostnames of the ListenerSet. ok is false if it is not attached to
// the gateway or not admitted per spec.allowedListeners. The default (unset allowedListeners) is "None".
func listenerSetHostnames(ctx context.Context, c client.Client, gvk schema.GroupVersionKind, gatewayObj client.Object, ls *gatewayapisv1.ListenerSet) ([]gatewayapisv1.Hostname, bool, error) {
	gateway, ok := gatewayObj.(*gatewayapisv1.Gateway)
	if !ok || !slices.Contains(ExtractGatewayKeysFromObject(gvk, ls), client.ObjectKeyFromObject(gateway)) {
		return nil, false, nil
	}
	al := gateway.Spec.AllowedListeners
	if al == nil || al.Namespaces == nil || al.Namespaces.From == nil {
		return nil, false, nil
	}
	allowed, err := namespaceAllowed(ctx, c, gateway, *al.Namespaces.From, al.Namespaces.Selector, ls.Namespace)
	if err != nil || !allowed {
		return nil, false, err
	}
	var hostnames []gatewayapisv1.Hostname
	for _, l := range ls.Spec.Listeners {
		if l.Hostname != nil {
			hostnames = append(hostnames, *l.Hostname)
		}
	}
	return hostnames, true, nil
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

// attachedRouteHostnames returns the route hostnames admitted by the gateway listeners.
// ok is false if the route is not attached to the gateway.
func attachedRouteHostnames(ctx context.Context, c client.Client, gvk schema.GroupVersionKind, gatewayObj client.Object, allListeners []gatewayapisv1.Listener, r route) ([]gatewayapisv1.Hostname, bool, error) {
	// multiple parentRefs may resolve to the same gateway; check admission once per route
	listeners, ok := referencedListeners(gvk, r, client.ObjectKeyFromObject(gatewayObj), allListeners)
	if !ok {
		return nil, false, nil
	}
	attached, err := attachedListeners(ctx, c, gatewayObj, listeners, r.kind, r.namespace)
	if err != nil || len(attached) == 0 {
		return nil, false, err
	}
	if len(r.hostnames) == 0 {
		return nil, true, nil // the route inherits the listener hostnames
	}
	hostnames := attachedHostnames(r.hostnames, attached)
	// no hostname intersects the listeners: the route is not accepted
	return hostnames, len(hostnames) > 0, nil
}

// attachedListeners returns the subset of the given (referenced) listeners that accept a route of
// the given kind from routeNamespace per Gateway API allowedRoutes semantics (kinds and namespaces).
// The namespace default (unset allowedRoutes) is "Same", i.e. only the gateway's own namespace.
// Without this check, a tenant could attach a cross-namespace route to a foreign gateway
// and inject DNS names into its zone.
func attachedListeners(ctx context.Context, c client.Client, gatewayObj client.Object, listeners []gatewayapisv1.Listener, kind, routeNamespace string) ([]gatewayapisv1.Listener, error) {
	var attached []gatewayapisv1.Listener
	for _, listener := range listeners {
		if !listenerAllowsRoute(listener, kind) {
			continue
		}
		from := gatewayapisv1.NamespacesFromSame
		var selector *metav1.LabelSelector
		if ar := listener.AllowedRoutes; ar != nil && ar.Namespaces != nil {
			if ar.Namespaces.From != nil {
				from = *ar.Namespaces.From
			}
			selector = ar.Namespaces.Selector
		}
		ok, err := namespaceAllowed(ctx, c, gatewayObj, from, selector, routeNamespace)
		if err != nil {
			return nil, err
		}
		if ok {
			attached = append(attached, listener)
		}
	}
	return attached, nil
}

// namespaceAllowed evaluates a Same/All/Selector/None namespace restriction of the gateway for an object in namespace.
func namespaceAllowed(ctx context.Context, c client.Client, gatewayObj client.Object, from gatewayapisv1.FromNamespaces, sel *metav1.LabelSelector, namespace string) (bool, error) {
	switch from {
	case gatewayapisv1.NamespacesFromSame:
		return namespace == gatewayObj.GetNamespace(), nil
	case gatewayapisv1.NamespacesFromAll:
		return true, nil
	case gatewayapisv1.NamespacesFromSelector:
		selector, err := metav1.LabelSelectorAsSelector(sel)
		if err != nil {
			// the CRD does not validate selector operators; an invalid one admits nothing
			// instead of aborting the reconcile, which would block cleanup
			logf.FromContext(ctx).Info("ignoring invalid namespace selector", "gateway", client.ObjectKeyFromObject(gatewayObj), "error", err.Error())
			return false, nil
		}
		ns := &corev1.Namespace{}
		if err := c.Get(ctx, client.ObjectKey{Name: namespace}, ns); err != nil {
			if apierrors.IsNotFound(err) {
				// a deleted namespace matches no selector, not even an empty one, so cleanup can proceed
				return false, nil
			}
			return false, err
		}
		return selector.Matches(labels.Set(ns.Labels)), nil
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
			return kind == "TLSRoute"
		case gatewayapisv1.TCPProtocolType, gatewayapisv1.UDPProtocolType:
			return false
		}
		return kind == "HTTPRoute" || kind == "GRPCRoute"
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
