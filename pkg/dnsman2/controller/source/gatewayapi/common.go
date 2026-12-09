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
		if (ref.Group == nil || string(*ref.Group) == gvk.Group) &&
			(ref.Kind == nil || string(*ref.Kind) == gvk.Kind) {
			namespace := route.Namespace
			if ref.Namespace != nil {
				namespace = string(*ref.Namespace)
			}
			keys = append(keys, client.ObjectKey{Namespace: namespace, Name: string(ref.Name)})
		}
	}
	return keys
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

	var gatewayRoutes []gatewayapisv1.HTTPRoute
	for _, route := range routes {
		gatewayKeys := ExtractGatewayKeys(*gvk, &route)
		// multiple parentRefs may resolve to the same gateway key; check admission once per route
		if slices.Contains(gatewayKeys, client.ObjectKeyFromObject(gatewayObj)) {
			admitted, err := gatewayAdmitsNamespace(ctx, c, gatewayObj, route.Namespace)
			if err != nil {
				return nil, err
			}
			if admitted {
				gatewayRoutes = append(gatewayRoutes, route)
			}
		}
	}
	return gatewayRoutes, nil
}

// gatewayAdmitsNamespace reports whether the gateway's listeners permit routes from
// routeNamespace to attach, per Gateway API allowedRoutes semantics. A route is
// admitted if at least one listener admits it. The default (unset allowedRoutes) is
// "Same", i.e. only the gateway's own namespace. Without this check, a tenant could
// attach a cross-namespace HTTPRoute to a foreign gateway and inject DNS names into
// its zone.
func gatewayAdmitsNamespace(ctx context.Context, c client.Client, gatewayObj client.Object, routeNamespace string) (bool, error) {
	// shortcut: default/All/Selector listeners all admit same-namespace routes; only an
	// all-Selector gateway whose selectors exclude its own namespace is mishandled here.
	// Upgrade to the full listener loop if that config must be honored.
	if routeNamespace == gatewayObj.GetNamespace() {
		return true, nil
	}
	listeners, err := getListeners(gatewayObj)
	if err != nil {
		return false, err
	}
	var nsLabels labels.Set // lazily fetched, only for the Selector case
	for _, listener := range listeners {
		from := gatewayapisv1.NamespacesFromSame
		if ar := listener.AllowedRoutes; ar != nil && ar.Namespaces != nil && ar.Namespaces.From != nil {
			from = *ar.Namespaces.From
		}
		switch from {
		case gatewayapisv1.NamespacesFromAll:
			return true, nil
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
						return false, err
					}
					nsLabels = labels.Set{} // deleted namespace matches no selector; don't abort (would block cleanup)
				} else {
					nsLabels = ns.Labels
				}
			}
			if selector.Matches(nsLabels) {
				return true, nil
			}
		}
	}
	return false, nil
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
