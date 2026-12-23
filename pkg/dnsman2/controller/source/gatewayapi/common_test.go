// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package gatewayapi

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	fakediscovery "k8s.io/client-go/discovery/fake"
	"k8s.io/client-go/testing"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	gatewayapisv1 "sigs.k8s.io/gateway-api/apis/v1"
	gatewayapisv1alpha2 "sigs.k8s.io/gateway-api/apis/v1alpha2"
	gatewayapisv1beta1 "sigs.k8s.io/gateway-api/apis/v1beta1"

	dnsmanclient "github.com/gardener/external-dns-management/pkg/dnsman2/client"
	"github.com/gardener/external-dns-management/pkg/dnsman2/controller/source/common"
	"github.com/gardener/external-dns-management/pkg/dnsman2/dns/state"
)

var _ = Describe("Common", func() {
	Describe("#GetGVKV1beta1", func() {
		It("should return correct GVK for Gateway API v1beta1", func() {
			gvk := GetGVKV1beta1()
			Expect(gvk.Group).To(Equal("gateway.networking.k8s.io"))
			Expect(gvk.Version).To(Equal("v1beta1"))
			Expect(gvk.Kind).To(Equal("Gateway"))
		})
	})

	Describe("#GetGVKV1", func() {
		It("should return correct GVK for Gateway API v1", func() {
			gvk := GetGVKV1()
			Expect(gvk.Group).To(Equal("gateway.networking.k8s.io"))
			Expect(gvk.Version).To(Equal("v1"))
			Expect(gvk.Kind).To(Equal("Gateway"))
		})
	})

	Describe("#GetDNSSpecInput", func() {
		var (
			fakeClient client.Client
			reconciler *common.SourceReconciler[client.Object]
		)

		BeforeEach(func() {
			fakeClient = fake.NewClientBuilder().WithScheme(dnsmanclient.ClusterScheme).Build()
			reconciler = &common.SourceReconciler[client.Object]{}

			reconciler.Client = fakeClient
			reconciler.State = state.GetState().GetAnnotationState()
		})

		It("should get the DNS spec input for Gateway v1beta1", func() {
			gateway := &gatewayapisv1beta1.Gateway{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-gateway",
					Namespace: "default",
					Annotations: map[string]string{
						"dns.gardener.cloud/dnsnames": "wikipedia.org",
					},
				},
				Spec: gatewayapisv1beta1.GatewaySpec{
					Listeners: []gatewayapisv1beta1.Listener{
						{Hostname: ptr.To(gatewayapisv1beta1.Hostname("wikipedia.org"))},
					},
				},
				Status: gatewayapisv1beta1.GatewayStatus{
					Addresses: []gatewayapisv1.GatewayStatusAddress{
						{Type: ptr.To(gatewayapisv1beta1.IPAddressType), Value: "1.0.0.1"},
					},
				},
			}
			input, err := GetDNSSpecInput(context.Background(), reconciler, gateway, OptionalResources{})
			Expect(err).ToNot(HaveOccurred())
			Expect(input.Names.ToSlice()).To(Equal([]string{"wikipedia.org"}))
			Expect(input.Targets.ToSlice()).To(Equal([]string{"1.0.0.1"}))
		})

		It("should get the DNS spec input for Gateway v1", func() {
			gateway := &gatewayapisv1.Gateway{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-gateway",
					Namespace: "default",
					Annotations: map[string]string{
						"dns.gardener.cloud/dnsnames": "example.com",
					},
				},
				Spec: gatewayapisv1.GatewaySpec{
					Listeners: []gatewayapisv1.Listener{
						{Hostname: ptr.To(gatewayapisv1.Hostname("example.com"))},
					},
				},
				Status: gatewayapisv1.GatewayStatus{
					Addresses: []gatewayapisv1.GatewayStatusAddress{
						{Type: ptr.To(gatewayapisv1.IPAddressType), Value: "1.1.1.1"},
					},
				},
			}
			input, err := GetDNSSpecInput(context.Background(), reconciler, gateway, OptionalResources{})
			Expect(err).ToNot(HaveOccurred())
			Expect(input.Names.ToSlice()).To(Equal([]string{"example.com"}))
			Expect(input.Targets.ToSlice()).To(Equal([]string{"1.1.1.1"}))
		})
	})

	Describe("#ExtractGatewayKeys", func() {
		var (
			route *gatewayapisv1.HTTPRoute
		)

		BeforeEach(func() {
			route = &gatewayapisv1.HTTPRoute{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-route",
					Namespace: "route-namespace",
				},
				Spec: gatewayapisv1.HTTPRouteSpec{
					CommonRouteSpec: gatewayapisv1.CommonRouteSpec{
						ParentRefs: []gatewayapisv1.ParentReference{
							{Group: ptr.To(gatewayapisv1.Group("gateway.networking.k8s.io")), Kind: ptr.To(gatewayapisv1.Kind("Gateway")), Name: "gateway-with-group-without-namespace"},
							{Group: ptr.To(gatewayapisv1.Group("gateway.networking.k8s.io")), Kind: ptr.To(gatewayapisv1.Kind("Gateway")), Name: "gateway-with-group-and-namespace", Namespace: ptr.To(gatewayapisv1.Namespace("gateway-namespace"))},
							{Group: ptr.To(gatewayapisv1.Group("networking.istio.io")), Kind: ptr.To(gatewayapisv1.Kind("Gateway")), Name: "istio-gateway"},
							{Name: "gateway-with-name-only"},
							{Name: "gateway-with-name-and-namespace", Namespace: ptr.To(gatewayapisv1.Namespace("gateway-namespace"))},
						},
					},
				},
			}
		})

		It("should extract gateway keys for matching group", func() {
			gvk := schema.GroupVersionKind{Group: "gateway.networking.k8s.io", Version: "v1", Kind: "Gateway"}
			gatewayKeys := ExtractGatewayKeys(gvk, route)
			Expect(gatewayKeys).To(Equal([]client.ObjectKey{
				{Name: "gateway-with-group-without-namespace", Namespace: "route-namespace"},
				{Name: "gateway-with-group-and-namespace", Namespace: "gateway-namespace"},
				{Name: "gateway-with-name-only", Namespace: "route-namespace"},
				{Name: "gateway-with-name-and-namespace", Namespace: "gateway-namespace"},
			}))
		})

		It("should extract gateway keys for refs without a group only when group does not match", func() {
			gvk := schema.GroupVersionKind{Group: "my.networking.io", Version: "v1alpha1", Kind: "Gateway"}
			gatewayKeys := ExtractGatewayKeys(gvk, route)
			Expect(gatewayKeys).To(Equal([]client.ObjectKey{
				{Name: "gateway-with-name-only", Namespace: "route-namespace"},
				{Name: "gateway-with-name-and-namespace", Namespace: "gateway-namespace"},
			}))
		})
	})

	Describe("#DetermineAPIVersion", func() {
		var (
			dc *fakediscovery.FakeDiscovery
		)

		BeforeEach(func() {
			dc = &fakediscovery.FakeDiscovery{Fake: &testing.Fake{}}
			dc.Resources = []*metav1.APIResourceList{}
		})

		It("should return nil if there are no matching resources", func() {
			apiVersion, err := DetermineAPIVersion(dc)
			Expect(err).ToNot(HaveOccurred())
			Expect(apiVersion).To(BeNil())
		})

		It("should return nil if no matching kind is present", func() {
			dc.Resources = []*metav1.APIResourceList{
				{
					GroupVersion: "",
					APIResources: []metav1.APIResource{{Kind: "Pod"}, {Kind: "Deployment"}},
				},
			}
			apiVersion, err := DetermineAPIVersion(dc)
			Expect(err).ToNot(HaveOccurred())
			Expect(apiVersion).To(BeNil())
		})

		It("should return nil if Gateway is present but HTTPRoute is missing", func() {
			dc.Resources = []*metav1.APIResourceList{
				{
					GroupVersion: "gateway.networking.k8s.io/v1",
					APIResources: []metav1.APIResource{{Kind: "Gateway"}},
				},
			}
			apiVersion, err := DetermineAPIVersion(dc)
			Expect(err).ToNot(HaveOccurred())
			Expect(apiVersion).To(BeNil())
		})

		It("should return nil if HTTPRoute is present but Gateway is missing", func() {
			dc.Resources = []*metav1.APIResourceList{
				{
					GroupVersion: "gateway.networking.k8s.io/v1",
					APIResources: []metav1.APIResource{{Kind: "HTTPRoute"}},
				},
			}
			apiVersion, err := DetermineAPIVersion(dc)
			Expect(err).ToNot(HaveOccurred())
			Expect(apiVersion).To(BeNil())
		})

		It("should return v1beta1 if both Gateway and HTTPRoute are present in the corresponding API version", func() {
			dc.Resources = []*metav1.APIResourceList{
				{
					GroupVersion: "gateway.networking.k8s.io/v1beta1",
					APIResources: []metav1.APIResource{{Kind: "Gateway"}, {Kind: "HTTPRoute"}},
				},
			}
			apiVersion, err := DetermineAPIVersion(dc)
			Expect(err).ToNot(HaveOccurred())
			Expect(apiVersion).NotTo(BeNil())
			Expect(string(*apiVersion)).To(Equal("v1beta1"))
		})

		It("should return v1 if both Gateway and HTTPRoute are present in the corresponding API version", func() {
			dc.Resources = []*metav1.APIResourceList{
				{
					GroupVersion: "gateway.networking.k8s.io/v1",
					APIResources: []metav1.APIResource{{Kind: "Gateway"}, {Kind: "HTTPRoute"}},
				},
			}
			apiVersion, err := DetermineAPIVersion(dc)
			Expect(err).ToNot(HaveOccurred())
			Expect(apiVersion).NotTo(BeNil())
			Expect(string(*apiVersion)).To(Equal("v1"))
		})
	})

	Describe("#getDNSNames", func() {
		var (
			fakeClient client.Client
			reconciler *common.SourceReconciler[client.Object]
			gateway    *gatewayapisv1.Gateway
		)

		BeforeEach(func() {
			fakeClient = fake.NewClientBuilder().WithScheme(dnsmanclient.ClusterScheme).Build()
			reconciler = &common.SourceReconciler[client.Object]{}
			gateway = &gatewayapisv1.Gateway{
				ObjectMeta: metav1.ObjectMeta{
					Name:        "test-gateway",
					Namespace:   "default",
					Annotations: map[string]string{},
				},
				Spec: gatewayapisv1.GatewaySpec{
					Listeners: []gatewayapisv1.Listener{
						{Hostname: ptr.To(gatewayapisv1.Hostname("example.com"))},
						{Hostname: ptr.To(gatewayapisv1.Hostname("wikipedia.org"))},
					},
				},
			}

			reconciler.Client = fakeClient
		})

		It("should get a single DNS name based on the annotation", func() {
			gateway.Annotations["dns.gardener.cloud/dnsnames"] = "wikipedia.org"
			names, err := getDNSNames(context.Background(), reconciler, gateway, gateway.Annotations, OptionalResources{})
			Expect(err).ToNot(HaveOccurred())
			Expect(names.ToSlice()).To(Equal([]string{"wikipedia.org"}))
		})

		It("should get all DNS names with a wildcard annotation", func() {
			gateway.Annotations["dns.gardener.cloud/dnsnames"] = "*"
			names, err := getDNSNames(context.Background(), reconciler, gateway, gateway.Annotations, OptionalResources{})
			Expect(err).ToNot(HaveOccurred())
			Expect(names.ToSlice()).To(Equal([]string{"example.com", "wikipedia.org"}))
		})

		It("should get all DNS names with a wildcard annotation (alias value 'all')", func() {
			gateway.Annotations["dns.gardener.cloud/dnsnames"] = "all"
			names, err := getDNSNames(context.Background(), reconciler, gateway, gateway.Annotations, OptionalResources{})
			Expect(err).ToNot(HaveOccurred())
			Expect(names.ToSlice()).To(Equal([]string{"example.com", "wikipedia.org"}))
		})

		It("should return an error if an annotated DNS name is not declared by the Gateway's listeners", func() {
			gateway.Annotations["dns.gardener.cloud/dnsnames"] = "notlistened.to"
			_, err := getDNSNames(context.Background(), reconciler, gateway, gateway.Annotations, OptionalResources{})
			Expect(err).To(MatchError("annotated dns names notlistened.to not declared by gateway.spec.listeners[].hostname"))
		})

		It("should get DNS names for Gateway v1beta1", func() {
			gatewayv1beta1 := &gatewayapisv1beta1.Gateway{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-gateway",
					Namespace: "default",
					Annotations: map[string]string{
						"dns.gardener.cloud/dnsnames": "example.com,wikipedia.org",
					},
				},
				Spec: gatewayapisv1beta1.GatewaySpec{
					Listeners: []gatewayapisv1beta1.Listener{
						{Hostname: ptr.To(gatewayapisv1beta1.Hostname("example.com"))},
						{Hostname: ptr.To(gatewayapisv1beta1.Hostname("wikipedia.org"))},
					},
				},
			}
			names, err := getDNSNames(context.Background(), reconciler, gatewayv1beta1, gatewayv1beta1.Annotations, OptionalResources{})
			Expect(err).ToNot(HaveOccurred())
			Expect(names.ToSlice()).To(Equal([]string{"example.com", "wikipedia.org"}))
		})
	})

	Describe("#extractHosts", func() {
		var (
			fakeClient client.Client
		)

		BeforeEach(func() {
			fakeClient = fake.NewClientBuilder().WithScheme(dnsmanclient.ClusterScheme).Build()
			routev1beta1 := &gatewayapisv1beta1.HTTPRoute{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-route-v1beta1",
					Namespace: "default",
				},
				Spec: gatewayapisv1beta1.HTTPRouteSpec{
					Hostnames: []gatewayapisv1beta1.Hostname{
						"foo.gardener.cloud",
						"example.com",
					},
					CommonRouteSpec: gatewayapisv1beta1.CommonRouteSpec{
						ParentRefs: []gatewayapisv1beta1.ParentReference{
							{Name: "gateway-v1beta1-with-route"},
						},
					},
				},
			}
			routev1 := &gatewayapisv1.HTTPRoute{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-route-v1",
					Namespace: "default",
				},
				Spec: gatewayapisv1.HTTPRouteSpec{
					Hostnames: []gatewayapisv1.Hostname{
						"foo.wikipedia.org",
						"baz.bar.example.com", // not within any listener hostname
						"gardener.cloud",      // not within any listener hostname
						"a.b.baz.example.com",
					},
					CommonRouteSpec: gatewayapisv1.CommonRouteSpec{
						ParentRefs: []gatewayapisv1.ParentReference{
							{Name: "gateway-v1-with-route"},
						},
					},
				},
			}
			Expect(fakeClient.Create(context.Background(), routev1beta1)).To(Succeed())
			Expect(fakeClient.Create(context.Background(), routev1)).To(Succeed())
		})

		It("should extract the hosts based on Gateway v1beta1 listeners", func() {
			gateway := &gatewayapisv1beta1.Gateway{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "gateway-v1beta1-not-referenced-by-routes",
					Namespace: "default",
				},
				Spec: gatewayapisv1beta1.GatewaySpec{
					Listeners: []gatewayapisv1beta1.Listener{
						{Hostname: ptr.To(gatewayapisv1beta1.Hostname("wikipedia.org"))},
						{Hostname: ptr.To(gatewayapisv1beta1.Hostname("example.com"))},
					},
				},
			}
			hosts, err := extractHosts(context.Background(), fakeClient, gateway, OptionalResources{})
			Expect(err).ToNot(HaveOccurred())
			Expect(hosts).To(Equal([]string{"wikipedia.org", "example.com"}))
		})

		It("should extract the hosts based on Gateway v1 listeners", func() {
			gateway := &gatewayapisv1.Gateway{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "gateway-v1-not-referenced-by-routes",
					Namespace: "default",
				},
				Spec: gatewayapisv1.GatewaySpec{
					Listeners: []gatewayapisv1.Listener{
						{Hostname: ptr.To(gatewayapisv1.Hostname("wikipedia.org"))},
						{Hostname: ptr.To(gatewayapisv1.Hostname("example.com"))},
					},
				},
			}
			hosts, err := extractHosts(context.Background(), fakeClient, gateway, OptionalResources{})
			Expect(err).ToNot(HaveOccurred())
			Expect(hosts).To(Equal([]string{"wikipedia.org", "example.com"}))
		})

		It("should extract additional hosts from HTTPRoutes that reference the Gateway v1beta1", func() {
			gateway := &gatewayapisv1beta1.Gateway{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "gateway-v1beta1-with-route",
					Namespace: "default",
				},
				Spec: gatewayapisv1beta1.GatewaySpec{
					Listeners: []gatewayapisv1beta1.Listener{
						{Hostname: ptr.To(gatewayapisv1beta1.Hostname("wikipedia.org"))},
						{Hostname: ptr.To(gatewayapisv1beta1.Hostname("*.gardener.cloud"))},
						{Hostname: ptr.To(gatewayapisv1beta1.Hostname("example.com"))},
					},
				},
			}
			hosts, err := extractHosts(context.Background(), fakeClient, gateway, OptionalResources{})
			Expect(err).ToNot(HaveOccurred())
			Expect(hosts).To(Equal([]string{"wikipedia.org", "*.gardener.cloud", "example.com"}))
		})

		It("should extract additional hosts from HTTPRoutes that reference the Gateway v1", func() {
			gateway := &gatewayapisv1.Gateway{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "gateway-v1-with-route",
					Namespace: "default",
				},
				Spec: gatewayapisv1.GatewaySpec{
					Listeners: []gatewayapisv1.Listener{
						{Hostname: ptr.To(gatewayapisv1.Hostname("*.wikipedia.org"))},
						{Hostname: ptr.To(gatewayapisv1.Hostname("*.baz.example.com"))},
					},
				},
			}
			hosts, err := extractHosts(context.Background(), fakeClient, gateway, OptionalResources{})
			Expect(err).ToNot(HaveOccurred())
			Expect(hosts).To(Equal([]string{"*.wikipedia.org", "*.baz.example.com", "a.b.baz.example.com"}))
		})
	})

	Describe("#getListeners", func() {
		It("should reject unknown gateway types", func() {
			_, err := getListeners(&v1.Pod{})
			Expect(err).To(MatchError("unknown gateway object: *v1.Pod"))
		})

		It("should return listeners from Gateway API v1beta1", func() {
			expected := []gatewayapisv1.Listener{
				{Name: "test-listener"},
			}
			gateway := &gatewayapisv1beta1.Gateway{
				Spec: gatewayapisv1beta1.GatewaySpec{
					Listeners: expected,
				},
			}
			actual, err := getListeners(gateway)
			Expect(err).ToNot(HaveOccurred())
			Expect(actual).To(Equal(expected))
		})

		It("should return listeners from Gateway API v1", func() {
			expected := []gatewayapisv1.Listener{
				{Name: "test-listener"},
			}
			gateway := &gatewayapisv1.Gateway{
				Spec: gatewayapisv1.GatewaySpec{
					Listeners: expected,
				},
			}
			actual, err := getListeners(gateway)
			Expect(err).ToNot(HaveOccurred())
			Expect(actual).To(Equal(expected))
		})
	})

	Describe("#listAttached", func() {
		var (
			fakeClient client.Client
		)

		BeforeEach(func() {
			fakeClient = fake.NewClientBuilder().WithScheme(dnsmanclient.ClusterScheme).Build()

			createRouteV1beta1 := func(routeName, gatewayName string) *gatewayapisv1beta1.HTTPRoute {
				return &gatewayapisv1beta1.HTTPRoute{
					ObjectMeta: metav1.ObjectMeta{
						Name:      routeName,
						Namespace: "default",
					},
					Spec: gatewayapisv1beta1.HTTPRouteSpec{
						CommonRouteSpec: gatewayapisv1beta1.CommonRouteSpec{
							ParentRefs: []gatewayapisv1beta1.ParentReference{
								{Name: gatewayapisv1beta1.ObjectName(gatewayName)},
							},
						},
					},
				}
			}

			createRouteV1 := func(routeName, gatewayName string) *gatewayapisv1.HTTPRoute {
				return &gatewayapisv1.HTTPRoute{
					ObjectMeta: metav1.ObjectMeta{
						Name:      routeName,
						Namespace: "default",
					},
					Spec: gatewayapisv1.HTTPRouteSpec{
						CommonRouteSpec: gatewayapisv1.CommonRouteSpec{
							ParentRefs: []gatewayapisv1.ParentReference{
								{Name: gatewayapisv1.ObjectName(gatewayName)},
							},
						},
					},
				}
			}

			Expect(fakeClient.Create(context.Background(), createRouteV1beta1("test-route-v1beta1-gateway-0", "gateway-0"))).To(Succeed())
			Expect(fakeClient.Create(context.Background(), createRouteV1beta1("test-route-v1beta1-gateway-1", "gateway-1"))).To(Succeed())
			Expect(fakeClient.Create(context.Background(), createRouteV1("test-route-v1-gateway-0", "gateway-0"))).To(Succeed())
			// the gateway namespace matches the Selector listeners used below, so same-namespace routes are admitted
			Expect(fakeClient.Create(context.Background(), &v1.Namespace{
				ObjectMeta: metav1.ObjectMeta{Name: "default", Labels: map[string]string{"team": "trusted"}},
			})).To(Succeed())
			Expect(fakeClient.Create(context.Background(), createRouteV1("test-route-v1-gateway-1", "gateway-1"))).To(Succeed())
		})

		It("should list HTTPRoutes for Gateway v1alpha1", func() {
			gateway := &gatewayapisv1beta1.Gateway{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "gateway-1",
					Namespace: "default",
				},
				Spec: gatewayapisv1beta1.GatewaySpec{Listeners: []gatewayapisv1beta1.Listener{{Name: "http"}}},
			}
			routes, err := listAttached(context.Background(), fakeClient, gateway, OptionalResources{})
			Expect(err).ToNot(HaveOccurred())
			Expect(routes).To(HaveLen(1))
			Expect(routes[0].obj.GetName()).To(Equal("test-route-v1beta1-gateway-1"))
		})

		It("should list HTTPRoutes for Gateway v1", func() {
			gateway := &gatewayapisv1.Gateway{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "gateway-0",
					Namespace: "default",
				},
				Spec: gatewayapisv1.GatewaySpec{Listeners: []gatewayapisv1.Listener{{Name: "http"}}},
			}
			routes, err := listAttached(context.Background(), fakeClient, gateway, OptionalResources{})
			Expect(err).ToNot(HaveOccurred())
			Expect(routes).To(HaveLen(1))
			Expect(routes[0].obj.GetName()).To(Equal("test-route-v1-gateway-0"))
		})

		It("should return an empty list if no HTTPRoute references the Gateway", func() {
			gateway := &gatewayapisv1.Gateway{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "non-referenced-gateway",
					Namespace: "default",
				},
			}
			routes, err := listAttached(context.Background(), fakeClient, gateway, OptionalResources{})
			Expect(err).ToNot(HaveOccurred())
			Expect(routes).To(BeEmpty())
		})

		It("should drop a cross-namespace HTTPRoute when the Gateway does not opt in (allowedRoutes default Same)", func() {
			foreignRoute := &gatewayapisv1.HTTPRoute{
				ObjectMeta: metav1.ObjectMeta{Name: "foreign-route", Namespace: "attacker"},
				Spec: gatewayapisv1.HTTPRouteSpec{
					CommonRouteSpec: gatewayapisv1.CommonRouteSpec{
						ParentRefs: []gatewayapisv1.ParentReference{
							{Name: "gateway-0", Namespace: ptr.To(gatewayapisv1.Namespace("default"))},
						},
					},
				},
			}
			Expect(fakeClient.Create(context.Background(), foreignRoute)).To(Succeed())

			gateway := &gatewayapisv1.Gateway{
				ObjectMeta: metav1.ObjectMeta{Name: "gateway-0", Namespace: "default"},
				Spec:       gatewayapisv1.GatewaySpec{Listeners: []gatewayapisv1.Listener{{Name: "http"}}},
			}
			routes, err := listAttached(context.Background(), fakeClient, gateway, OptionalResources{})
			Expect(err).ToNot(HaveOccurred())
			Expect(routes).To(HaveLen(1)) // only the same-namespace test-route-v1-gateway-0
			Expect(routes[0].obj.GetName()).To(Equal("test-route-v1-gateway-0"))
		})

		It("should admit a cross-namespace HTTPRoute when a listener allows namespaces From=All", func() {
			foreignRoute := &gatewayapisv1.HTTPRoute{
				ObjectMeta: metav1.ObjectMeta{Name: "foreign-route", Namespace: "attacker"},
				Spec: gatewayapisv1.HTTPRouteSpec{
					CommonRouteSpec: gatewayapisv1.CommonRouteSpec{
						ParentRefs: []gatewayapisv1.ParentReference{
							{Name: "gateway-0", Namespace: ptr.To(gatewayapisv1.Namespace("default"))},
						},
					},
				},
			}
			Expect(fakeClient.Create(context.Background(), foreignRoute)).To(Succeed())

			gateway := &gatewayapisv1.Gateway{
				ObjectMeta: metav1.ObjectMeta{Name: "gateway-0", Namespace: "default"},
				Spec: gatewayapisv1.GatewaySpec{
					Listeners: []gatewayapisv1.Listener{
						{AllowedRoutes: &gatewayapisv1.AllowedRoutes{
							Namespaces: &gatewayapisv1.RouteNamespaces{From: ptr.To(gatewayapisv1.NamespacesFromAll)},
						}},
					},
				},
			}
			routes, err := listAttached(context.Background(), fakeClient, gateway, OptionalResources{})
			Expect(err).ToNot(HaveOccurred())
			Expect(routes).To(HaveLen(2))
		})

		DescribeTable("should honor a listener allowedRoutes namespace Selector for cross-namespace HTTPRoutes",
			func(routeNamespaceLabels map[string]string, expectAdmitted bool) {
				Expect(fakeClient.Create(context.Background(), &v1.Namespace{
					ObjectMeta: metav1.ObjectMeta{Name: "tenant", Labels: routeNamespaceLabels},
				})).To(Succeed())
				foreignRoute := &gatewayapisv1.HTTPRoute{
					ObjectMeta: metav1.ObjectMeta{Name: "foreign-route", Namespace: "tenant"},
					Spec: gatewayapisv1.HTTPRouteSpec{
						CommonRouteSpec: gatewayapisv1.CommonRouteSpec{
							ParentRefs: []gatewayapisv1.ParentReference{
								{Name: "gateway-0", Namespace: ptr.To(gatewayapisv1.Namespace("default"))},
							},
						},
					},
				}
				Expect(fakeClient.Create(context.Background(), foreignRoute)).To(Succeed())

				gateway := &gatewayapisv1.Gateway{
					ObjectMeta: metav1.ObjectMeta{Name: "gateway-0", Namespace: "default"},
					Spec: gatewayapisv1.GatewaySpec{
						Listeners: []gatewayapisv1.Listener{
							{AllowedRoutes: &gatewayapisv1.AllowedRoutes{
								Namespaces: &gatewayapisv1.RouteNamespaces{
									From:     ptr.To(gatewayapisv1.NamespacesFromSelector),
									Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"team": "trusted"}},
								},
							}},
						},
					},
				}
				routes, err := listAttached(context.Background(), fakeClient, gateway, OptionalResources{})
				Expect(err).ToNot(HaveOccurred())
				if expectAdmitted {
					Expect(routes).To(HaveLen(2)) // foreign-route + same-namespace test-route-v1-gateway-0
				} else {
					Expect(routes).To(HaveLen(1))
					Expect(routes[0].obj.GetName()).To(Equal("test-route-v1-gateway-0"))
				}
			},
			Entry("admits when the route namespace matches the selector", map[string]string{"team": "trusted"}, true),
			Entry("drops when the route namespace does not match the selector", map[string]string{"team": "other"}, false),
		)

		It("should drop a cross-namespace HTTPRoute whose namespace was deleted, so cleanup can proceed", func() {
			// No Namespace object for "tenant" is created: the Selector lookup gets NotFound,
			// which must not abort listing (that would block cleanup of orphaned DNS entries).
			foreignRoute := &gatewayapisv1.HTTPRoute{
				ObjectMeta: metav1.ObjectMeta{Name: "foreign-route", Namespace: "tenant"},
				Spec: gatewayapisv1.HTTPRouteSpec{
					CommonRouteSpec: gatewayapisv1.CommonRouteSpec{
						ParentRefs: []gatewayapisv1.ParentReference{
							{Name: "gateway-0", Namespace: ptr.To(gatewayapisv1.Namespace("default"))},
						},
					},
				},
			}
			Expect(fakeClient.Create(context.Background(), foreignRoute)).To(Succeed())

			gateway := &gatewayapisv1.Gateway{
				ObjectMeta: metav1.ObjectMeta{Name: "gateway-0", Namespace: "default"},
				Spec: gatewayapisv1.GatewaySpec{
					Listeners: []gatewayapisv1.Listener{
						{AllowedRoutes: &gatewayapisv1.AllowedRoutes{
							Namespaces: &gatewayapisv1.RouteNamespaces{
								From:     ptr.To(gatewayapisv1.NamespacesFromSelector),
								Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"team": "trusted"}},
							},
						}},
					},
				},
			}
			routes, err := listAttached(context.Background(), fakeClient, gateway, OptionalResources{})
			Expect(err).ToNot(HaveOccurred())
			Expect(routes).To(HaveLen(1)) // only the same-namespace test-route-v1-gateway-0
			Expect(routes[0].obj.GetName()).To(Equal("test-route-v1-gateway-0"))
		})

		DescribeTable("should evaluate a listener Selector for same-namespace HTTPRoutes too",
			func(from gatewayapisv1.FromNamespaces, selectorLabels map[string]string, expectAdmitted bool) {
				ar := &gatewayapisv1.AllowedRoutes{Namespaces: &gatewayapisv1.RouteNamespaces{From: ptr.To(from)}}
				if selectorLabels != nil {
					ar.Namespaces.Selector = &metav1.LabelSelector{MatchLabels: selectorLabels}
				}
				gateway := &gatewayapisv1.Gateway{
					ObjectMeta: metav1.ObjectMeta{Name: "gateway-0", Namespace: "default"},
					Spec:       gatewayapisv1.GatewaySpec{Listeners: []gatewayapisv1.Listener{{Name: "http", AllowedRoutes: ar}}},
				}
				routes, err := listAttached(context.Background(), fakeClient, gateway, OptionalResources{})
				Expect(err).ToNot(HaveOccurred())
				if expectAdmitted {
					Expect(routes).To(HaveLen(1))
				} else {
					Expect(routes).To(BeEmpty())
				}
			},
			Entry("drops when the selector excludes the gateway namespace", gatewayapisv1.NamespacesFromSelector, map[string]string{"team": "other"}, false),
			Entry("admits when the selector matches the gateway namespace", gatewayapisv1.NamespacesFromSelector, map[string]string{"team": "trusted"}, true),
			Entry("admits with From=Same", gatewayapisv1.NamespacesFromSame, nil, true),
			Entry("admits with From=All", gatewayapisv1.NamespacesFromAll, nil, true),
		)

		DescribeTable("should drop a cross-namespace HTTPRoute whose namespace was deleted, even for selectors matching empty labels",
			func(selector *metav1.LabelSelector) {
				// no Namespace object for "tenant" exists
				foreignRoute := &gatewayapisv1.HTTPRoute{
					ObjectMeta: metav1.ObjectMeta{Name: "foreign-route", Namespace: "tenant"},
					Spec: gatewayapisv1.HTTPRouteSpec{
						CommonRouteSpec: gatewayapisv1.CommonRouteSpec{
							ParentRefs: []gatewayapisv1.ParentReference{
								{Name: "gateway-0", Namespace: ptr.To(gatewayapisv1.Namespace("default"))},
							},
						},
					},
				}
				Expect(fakeClient.Create(context.Background(), foreignRoute)).To(Succeed())

				gateway := &gatewayapisv1.Gateway{
					ObjectMeta: metav1.ObjectMeta{Name: "gateway-0", Namespace: "default"},
					Spec: gatewayapisv1.GatewaySpec{
						Listeners: []gatewayapisv1.Listener{
							{AllowedRoutes: &gatewayapisv1.AllowedRoutes{
								Namespaces: &gatewayapisv1.RouteNamespaces{
									From:     ptr.To(gatewayapisv1.NamespacesFromSelector),
									Selector: selector,
								},
							}},
						},
					},
				}
				routes, err := listAttached(context.Background(), fakeClient, gateway, OptionalResources{})
				Expect(err).ToNot(HaveOccurred())
				Expect(routes).To(HaveLen(1)) // only the same-namespace test-route-v1-gateway-0
				Expect(routes[0].obj.GetName()).To(Equal("test-route-v1-gateway-0"))
			},
			Entry("empty selector", &metav1.LabelSelector{}),
			Entry("DoesNotExist requirement", &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{
				{Key: "absent", Operator: metav1.LabelSelectorOpDoesNotExist},
			}}),
		)

		It("should admit a cross-namespace HTTPRoute from an existing namespace without labels via an empty selector", func() {
			Expect(fakeClient.Create(context.Background(), &v1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "tenant"}})).To(Succeed())
			foreignRoute := &gatewayapisv1.HTTPRoute{
				ObjectMeta: metav1.ObjectMeta{Name: "foreign-route", Namespace: "tenant"},
				Spec: gatewayapisv1.HTTPRouteSpec{
					CommonRouteSpec: gatewayapisv1.CommonRouteSpec{
						ParentRefs: []gatewayapisv1.ParentReference{
							{Name: "gateway-0", Namespace: ptr.To(gatewayapisv1.Namespace("default"))},
						},
					},
				},
			}
			Expect(fakeClient.Create(context.Background(), foreignRoute)).To(Succeed())

			gateway := &gatewayapisv1.Gateway{
				ObjectMeta: metav1.ObjectMeta{Name: "gateway-0", Namespace: "default"},
				Spec: gatewayapisv1.GatewaySpec{
					Listeners: []gatewayapisv1.Listener{
						{AllowedRoutes: &gatewayapisv1.AllowedRoutes{
							Namespaces: &gatewayapisv1.RouteNamespaces{
								From:     ptr.To(gatewayapisv1.NamespacesFromSelector),
								Selector: &metav1.LabelSelector{},
							},
						}},
					},
				},
			}
			routes, err := listAttached(context.Background(), fakeClient, gateway, OptionalResources{})
			Expect(err).ToNot(HaveOccurred())
			Expect(routes).To(HaveLen(2))
		})

		It("should skip a listener with an invalid Selector instead of aborting, so cleanup can proceed", func() {
			Expect(fakeClient.Create(context.Background(), &v1.Namespace{
				ObjectMeta: metav1.ObjectMeta{Name: "tenant", Labels: map[string]string{"team": "trusted"}},
			})).To(Succeed())
			foreignRoute := &gatewayapisv1.HTTPRoute{
				ObjectMeta: metav1.ObjectMeta{Name: "foreign-route", Namespace: "tenant"},
				Spec: gatewayapisv1.HTTPRouteSpec{
					CommonRouteSpec: gatewayapisv1.CommonRouteSpec{
						ParentRefs: []gatewayapisv1.ParentReference{
							{Name: "gateway-0", Namespace: ptr.To(gatewayapisv1.Namespace("default"))},
						},
					},
				},
			}
			Expect(fakeClient.Create(context.Background(), foreignRoute)).To(Succeed())

			gateway := &gatewayapisv1.Gateway{
				ObjectMeta: metav1.ObjectMeta{Name: "gateway-0", Namespace: "default"},
				Spec: gatewayapisv1.GatewaySpec{
					Listeners: []gatewayapisv1.Listener{
						{AllowedRoutes: &gatewayapisv1.AllowedRoutes{
							Namespaces: &gatewayapisv1.RouteNamespaces{
								From: ptr.To(gatewayapisv1.NamespacesFromSelector),
								Selector: &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{
									{Key: "team", Operator: "Bogus"},
								}},
							},
						}},
						{AllowedRoutes: &gatewayapisv1.AllowedRoutes{
							Namespaces: &gatewayapisv1.RouteNamespaces{
								From:     ptr.To(gatewayapisv1.NamespacesFromSelector),
								Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"team": "trusted"}},
							},
						}},
					},
				},
			}
			routes, err := listAttached(context.Background(), fakeClient, gateway, OptionalResources{})
			Expect(err).ToNot(HaveOccurred())
			Expect(routes).To(HaveLen(2)) // foreign-route admitted by the valid listener + test-route-v1-gateway-0
		})

		DescribeTable("should honor listener allowedRoutes kinds and hostnames",
			func(routeNamespace string, hostnames []gatewayapisv1.Hostname, listeners []gatewayapisv1.Listener, expectedHostnames []gatewayapisv1.Hostname) {
				route := &gatewayapisv1.HTTPRoute{
					ObjectMeta: metav1.ObjectMeta{Name: "kind-route", Namespace: routeNamespace},
					Spec: gatewayapisv1.HTTPRouteSpec{
						CommonRouteSpec: gatewayapisv1.CommonRouteSpec{ParentRefs: []gatewayapisv1.ParentReference{
							{Name: "gateway-2", Namespace: ptr.To(gatewayapisv1.Namespace("default"))},
						}},
						Hostnames: hostnames,
					},
				}
				Expect(fakeClient.Create(context.Background(), route)).To(Succeed())

				gateway := &gatewayapisv1.Gateway{
					ObjectMeta: metav1.ObjectMeta{Name: "gateway-2", Namespace: "default"},
					Spec:       gatewayapisv1.GatewaySpec{Listeners: listeners},
				}
				routes, err := listAttached(context.Background(), fakeClient, gateway, OptionalResources{})
				Expect(err).ToNot(HaveOccurred())
				if expectedHostnames == nil {
					Expect(routes).To(BeEmpty())
				} else {
					Expect(routes).To(HaveLen(1))
					Expect(routes[0].hostnames).To(ConsistOf(expectedHostnames))
				}
			},
			Entry("drops a route on a listener whose kinds exclude HTTPRoute", "default",
				[]gatewayapisv1.Hostname{"a.example.com"},
				[]gatewayapisv1.Listener{{Name: "grpc", AllowedRoutes: &gatewayapisv1.AllowedRoutes{Kinds: []gatewayapisv1.RouteGroupKind{{Kind: "GRPCRoute"}}}}},
				nil),
			Entry("admits a route on a listener whose kinds include HTTPRoute", "default",
				[]gatewayapisv1.Hostname{"a.example.com"},
				[]gatewayapisv1.Listener{{Name: "http", AllowedRoutes: &gatewayapisv1.AllowedRoutes{Kinds: []gatewayapisv1.RouteGroupKind{
					{Kind: "GRPCRoute"}, {Group: ptr.To(gatewayapisv1.Group(gatewayapisv1.GroupName)), Kind: "HTTPRoute"},
				}}}},
				[]gatewayapisv1.Hostname{"a.example.com"}),
			Entry("drops a route on a TLS listener with default kinds", "default",
				[]gatewayapisv1.Hostname{"a.example.com"},
				[]gatewayapisv1.Listener{{Name: "tls", Protocol: gatewayapisv1.TLSProtocolType}},
				nil),
			Entry("drops a foreign route admitted only by a namespace-open listener whose kinds exclude HTTPRoute", "attacker",
				[]gatewayapisv1.Hostname{"a.example.com"},
				[]gatewayapisv1.Listener{
					{Name: "internal"},
					{Name: "grpc", AllowedRoutes: &gatewayapisv1.AllowedRoutes{
						Namespaces: &gatewayapisv1.RouteNamespaces{From: ptr.To(gatewayapisv1.NamespacesFromAll)},
						Kinds:      []gatewayapisv1.RouteGroupKind{{Kind: "GRPCRoute"}},
					}},
				},
				nil),
			Entry("keeps only route hostnames within a listener hostname, including wildcards and deeper subdomains", "default",
				[]gatewayapisv1.Hostname{"a.example.com", "a.b.example.com", "*.sub.example.com", "example.com", "*.com", "a.example.org"},
				[]gatewayapisv1.Listener{{Name: "http", Hostname: ptr.To(gatewayapisv1.Hostname("*.example.com"))}},
				[]gatewayapisv1.Hostname{"a.example.com", "a.b.example.com", "*.sub.example.com"}),
			Entry("keeps all route hostnames on a listener without hostname", "default",
				[]gatewayapisv1.Hostname{"a.example.com", "a.example.org"},
				[]gatewayapisv1.Listener{{Name: "http"}},
				[]gatewayapisv1.Hostname{"a.example.com", "a.example.org"}),
			Entry("drops a route none of whose hostnames is within a listener hostname", "default",
				[]gatewayapisv1.Hostname{"a.example.org"},
				[]gatewayapisv1.Listener{{Name: "http", Hostname: ptr.To(gatewayapisv1.Hostname("*.example.com"))}},
				nil),
			Entry("keeps a route without hostnames (it inherits the listener hostname)", "default",
				nil,
				[]gatewayapisv1.Listener{{Name: "http", Hostname: ptr.To(gatewayapisv1.Hostname("*.example.com"))}},
				[]gatewayapisv1.Hostname{}),
			Entry("restricts a foreign route's hostnames to the listener that admits it", "attacker",
				[]gatewayapisv1.Hostname{"evil.internal.example.com", "app.apps.example.com"},
				[]gatewayapisv1.Listener{
					{Name: "internal", Hostname: ptr.To(gatewayapisv1.Hostname("*.internal.example.com"))},
					{Name: "shared", Hostname: ptr.To(gatewayapisv1.Hostname("*.apps.example.com")), AllowedRoutes: &gatewayapisv1.AllowedRoutes{
						Namespaces: &gatewayapisv1.RouteNamespaces{From: ptr.To(gatewayapisv1.NamespacesFromAll)},
					}},
				},
				[]gatewayapisv1.Hostname{"app.apps.example.com"}),
		)

		DescribeTable("should only consider the listeners targeted by parentRef sectionName/port",
			func(routeNamespace string, parentRefs []gatewayapisv1.ParentReference, expectAdmitted bool) {
				route := &gatewayapisv1.HTTPRoute{
					ObjectMeta: metav1.ObjectMeta{Name: "section-route", Namespace: routeNamespace},
					Spec: gatewayapisv1.HTTPRouteSpec{
						CommonRouteSpec: gatewayapisv1.CommonRouteSpec{ParentRefs: parentRefs},
					},
				}
				Expect(fakeClient.Create(context.Background(), route)).To(Succeed())

				// "internal" only admits same-namespace routes, "shared" admits all namespaces
				gateway := &gatewayapisv1.Gateway{
					ObjectMeta: metav1.ObjectMeta{Name: "gateway-0", Namespace: "default"},
					Spec: gatewayapisv1.GatewaySpec{
						Listeners: []gatewayapisv1.Listener{
							{Name: "internal", Port: 8080},
							{Name: "shared", Port: 443, AllowedRoutes: &gatewayapisv1.AllowedRoutes{
								Namespaces: &gatewayapisv1.RouteNamespaces{From: ptr.To(gatewayapisv1.NamespacesFromAll)},
							}},
						},
					},
				}
				routes, err := listAttached(context.Background(), fakeClient, gateway, OptionalResources{})
				Expect(err).ToNot(HaveOccurred())
				names := []string{}
				for _, r := range routes {
					names = append(names, r.obj.GetName())
				}
				if expectAdmitted {
					Expect(names).To(ConsistOf("test-route-v1-gateway-0", "section-route"))
				} else {
					Expect(names).To(ConsistOf("test-route-v1-gateway-0"))
				}
			},
			Entry("drops a foreign route targeting the Same-only listener by sectionName", "attacker",
				[]gatewayapisv1.ParentReference{{Name: "gateway-0", Namespace: ptr.To(gatewayapisv1.Namespace("default")), SectionName: ptr.To(gatewayapisv1.SectionName("internal"))}}, false),
			Entry("drops a foreign route targeting the Same-only listener by port", "attacker",
				[]gatewayapisv1.ParentReference{{Name: "gateway-0", Namespace: ptr.To(gatewayapisv1.Namespace("default")), Port: ptr.To(gatewayapisv1.PortNumber(8080))}}, false),
			Entry("admits a foreign route targeting the All listener by sectionName", "attacker",
				[]gatewayapisv1.ParentReference{{Name: "gateway-0", Namespace: ptr.To(gatewayapisv1.Namespace("default")), SectionName: ptr.To(gatewayapisv1.SectionName("shared"))}}, true),
			Entry("drops a foreign route whose sectionName and port select different listeners", "attacker",
				[]gatewayapisv1.ParentReference{{Name: "gateway-0", Namespace: ptr.To(gatewayapisv1.Namespace("default")), SectionName: ptr.To(gatewayapisv1.SectionName("internal")), Port: ptr.To(gatewayapisv1.PortNumber(443))}}, false),
			Entry("admits a foreign route if any of its parentRefs targets an admitting listener", "attacker",
				[]gatewayapisv1.ParentReference{
					{Name: "gateway-0", Namespace: ptr.To(gatewayapisv1.Namespace("default")), SectionName: ptr.To(gatewayapisv1.SectionName("internal"))},
					{Name: "gateway-0", Namespace: ptr.To(gatewayapisv1.Namespace("default")), SectionName: ptr.To(gatewayapisv1.SectionName("shared"))},
				}, true),
			Entry("drops a same-namespace route whose sectionName matches no listener", "default",
				[]gatewayapisv1.ParentReference{{Name: "gateway-0", SectionName: ptr.To(gatewayapisv1.SectionName("missing"))}}, false),
			Entry("admits a same-namespace route targeting the Same-only listener", "default",
				[]gatewayapisv1.ParentReference{{Name: "gateway-0", SectionName: ptr.To(gatewayapisv1.SectionName("internal"))}}, true),
		)
	})

	Describe("#listCandidates", func() {
		var (
			fakeClient client.Client
		)

		BeforeEach(func() {
			fakeClient = fake.NewClientBuilder().WithScheme(dnsmanclient.ClusterScheme).Build()
			routev1beta1 := &gatewayapisv1beta1.HTTPRoute{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-route-v1beta1",
					Namespace: "default",
				},
			}
			routev1 := &gatewayapisv1.HTTPRoute{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-route-v1",
					Namespace: "default",
				},
			}

			Expect(fakeClient.Create(context.Background(), routev1beta1)).To(Succeed())
			Expect(fakeClient.Create(context.Background(), routev1)).To(Succeed())
		})

		It("should reject unknown gateway types", func() {
			_, err := listCandidates(context.Background(), fakeClient, &v1.Pod{}, OptionalResources{})
			Expect(err).To(MatchError("unknown gateway object: *v1.Pod"))
		})

		It("should list HTTPRoutes for Gateway API v1beta1", func() {
			gateway := &gatewayapisv1beta1.Gateway{}
			routes, err := listCandidates(context.Background(), fakeClient, gateway, OptionalResources{})
			Expect(err).NotTo(HaveOccurred())
			Expect(routes).To(HaveLen(1))
			Expect(routes[0].GetName()).To(Equal("test-route-v1beta1"))
		})

		It("should list HTTPRoutes for Gateway API v1", func() {
			gateway := &gatewayapisv1.Gateway{}
			routes, err := listCandidates(context.Background(), fakeClient, gateway, OptionalResources{})
			Expect(err).NotTo(HaveOccurred())
			Expect(routes).To(HaveLen(1))
			Expect(routes[0].GetName()).To(Equal("test-route-v1"))
		})
	})

	Describe("#getTargets", func() {
		It("should return IP targets", func() {
			gateway := &gatewayapisv1.Gateway{
				Status: gatewayapisv1.GatewayStatus{
					Addresses: []gatewayapisv1.GatewayStatusAddress{
						{
							Type:  ptr.To(gatewayapisv1.IPAddressType),
							Value: "1.1.1.1",
						},
					},
				},
			}
			targets, err := getTargets(gateway)
			Expect(err).ToNot(HaveOccurred())
			Expect(targets.ToSlice()).To(Equal([]string{"1.1.1.1"}))
		})

		It("should return hostname targets", func() {
			gateway := &gatewayapisv1.Gateway{
				Status: gatewayapisv1.GatewayStatus{
					Addresses: []gatewayapisv1.GatewayStatusAddress{
						{
							Type:  ptr.To(gatewayapisv1.HostnameAddressType),
							Value: "wikipedia.org",
						},
					},
				},
			}
			targets, err := getTargets(gateway)
			Expect(err).ToNot(HaveOccurred())
			Expect(targets.ToSlice()).To(Equal([]string{"wikipedia.org"}))
		})

		It("should prefer IP over hostname targets", func() {
			gateway := &gatewayapisv1.Gateway{
				Status: gatewayapisv1.GatewayStatus{
					Addresses: []gatewayapisv1.GatewayStatusAddress{
						{
							Type:  ptr.To(gatewayapisv1.IPAddressType),
							Value: "1.1.1.1",
						},
						{
							Type:  ptr.To(gatewayapisv1.HostnameAddressType),
							Value: "wikipedia.org",
						},
					},
				},
			}
			targets, err := getTargets(gateway)
			Expect(err).ToNot(HaveOccurred())
			Expect(targets.ToSlice()).To(Equal([]string{"1.1.1.1"}))
		})

		It("should return targets from Gateway API v1beta1", func() {
			gateway := &gatewayapisv1beta1.Gateway{
				Status: gatewayapisv1beta1.GatewayStatus{
					Addresses: []gatewayapisv1.GatewayStatusAddress{
						{
							Type:  ptr.To(gatewayapisv1.IPAddressType),
							Value: "1.1.1.1",
						},
					},
				},
			}
			targets, err := getTargets(gateway)
			Expect(err).ToNot(HaveOccurred())
			Expect(targets.ToSlice()).To(Equal([]string{"1.1.1.1"}))
		})
	})

	Describe("#getStatusAddresses", func() {
		It("should reject unknown gateway types", func() {
			_, err := getStatusAddresses(&v1.Pod{})
			Expect(err).To(MatchError("unknown gateway object: *v1.Pod"))
		})

		It("should handle Gateway API v1beta1", func() {
			expected := []gatewayapisv1.GatewayStatusAddress{
				{
					Type:  ptr.To(gatewayapisv1.IPAddressType),
					Value: "1.1.1.1",
				},
			}
			gateway := &gatewayapisv1beta1.Gateway{
				Status: gatewayapisv1beta1.GatewayStatus{
					Addresses: expected,
				},
			}
			actual, err := getStatusAddresses(gateway)
			Expect(err).ToNot(HaveOccurred())
			Expect(actual).To(Equal(expected))
		})

		It("should handle Gateway API v1", func() {
			expected := []gatewayapisv1.GatewayStatusAddress{
				{
					Type:  ptr.To(gatewayapisv1.IPAddressType),
					Value: "1.1.1.1",
				},
			}
			gateway := &gatewayapisv1.Gateway{
				Status: gatewayapisv1.GatewayStatus{
					Addresses: expected,
				},
			}
			actual, err := getStatusAddresses(gateway)
			Expect(err).ToNot(HaveOccurred())
			Expect(actual).To(Equal(expected))
		})
	})

	Describe("#DetermineOptionalResources", func() {
		var dc *fakediscovery.FakeDiscovery

		BeforeEach(func() {
			dc = &fakediscovery.FakeDiscovery{Fake: &testing.Fake{}}
		})

		It("should return no optional resources if none are served", func() {
			dc.Resources = []*metav1.APIResourceList{
				{GroupVersion: "gateway.networking.k8s.io/v1", APIResources: []metav1.APIResource{{Kind: "Gateway"}, {Kind: "HTTPRoute"}}},
			}
			Expect(DetermineOptionalResources(dc)).To(Equal(OptionalResources{}))
		})

		It("should prefer TLSRoute v1 over v1alpha2", func() {
			dc.Resources = []*metav1.APIResourceList{
				{GroupVersion: "gateway.networking.k8s.io/v1", APIResources: []metav1.APIResource{{Kind: "GRPCRoute"}, {Kind: "TLSRoute"}, {Kind: "ListenerSet"}}},
				{GroupVersion: "gateway.networking.k8s.io/v1alpha2", APIResources: []metav1.APIResource{{Kind: "TLSRoute"}}},
			}
			Expect(DetermineOptionalResources(dc)).To(Equal(OptionalResources{GRPCRoute: true, TLSRoute: V1, ListenerSet: true}))
		})

		It("should fall back to TLSRoute v1alpha2", func() {
			dc.Resources = []*metav1.APIResourceList{
				{GroupVersion: "gateway.networking.k8s.io/v1alpha2", APIResources: []metav1.APIResource{{Kind: "TLSRoute"}}},
			}
			Expect(DetermineOptionalResources(dc)).To(Equal(OptionalResources{TLSRoute: V1Alpha2}))
		})
	})

	Describe("#ExtractGatewayKeysFromObject", func() {
		It("should extract the gateway key from a ListenerSet", func() {
			ls := &gatewayapisv1.ListenerSet{
				ObjectMeta: metav1.ObjectMeta{Name: "ls", Namespace: "ls-namespace"},
				Spec:       gatewayapisv1.ListenerSetSpec{ParentRef: gatewayapisv1.ParentGatewayReference{Name: "gw"}},
			}
			Expect(ExtractGatewayKeysFromObject(GetGVKV1(), ls)).To(ConsistOf(client.ObjectKey{Namespace: "ls-namespace", Name: "gw"}))
		})

		It("should extract the gateway keys from a GRPCRoute", func() {
			route := &gatewayapisv1.GRPCRoute{
				ObjectMeta: metav1.ObjectMeta{Name: "r", Namespace: "route-namespace"},
				Spec: gatewayapisv1.GRPCRouteSpec{CommonRouteSpec: gatewayapisv1.CommonRouteSpec{ParentRefs: []gatewayapisv1.ParentReference{
					{Name: "gw", Namespace: ptr.To(gatewayapisv1.Namespace("gw-namespace"))},
					{Name: "other", Kind: ptr.To(gatewayapisv1.Kind("Service"))},
				}}},
			}
			Expect(ExtractGatewayKeysFromObject(GetGVKV1(), route)).To(ConsistOf(client.ObjectKey{Namespace: "gw-namespace", Name: "gw"}))
		})

		It("should return nil for unsupported objects", func() {
			Expect(ExtractGatewayKeysFromObject(GetGVKV1(), &v1.Pod{})).To(BeNil())
		})
	})

	Describe("#extractHosts with optional resources", func() {
		var (
			fakeClient client.Client
			gateway    *gatewayapisv1.Gateway
			all        = OptionalResources{GRPCRoute: true, TLSRoute: V1Alpha2, ListenerSet: true}
		)

		parentRefs := []gatewayapisv1.ParentReference{{Name: "gw"}}

		BeforeEach(func() {
			fakeClient = fake.NewClientBuilder().WithScheme(dnsmanclient.ClusterScheme).Build()
			gateway = &gatewayapisv1.Gateway{
				ObjectMeta: metav1.ObjectMeta{Name: "gw", Namespace: "default"},
				Spec: gatewayapisv1.GatewaySpec{
					Listeners: []gatewayapisv1.Listener{
						{Name: "http", Protocol: gatewayapisv1.HTTPProtocolType, Hostname: ptr.To(gatewayapisv1.Hostname("*.example.com"))},
						{Name: "tls", Protocol: gatewayapisv1.TLSProtocolType, Hostname: ptr.To(gatewayapisv1.Hostname("*.tls.example.org"))},
					},
					AllowedListeners: &gatewayapisv1.AllowedListeners{
						Namespaces: &gatewayapisv1.ListenerNamespaces{From: ptr.To(gatewayapisv1.NamespacesFromSame)},
					},
				},
			}
			for _, obj := range []client.Object{
				&gatewayapisv1.GRPCRoute{
					ObjectMeta: metav1.ObjectMeta{Name: "grpc", Namespace: "default"},
					Spec: gatewayapisv1.GRPCRouteSpec{
						CommonRouteSpec: gatewayapisv1.CommonRouteSpec{ParentRefs: parentRefs},
						Hostnames:       []gatewayapisv1.Hostname{"grpc.sub.example.com", "grpc.sub.tls.example.org"},
					},
				},
				&gatewayapisv1alpha2.TLSRoute{
					ObjectMeta: metav1.ObjectMeta{Name: "tls", Namespace: "default"},
					Spec: gatewayapisv1alpha2.TLSRouteSpec{
						CommonRouteSpec: gatewayapisv1.CommonRouteSpec{ParentRefs: parentRefs},
						Hostnames:       []gatewayapisv1.Hostname{"a.sub.tls.example.org", "tls.sub.example.com"},
					},
				},
				&gatewayapisv1alpha2.TLSRoute{
					ObjectMeta: metav1.ObjectMeta{Name: "foreign-tls", Namespace: "attacker"},
					Spec: gatewayapisv1alpha2.TLSRouteSpec{
						CommonRouteSpec: gatewayapisv1.CommonRouteSpec{ParentRefs: []gatewayapisv1.ParentReference{{Name: "gw", Namespace: ptr.To(gatewayapisv1.Namespace("default"))}}},
						Hostnames:       []gatewayapisv1.Hostname{"evil.tls.example.org"},
					},
				},
				&gatewayapisv1.ListenerSet{
					ObjectMeta: metav1.ObjectMeta{Name: "ls", Namespace: "default"},
					Spec: gatewayapisv1.ListenerSetSpec{
						ParentRef: gatewayapisv1.ParentGatewayReference{Name: "gw"},
						Listeners: []gatewayapisv1.ListenerEntry{{Name: "l", Hostname: ptr.To(gatewayapisv1.Hostname("ls.example.net"))}},
					},
				},
				&gatewayapisv1.ListenerSet{
					ObjectMeta: metav1.ObjectMeta{Name: "foreign-ls", Namespace: "attacker"},
					Spec: gatewayapisv1.ListenerSetSpec{
						ParentRef: gatewayapisv1.ParentGatewayReference{Name: "gw", Namespace: ptr.To(gatewayapisv1.Namespace("default"))},
						Listeners: []gatewayapisv1.ListenerEntry{{Name: "l", Hostname: ptr.To(gatewayapisv1.Hostname("evil.example.net"))}},
					},
				},
			} {
				Expect(fakeClient.Create(context.Background(), obj)).To(Succeed())
			}
		})

		It("should ignore optional resources if not served", func() {
			hosts, err := extractHosts(context.Background(), fakeClient, gateway, OptionalResources{})
			Expect(err).ToNot(HaveOccurred())
			Expect(hosts).To(ConsistOf("*.example.com", "*.tls.example.org"))
		})

		It("should add the admitted hostnames of GRPCRoutes, TLSRoutes and ListenerSets", func() {
			hosts, err := extractHosts(context.Background(), fakeClient, gateway, all)
			Expect(err).ToNot(HaveOccurred())
			// GRPCRoute only attaches to the HTTP listener, TLSRoute only to the TLS listener;
			// foreign route and ListenerSet are not admitted
			Expect(hosts).To(ConsistOf("*.example.com", "*.tls.example.org", "grpc.sub.example.com", "a.sub.tls.example.org", "ls.example.net"))
		})

		It("should not admit ListenerSets if the gateway does not allow them", func() {
			gateway.Spec.AllowedListeners = nil
			hosts, err := extractHosts(context.Background(), fakeClient, gateway, OptionalResources{ListenerSet: true})
			Expect(err).ToNot(HaveOccurred())
			Expect(hosts).To(ConsistOf("*.example.com", "*.tls.example.org"))
		})

		It("should admit ListenerSets from all namespaces if allowed", func() {
			gateway.Spec.AllowedListeners.Namespaces.From = ptr.To(gatewayapisv1.NamespacesFromAll)
			hosts, err := extractHosts(context.Background(), fakeClient, gateway, OptionalResources{ListenerSet: true})
			Expect(err).ToNot(HaveOccurred())
			Expect(hosts).To(ConsistOf("*.example.com", "*.tls.example.org", "ls.example.net", "evil.example.net"))
		})

		It("should ignore optional resources for v1beta1 gateways", func() {
			gw := &gatewayapisv1beta1.Gateway{ObjectMeta: gateway.ObjectMeta, Spec: gateway.Spec}
			hosts, err := extractHosts(context.Background(), fakeClient, gw, all)
			Expect(err).ToNot(HaveOccurred())
			Expect(hosts).To(ConsistOf("*.example.com", "*.tls.example.org"))
		})
	})
})
