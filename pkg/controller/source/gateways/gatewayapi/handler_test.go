// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package gatewayapi

import (
	"github.com/gardener/controller-manager-library/pkg/logger"
	"github.com/gardener/controller-manager-library/pkg/resources"
	"github.com/gardener/controller-manager-library/pkg/utils"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/utils/ptr"
	gatewayapisv1 "sigs.k8s.io/gateway-api/apis/v1"
	gatewayapisv1alpha2 "sigs.k8s.io/gateway-api/apis/v1alpha2"

	"github.com/gardener/external-dns-management/pkg/dns"
	dnssource "github.com/gardener/external-dns-management/pkg/dns/source"
)

var _ = Describe("Kubernetes Networking Gateway Handler", func() {
	var (
		route1 = &gatewayapisv1.HTTPRoute{
			ObjectMeta: metav1.ObjectMeta{Namespace: "test"},
			Spec: gatewayapisv1.HTTPRouteSpec{
				CommonRouteSpec: gatewayapisv1.CommonRouteSpec{ParentRefs: []gatewayapisv1.ParentReference{
					{
						Namespace: ptr.To(gatewayapisv1.Namespace("test")),
						Name:      "g1",
					},
				}},
				Hostnames: []gatewayapisv1.Hostname{"foo.example.com", "bar.example.com"},
			},
		}
		route2 = &gatewayapisv1.HTTPRoute{
			ObjectMeta: metav1.ObjectMeta{Namespace: "test"},
			Spec: gatewayapisv1.HTTPRouteSpec{
				CommonRouteSpec: gatewayapisv1.CommonRouteSpec{ParentRefs: []gatewayapisv1.ParentReference{
					{
						Namespace: ptr.To(gatewayapisv1.Namespace("test")),
						Name:      "g1",
					},
				}},
				Hostnames: []gatewayapisv1.Hostname{"foo.example.com"},
			},
		}
		route3 = &gatewayapisv1.HTTPRoute{
			ObjectMeta: metav1.ObjectMeta{Namespace: "test"},
			Spec: gatewayapisv1.HTTPRouteSpec{
				CommonRouteSpec: gatewayapisv1.CommonRouteSpec{ParentRefs: []gatewayapisv1.ParentReference{
					{
						Namespace: ptr.To(gatewayapisv1.Namespace("test")),
						Name:      "g2",
					},
				}},
				Hostnames: []gatewayapisv1.Hostname{"bla.example.com"},
			},
		}
		routes = []*gatewayapisv1.HTTPRoute{route1, route2, route3}

		// foreignRoute lives in another namespace but targets gateway g1 in "test".
		foreignRoute = &gatewayapisv1.HTTPRoute{
			ObjectMeta: metav1.ObjectMeta{Namespace: "attacker"},
			Spec: gatewayapisv1.HTTPRouteSpec{
				CommonRouteSpec: gatewayapisv1.CommonRouteSpec{ParentRefs: []gatewayapisv1.ParentReference{
					{
						Namespace: ptr.To(gatewayapisv1.Namespace("test")),
						Name:      "g1",
					},
				}},
				Hostnames: []gatewayapisv1.Hostname{"evil.example.com"},
			},
		}

		// ghostRoute lives in a namespace that no longer exists (NotFound on label lookup).
		ghostRoute = &gatewayapisv1.HTTPRoute{
			ObjectMeta: metav1.ObjectMeta{Namespace: "ghost"},
			Spec: gatewayapisv1.HTTPRouteSpec{
				CommonRouteSpec: gatewayapisv1.CommonRouteSpec{ParentRefs: []gatewayapisv1.ParentReference{
					{
						Namespace: ptr.To(gatewayapisv1.Namespace("test")),
						Name:      "g1",
					},
				}},
				Hostnames: []gatewayapisv1.Hostname{"evil.example.com"},
			},
		}

		log          = logger.NewContext("", "TestEnv")
		emptyDNSInfo = &dnssource.DNSInfo{Names: dns.DNSNameSet{}}
	)

	var _ = DescribeTable("GetDNSInfo",
		func(gateway *gatewayapisv1.Gateway, httpRoutes []*gatewayapisv1.HTTPRoute, expectedInfo *dnssource.DNSInfo) {
			handler, err := newGatewaySourceWithRouteLister(newTestRouteLister(httpRoutes...),
				&testNamespaceLister{labelsByNamespace: map[string]labels.Set{"attacker": {"team": "trusted"}, "test": {"team": "infra"}}}, newState())
			Expect(err).To(Succeed())
			current := &dnssource.DNSCurrentState{Names: map[dns.DNSSetName]*dnssource.DNSState{}, Targets: utils.StringSet{}}
			annos := gateway.GetAnnotations()
			current.AnnotatedNames = utils.StringSet{}
			current.AnnotatedNames.AddAllSplittedSelected(annos[dnssource.DNS_ANNOTATION], utils.StandardNonEmptyStringElement)

			actual, err := handler.GetDNSInfo(log, gateway, current)
			if err != nil {
				if expectedInfo != nil {
					Fail("unexpected error: " + err.Error())
				}
				return
			}
			if expectedInfo == nil {
				Fail("expected error, but got DNSInfo")
				return
			}
			Expect(*actual).To(Equal(*expectedInfo))
		},
		Entry("should be empty if there are no listeners", &gatewayapisv1.Gateway{
			Spec: gatewayapisv1.GatewaySpec{},
		}, nil, emptyDNSInfo),
		Entry("should have empty targets if there are no addresses", &gatewayapisv1.Gateway{
			ObjectMeta: metav1.ObjectMeta{
				Namespace:   "test",
				Name:        "g1",
				Annotations: map[string]string{dnssource.DNS_ANNOTATION: "*"},
			},
			Spec: gatewayapisv1.GatewaySpec{
				Listeners: []gatewayapisv1.Listener{
					{Hostname: ptr.To(gatewayapisv1.Hostname("a.example.com"))},
				},
			},
		}, nil, makeDNSInfo([]string{"a.example.com"}, nil)),
		Entry("assigned gateway to service with IP", &gatewayapisv1.Gateway{
			ObjectMeta: metav1.ObjectMeta{
				Namespace:   "test",
				Name:        "g1",
				Annotations: map[string]string{dnssource.DNS_ANNOTATION: "*"},
			},
			Spec: gatewayapisv1.GatewaySpec{
				Listeners: []gatewayapisv1.Listener{
					{Hostname: ptr.To(gatewayapisv1.Hostname("a.example.com"))},
					{Hostname: ptr.To(gatewayapisv1.Hostname("b.example.com"))},
				},
			},
			Status: gatewayapisv1.GatewayStatus{
				Addresses: []gatewayapisv1.GatewayStatusAddress{
					{
						Type:  ptr.To(gatewayapisv1.NamedAddressType),
						Value: "foo",
					},
					{
						Type:  ptr.To(gatewayapisv1.IPAddressType),
						Value: "1.2.3.4",
					},
				},
			},
		}, nil, makeDNSInfo([]string{"a.example.com", "b.example.com"}, []string{"1.2.3.4"})),
		Entry("assigned gateway to service with IP (no address type)", &gatewayapisv1.Gateway{
			ObjectMeta: metav1.ObjectMeta{
				Namespace:   "test",
				Name:        "g1",
				Annotations: map[string]string{dnssource.DNS_ANNOTATION: "*"},
			},
			Spec: gatewayapisv1.GatewaySpec{
				Listeners: []gatewayapisv1.Listener{
					{Hostname: ptr.To(gatewayapisv1.Hostname("a.example.com"))},
					{Hostname: ptr.To(gatewayapisv1.Hostname("b.example.com"))},
				},
			},
			Status: gatewayapisv1.GatewayStatus{
				Addresses: []gatewayapisv1.GatewayStatusAddress{
					{
						Value: "1.2.3.4",
					},
					{
						Value: "5.6.7.8",
					},
				},
			},
		}, nil, makeDNSInfo([]string{"a.example.com", "b.example.com"}, []string{"1.2.3.4", "5.6.7.8"})),
		Entry("assigned gateway to service with hostname", &gatewayapisv1.Gateway{
			ObjectMeta: metav1.ObjectMeta{
				Namespace:   "test",
				Name:        "g1",
				Annotations: map[string]string{dnssource.DNS_ANNOTATION: "*"},
			},
			Spec: gatewayapisv1.GatewaySpec{
				Listeners: []gatewayapisv1.Listener{
					{Hostname: ptr.To(gatewayapisv1.Hostname("b.example.com"))},
				},
			},
			Status: gatewayapisv1.GatewayStatus{
				Addresses: []gatewayapisv1.GatewayStatusAddress{
					{
						Type:  ptr.To(gatewayapisv1.NamedAddressType),
						Value: "foo",
					},
					{
						Type:  ptr.To(gatewayapisv1.IPAddressType),
						Value: "lb-example.com",
					},
				},
			},
		}, nil, makeDNSInfo([]string{"b.example.com"}, []string{"lb-example.com"})),
		Entry("assigned gateway to service with wildcard hostname and HTTPRoutes", &gatewayapisv1.Gateway{
			ObjectMeta: metav1.ObjectMeta{
				Namespace:   "test",
				Name:        "g1",
				Annotations: map[string]string{dnssource.DNS_ANNOTATION: "*"},
			},
			Spec: gatewayapisv1.GatewaySpec{
				Listeners: []gatewayapisv1.Listener{
					{Hostname: ptr.To(gatewayapisv1.Hostname("*.example.com"))},
				},
			},
			Status: gatewayapisv1.GatewayStatus{
				Addresses: []gatewayapisv1.GatewayStatusAddress{
					{
						Type:  ptr.To(gatewayapisv1.NamedAddressType),
						Value: "foo",
					},
					{
						Type:  ptr.To(gatewayapisv1.IPAddressType),
						Value: "lb-example.com",
					},
				},
			},
		}, routes, makeDNSInfo([]string{"*.example.com"}, []string{"lb-example.com"})),
		Entry("assigned gateway to service with hostname and HTTPRoutes", &gatewayapisv1.Gateway{
			ObjectMeta: metav1.ObjectMeta{
				Namespace:   "test",
				Name:        "g1",
				Annotations: map[string]string{dnssource.DNS_ANNOTATION: "*"},
			},
			Spec: gatewayapisv1.GatewaySpec{
				Listeners: []gatewayapisv1.Listener{
					{Hostname: ptr.To(gatewayapisv1.Hostname("b.example.com"))},
					{}, // without hostname: accepts any route hostname
				},
			},
			Status: gatewayapisv1.GatewayStatus{
				Addresses: []gatewayapisv1.GatewayStatusAddress{
					{
						Type:  ptr.To(gatewayapisv1.NamedAddressType),
						Value: "foo",
					},
					{
						Type:  ptr.To(gatewayapisv1.IPAddressType),
						Value: "lb-example.com",
					},
				},
			},
		}, routes, makeDNSInfo([]string{"b.example.com", "bar.example.com", "foo.example.com"}, []string{"lb-example.com"})),
		Entry("unmatched host in DNS annotation", &gatewayapisv1.Gateway{
			ObjectMeta: metav1.ObjectMeta{
				Namespace:   "test",
				Name:        "g1",
				Annotations: map[string]string{dnssource.DNS_ANNOTATION: "a.example.com,c.example.com"},
			},
			Spec: gatewayapisv1.GatewaySpec{
				Listeners: []gatewayapisv1.Listener{
					{Hostname: ptr.To(gatewayapisv1.Hostname("a.example.com"))},
					{Hostname: ptr.To(gatewayapisv1.Hostname("b.example.com"))},
				},
			},
			Status: gatewayapisv1.GatewayStatus{
				Addresses: []gatewayapisv1.GatewayStatusAddress{
					{
						Type:  ptr.To(gatewayapisv1.NamedAddressType),
						Value: "foo",
					},
					{
						Type:  ptr.To(gatewayapisv1.IPAddressType),
						Value: "1.2.3.4",
					},
				},
			},
		}, nil, nil),
		Entry("cross-namespace route is dropped when gateway does not opt in (allowedRoutes default Same)", &gatewayapisv1.Gateway{
			ObjectMeta: metav1.ObjectMeta{
				Namespace:   "test",
				Name:        "g1",
				Annotations: map[string]string{dnssource.DNS_ANNOTATION: "*"},
			},
			Spec: gatewayapisv1.GatewaySpec{
				Listeners: []gatewayapisv1.Listener{
					{Hostname: ptr.To(gatewayapisv1.Hostname("b.example.com"))},
				},
			},
		}, []*gatewayapisv1.HTTPRoute{foreignRoute}, makeDNSInfo([]string{"b.example.com"}, nil)),
		Entry("cross-namespace route is admitted when a listener allows namespaces From=All", &gatewayapisv1.Gateway{
			ObjectMeta: metav1.ObjectMeta{
				Namespace:   "test",
				Name:        "g1",
				Annotations: map[string]string{dnssource.DNS_ANNOTATION: "*"},
			},
			Spec: gatewayapisv1.GatewaySpec{
				Listeners: []gatewayapisv1.Listener{
					{
						AllowedRoutes: &gatewayapisv1.AllowedRoutes{
							Namespaces: &gatewayapisv1.RouteNamespaces{From: ptr.To(gatewayapisv1.NamespacesFromAll)},
						},
					},
				},
			},
		}, []*gatewayapisv1.HTTPRoute{foreignRoute}, makeDNSInfo([]string{"evil.example.com"}, nil)),
		Entry("cross-namespace route is admitted when a listener Selector matches the route namespace labels", &gatewayapisv1.Gateway{
			ObjectMeta: metav1.ObjectMeta{
				Namespace:   "test",
				Name:        "g1",
				Annotations: map[string]string{dnssource.DNS_ANNOTATION: "*"},
			},
			Spec: gatewayapisv1.GatewaySpec{
				Listeners: []gatewayapisv1.Listener{
					{
						AllowedRoutes: &gatewayapisv1.AllowedRoutes{
							Namespaces: &gatewayapisv1.RouteNamespaces{
								From:     ptr.To(gatewayapisv1.NamespacesFromSelector),
								Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"team": "trusted"}},
							},
						},
					},
				},
			},
		}, []*gatewayapisv1.HTTPRoute{foreignRoute}, makeDNSInfo([]string{"evil.example.com"}, nil)),
		Entry("cross-namespace route is dropped when a listener Selector does not match the route namespace labels", &gatewayapisv1.Gateway{
			ObjectMeta: metav1.ObjectMeta{
				Namespace:   "test",
				Name:        "g1",
				Annotations: map[string]string{dnssource.DNS_ANNOTATION: "*"},
			},
			Spec: gatewayapisv1.GatewaySpec{
				Listeners: []gatewayapisv1.Listener{
					{
						Hostname: ptr.To(gatewayapisv1.Hostname("b.example.com")),
						AllowedRoutes: &gatewayapisv1.AllowedRoutes{
							Namespaces: &gatewayapisv1.RouteNamespaces{
								From:     ptr.To(gatewayapisv1.NamespacesFromSelector),
								Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"team": "other"}},
							},
						},
					},
				},
			},
		}, []*gatewayapisv1.HTTPRoute{foreignRoute}, makeDNSInfo([]string{"b.example.com"}, nil)),
		Entry("cross-namespace route is dropped when its namespace was deleted, so cleanup can proceed", &gatewayapisv1.Gateway{
			ObjectMeta: metav1.ObjectMeta{
				Namespace:   "test",
				Name:        "g1",
				Annotations: map[string]string{dnssource.DNS_ANNOTATION: "*"},
			},
			Spec: gatewayapisv1.GatewaySpec{
				Listeners: []gatewayapisv1.Listener{
					{
						Hostname: ptr.To(gatewayapisv1.Hostname("b.example.com")),
						AllowedRoutes: &gatewayapisv1.AllowedRoutes{
							Namespaces: &gatewayapisv1.RouteNamespaces{
								From:     ptr.To(gatewayapisv1.NamespacesFromSelector),
								Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"team": "trusted"}},
							},
						},
					},
				},
			},
		}, []*gatewayapisv1.HTTPRoute{ghostRoute}, makeDNSInfo([]string{"b.example.com"}, nil)),
		Entry("listener with invalid Selector is skipped instead of aborting, so other listeners still apply", &gatewayapisv1.Gateway{
			ObjectMeta: metav1.ObjectMeta{
				Namespace:   "test",
				Name:        "g1",
				Annotations: map[string]string{dnssource.DNS_ANNOTATION: "*"},
			},
			Spec: gatewayapisv1.GatewaySpec{
				Listeners: []gatewayapisv1.Listener{
					{
						Hostname: ptr.To(gatewayapisv1.Hostname("b.example.com")),
						AllowedRoutes: &gatewayapisv1.AllowedRoutes{
							Namespaces: &gatewayapisv1.RouteNamespaces{
								From: ptr.To(gatewayapisv1.NamespacesFromSelector),
								Selector: &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{
									{Key: "team", Operator: "Bogus"},
								}},
							},
						},
					},
					{
						AllowedRoutes: &gatewayapisv1.AllowedRoutes{
							Namespaces: &gatewayapisv1.RouteNamespaces{
								From:     ptr.To(gatewayapisv1.NamespacesFromSelector),
								Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"team": "trusted"}},
							},
						},
					},
				},
			},
		}, []*gatewayapisv1.HTTPRoute{foreignRoute}, makeDNSInfo([]string{"b.example.com", "evil.example.com"}, nil)),
		Entry("cross-namespace route targeting a Same-only listener by sectionName is dropped although another listener allows All",
			mixedListenersGateway(), []*gatewayapisv1.HTTPRoute{sectionRoute("attacker", gatewayapisv1.ParentReference{SectionName: ptr.To(gatewayapisv1.SectionName("internal"))})},
			makeDNSInfo([]string{"*.internal.example.com", "*.apps.example.com"}, nil)),
		Entry("cross-namespace route targeting a Same-only listener by port is dropped although another listener allows All",
			mixedListenersGateway(), []*gatewayapisv1.HTTPRoute{sectionRoute("attacker", gatewayapisv1.ParentReference{Port: ptr.To(gatewayapisv1.PortNumber(8080))})},
			makeDNSInfo([]string{"*.internal.example.com", "*.apps.example.com"}, nil)),
		Entry("cross-namespace route targeting the All listener by sectionName is admitted with hostnames within that listener only",
			mixedListenersGateway(), []*gatewayapisv1.HTTPRoute{sectionRoute("attacker", gatewayapisv1.ParentReference{SectionName: ptr.To(gatewayapisv1.SectionName("shared"))})},
			makeDNSInfo([]string{"*.internal.example.com", "*.apps.example.com", "x.app.apps.example.com"}, nil)),
		Entry("cross-namespace route is admitted if any of its parentRefs targets an admitting listener",
			mixedListenersGateway(), []*gatewayapisv1.HTTPRoute{sectionRoute("attacker",
				gatewayapisv1.ParentReference{SectionName: ptr.To(gatewayapisv1.SectionName("internal"))},
				gatewayapisv1.ParentReference{SectionName: ptr.To(gatewayapisv1.SectionName("shared"))})},
			makeDNSInfo([]string{"*.internal.example.com", "*.apps.example.com", "x.app.apps.example.com"}, nil)),
		Entry("same-namespace route whose sectionName matches no listener is dropped",
			mixedListenersGateway(), []*gatewayapisv1.HTTPRoute{sectionRoute("test", gatewayapisv1.ParentReference{SectionName: ptr.To(gatewayapisv1.SectionName("missing"))})},
			makeDNSInfo([]string{"*.internal.example.com", "*.apps.example.com"}, nil)),
		Entry("same-namespace route targeting the Same-only listener by sectionName gets only hostnames within that listener",
			mixedListenersGateway(), []*gatewayapisv1.HTTPRoute{sectionRoute("test", gatewayapisv1.ParentReference{SectionName: ptr.To(gatewayapisv1.SectionName("internal"))})},
			makeDNSInfo([]string{"*.internal.example.com", "*.apps.example.com", "x.evil.internal.example.com"}, nil)),
		Entry("route is dropped from a listener whose allowedRoutes kinds exclude HTTPRoute", &gatewayapisv1.Gateway{
			ObjectMeta: metav1.ObjectMeta{Namespace: "test", Name: "g1", Annotations: map[string]string{dnssource.DNS_ANNOTATION: "*"}},
			Spec: gatewayapisv1.GatewaySpec{Listeners: []gatewayapisv1.Listener{{
				Hostname:      ptr.To(gatewayapisv1.Hostname("*.internal.example.com")),
				AllowedRoutes: &gatewayapisv1.AllowedRoutes{Kinds: []gatewayapisv1.RouteGroupKind{{Kind: "GRPCRoute"}}},
			}}},
		}, []*gatewayapisv1.HTTPRoute{sectionRoute("test", gatewayapisv1.ParentReference{})}, makeDNSInfo([]string{"*.internal.example.com"}, nil)),
		Entry("route is admitted by a listener whose allowedRoutes kinds include HTTPRoute", &gatewayapisv1.Gateway{
			ObjectMeta: metav1.ObjectMeta{Namespace: "test", Name: "g1", Annotations: map[string]string{dnssource.DNS_ANNOTATION: "*"}},
			Spec: gatewayapisv1.GatewaySpec{Listeners: []gatewayapisv1.Listener{{
				Hostname: ptr.To(gatewayapisv1.Hostname("*.internal.example.com")),
				AllowedRoutes: &gatewayapisv1.AllowedRoutes{Kinds: []gatewayapisv1.RouteGroupKind{
					{Kind: "GRPCRoute"}, {Group: ptr.To(gatewayapisv1.Group(gatewayapisv1.GroupName)), Kind: "HTTPRoute"},
				}},
			}}},
		}, []*gatewayapisv1.HTTPRoute{sectionRoute("test", gatewayapisv1.ParentReference{})}, makeDNSInfo([]string{"*.internal.example.com", "x.evil.internal.example.com"}, nil)),
		Entry("route is dropped from a TLS listener with default kinds", &gatewayapisv1.Gateway{
			ObjectMeta: metav1.ObjectMeta{Namespace: "test", Name: "g1", Annotations: map[string]string{dnssource.DNS_ANNOTATION: "*"}},
			Spec: gatewayapisv1.GatewaySpec{Listeners: []gatewayapisv1.Listener{{
				Hostname: ptr.To(gatewayapisv1.Hostname("*.internal.example.com")),
				Protocol: gatewayapisv1.TLSProtocolType,
			}}},
		}, []*gatewayapisv1.HTTPRoute{sectionRoute("test", gatewayapisv1.ParentReference{})}, makeDNSInfo([]string{"*.internal.example.com"}, nil)),
		Entry("same-namespace route is dropped when the listener Selector excludes the gateway namespace", &gatewayapisv1.Gateway{
			ObjectMeta: metav1.ObjectMeta{Namespace: "test", Name: "g1", Annotations: map[string]string{dnssource.DNS_ANNOTATION: "*"}},
			Spec: gatewayapisv1.GatewaySpec{Listeners: []gatewayapisv1.Listener{{
				Hostname: ptr.To(gatewayapisv1.Hostname("*.internal.example.com")),
				AllowedRoutes: &gatewayapisv1.AllowedRoutes{Namespaces: &gatewayapisv1.RouteNamespaces{
					From:     ptr.To(gatewayapisv1.NamespacesFromSelector),
					Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"team": "other"}},
				}},
			}}},
		},
			[]*gatewayapisv1.HTTPRoute{sectionRoute("test", gatewayapisv1.ParentReference{})}, makeDNSInfo([]string{"*.internal.example.com"}, nil)),
		Entry("same-namespace route is admitted when the listener Selector matches the gateway namespace", &gatewayapisv1.Gateway{
			ObjectMeta: metav1.ObjectMeta{Namespace: "test", Name: "g1", Annotations: map[string]string{dnssource.DNS_ANNOTATION: "*"}},
			Spec: gatewayapisv1.GatewaySpec{Listeners: []gatewayapisv1.Listener{{
				Hostname: ptr.To(gatewayapisv1.Hostname("*.internal.example.com")),
				AllowedRoutes: &gatewayapisv1.AllowedRoutes{Namespaces: &gatewayapisv1.RouteNamespaces{
					From:     ptr.To(gatewayapisv1.NamespacesFromSelector),
					Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"team": "infra"}},
				}},
			}}},
		},
			[]*gatewayapisv1.HTTPRoute{sectionRoute("test", gatewayapisv1.ParentReference{})}, makeDNSInfo([]string{"*.internal.example.com", "x.evil.internal.example.com"}, nil)),
	)
	DescribeTable("GRPCRoutes, TLSRoutes and ListenerSets",
		func(listener gatewayapisv1.Listener, allowedListeners *gatewayapisv1.AllowedListeners, attached resources.ObjectData, expectedNames []string, expectedStateName resources.ObjectName) {
			gateway := &gatewayapisv1.Gateway{
				ObjectMeta: metav1.ObjectMeta{
					Namespace:   "test",
					Name:        "g1",
					Annotations: map[string]string{dnssource.DNS_ANNOTATION: "*"},
				},
				Spec: gatewayapisv1.GatewaySpec{Listeners: []gatewayapisv1.Listener{listener}, AllowedListeners: allowedListeners},
			}
			handler, err := newGatewaySourceWithRouteLister(newTestRouteLister(attached), &testNamespaceLister{}, newState())
			Expect(err).To(Succeed())
			current := &dnssource.DNSCurrentState{
				Names:          map[dns.DNSSetName]*dnssource.DNSState{},
				Targets:        utils.StringSet{},
				AnnotatedNames: utils.NewStringSet("*"),
			}
			actual, err := handler.GetDNSInfo(log, gateway, current)
			Expect(err).NotTo(HaveOccurred())
			Expect(*actual).To(Equal(*makeDNSInfo(expectedNames, nil)))
			Expect(extractGatewayNames(attached)).To(HaveKey(resources.NewObjectName("test", "g1")))
			Expect(routeStateName(attached)).To(Equal(expectedStateName))
		},
		Entry("GRPCRoute on HTTPS listener", httpsListener, nil, grpcRoute(), []string{"attached.example.com"}, resources.NewObjectName("test", "GRPCRoute/r")),
		Entry("GRPCRoute on TLS listener is rejected", tlsListener, nil, grpcRoute(), nil, resources.NewObjectName("test", "GRPCRoute/r")),
		Entry("v1 TLSRoute on TLS listener", tlsListener, nil, &gatewayapisv1.TLSRoute{
			ObjectMeta: metav1.ObjectMeta{Namespace: "test", Name: "r"},
			Spec: gatewayapisv1.TLSRouteSpec{
				CommonRouteSpec: gatewayapisv1.CommonRouteSpec{ParentRefs: []gatewayapisv1.ParentReference{{Name: "g1"}}},
				Hostnames:       []gatewayapisv1.Hostname{"attached.example.com"},
			},
		}, []string{"attached.example.com"}, resources.NewObjectName("test", "TLSRoute/r")),
		Entry("v1alpha2 TLSRoute on TLS listener", tlsListener, nil, v1alpha2TLSRoute(), []string{"attached.example.com"}, resources.NewObjectName("test", "TLSRoute/r")),
		Entry("TLSRoute on HTTPS listener is rejected", httpsListener, nil, v1alpha2TLSRoute(), nil, resources.NewObjectName("test", "TLSRoute/r")),
		Entry("ListenerSet allowed from all namespaces", httpsListener,
			&gatewayapisv1.AllowedListeners{Namespaces: &gatewayapisv1.ListenerNamespaces{From: ptr.To(gatewayapisv1.NamespacesFromAll)}},
			otherNamespaceListenerSet(), []string{"ls.example.com"}, resources.NewObjectName("other", "ListenerSet/ls")),
		Entry("ListenerSet from other namespace is rejected for Same", httpsListener,
			&gatewayapisv1.AllowedListeners{Namespaces: &gatewayapisv1.ListenerNamespaces{From: ptr.To(gatewayapisv1.NamespacesFromSame)}},
			otherNamespaceListenerSet(), nil, resources.NewObjectName("other", "ListenerSet/ls")),
		Entry("ListenerSet is rejected without allowedListeners (default None)", httpsListener, nil,
			otherNamespaceListenerSet(), nil, resources.NewObjectName("other", "ListenerSet/ls")),
	)

	It("ignores ListenerSets attached to other gateways", func() {
		ls := &gatewayapisv1.ListenerSet{
			ObjectMeta: metav1.ObjectMeta{Namespace: "test", Name: "ls"},
			Spec: gatewayapisv1.ListenerSetSpec{
				ParentRef: gatewayapisv1.ParentGatewayReference{Name: "g2"},
				Listeners: []gatewayapisv1.ListenerEntry{{Name: "l", Hostname: ptr.To(gatewayapisv1.Hostname("other.example.com"))}},
			},
		}
		Expect(filterAttached([]resources.ObjectData{ls}, ptr.To[resources.ObjectName](resources.NewObjectName("test", "g1")))).To(BeEmpty())
	})
})

type testRouteLister struct {
	objects []resources.ObjectData
}

// testNamespaceLister returns labels per namespace for the allowedRoutes Selector case.
type testNamespaceLister struct {
	labelsByNamespace map[string]labels.Set
}

func (t *testNamespaceLister) NamespaceLabels(name string) (labels.Set, error) {
	l, ok := t.labelsByNamespace[name]
	if !ok {
		return nil, apierrors.NewNotFound(schema.GroupResource{Resource: "namespaces"}, name)
	}
	return l, nil
}

var _ routeLister = &testRouteLister{}

func newTestRouteLister[T resources.ObjectData](objs ...T) *testRouteLister {
	l := &testRouteLister{}
	for _, obj := range objs {
		l.objects = append(l.objects, obj)
	}
	return l
}

func (t testRouteLister) ListAttached(gateway *resources.ObjectName) ([]resources.ObjectData, error) {
	return filterAttached(t.objects, gateway), nil
}

func makeDNSInfo(names, targets []string) *dnssource.DNSInfo {
	nameSet := dns.DNSNameSet{}
	for _, name := range names {
		nameSet.Add(dns.DNSSetName{DNSName: name})
	}
	var targetSet utils.StringSet
	if targets != nil {
		targetSet = utils.NewStringSet(targets...)
	}
	return &dnssource.DNSInfo{Names: nameSet, Targets: targetSet}
}

var (
	// listeners without hostname admitting routes from the gateway namespace only (default)
	httpsListener = gatewayapisv1.Listener{Name: "https", Port: 443, Protocol: gatewayapisv1.HTTPSProtocolType}
	tlsListener   = gatewayapisv1.Listener{Name: "tls", Port: 443, Protocol: gatewayapisv1.TLSProtocolType}
)

func grpcRoute() *gatewayapisv1.GRPCRoute {
	return &gatewayapisv1.GRPCRoute{
		ObjectMeta: metav1.ObjectMeta{Namespace: "test", Name: "r"},
		Spec: gatewayapisv1.GRPCRouteSpec{
			CommonRouteSpec: gatewayapisv1.CommonRouteSpec{ParentRefs: []gatewayapisv1.ParentReference{{Name: "g1"}}},
			Hostnames:       []gatewayapisv1.Hostname{"attached.example.com"},
		},
	}
}

func v1alpha2TLSRoute() *gatewayapisv1alpha2.TLSRoute {
	return &gatewayapisv1alpha2.TLSRoute{
		ObjectMeta: metav1.ObjectMeta{Namespace: "test", Name: "r"},
		Spec: gatewayapisv1alpha2.TLSRouteSpec{
			CommonRouteSpec: gatewayapisv1.CommonRouteSpec{ParentRefs: []gatewayapisv1.ParentReference{{Name: "g1"}}},
			Hostnames:       []gatewayapisv1.Hostname{"attached.example.com"},
		},
	}
}

func otherNamespaceListenerSet() *gatewayapisv1.ListenerSet {
	return &gatewayapisv1.ListenerSet{
		ObjectMeta: metav1.ObjectMeta{Namespace: "other", Name: "ls"},
		Spec: gatewayapisv1.ListenerSetSpec{
			ParentRef: gatewayapisv1.ParentGatewayReference{Name: "g1", Namespace: ptr.To(gatewayapisv1.Namespace("test"))},
			Listeners: []gatewayapisv1.ListenerEntry{{Name: "l", Hostname: ptr.To(gatewayapisv1.Hostname("ls.example.com"))}},
		},
	}
}

// mixedListenersGateway returns gateway test/g1 with a Same-only listener "internal" (port 8080,
// *.internal.example.com) and a listener "shared" (port 443, *.apps.example.com) admitting routes
// from all namespaces.
func mixedListenersGateway() *gatewayapisv1.Gateway {
	return &gatewayapisv1.Gateway{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:   "test",
			Name:        "g1",
			Annotations: map[string]string{dnssource.DNS_ANNOTATION: "*"},
		},
		Spec: gatewayapisv1.GatewaySpec{
			Listeners: []gatewayapisv1.Listener{
				{Name: "internal", Port: 8080, Hostname: ptr.To(gatewayapisv1.Hostname("*.internal.example.com"))},
				{Name: "shared", Port: 443, Hostname: ptr.To(gatewayapisv1.Hostname("*.apps.example.com")), AllowedRoutes: &gatewayapisv1.AllowedRoutes{
					Namespaces: &gatewayapisv1.RouteNamespaces{From: ptr.To(gatewayapisv1.NamespacesFromAll)},
				}},
			},
		},
	}
}

// sectionRoute returns a route in namespace with one hostname per mixedListenersGateway listener
// (two labels deep to avoid the single-label wildcard dedup of extractServerHosts) whose parentRefs all
// point to gateway test/g1, refined by the sectionName/port of the given refs.
func sectionRoute(namespace string, refs ...gatewayapisv1.ParentReference) *gatewayapisv1.HTTPRoute {
	for i := range refs {
		refs[i].Namespace = ptr.To(gatewayapisv1.Namespace("test"))
		refs[i].Name = "g1"
	}
	return &gatewayapisv1.HTTPRoute{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace},
		Spec: gatewayapisv1.HTTPRouteSpec{
			CommonRouteSpec: gatewayapisv1.CommonRouteSpec{ParentRefs: refs},
			Hostnames:       []gatewayapisv1.Hostname{"x.evil.internal.example.com", "x.app.apps.example.com"},
		},
	}
}
