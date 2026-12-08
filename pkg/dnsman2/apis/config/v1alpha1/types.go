// SPDX-FileCopyrightText: Contributors to the Gardener project
//
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	componentbaseconfigv1alpha1 "k8s.io/component-base/config/v1alpha1"
)

// DefaultClass is the default dns-class
const DefaultClass = "gardendns"

// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object

// DNSManagerConfiguration defines the configuration for the Gardener dns-controller-manager.
type DNSManagerConfiguration struct {
	metav1.TypeMeta `json:",inline"`
	// ClientConnection specifies the kubeconfig file and the client connection settings for primary
	// cluster containing the source resources the dns-controller-manager should work on.
	// +optional
	ClientConnection *ClientConnection `json:"clientConnection,omitempty"`
	// ControlPlaneClientConnection contains client connection configurations
	// for the cluster containing the provided DNSProviders and target DNSEntries.
	// If not set, the primary cluster is used.
	// +optional
	ControlPlaneClientConnection *ControlPlaneClientConnection `json:"controlPlaneClientConnection,omitempty"`
	// LeaderElection defines the configuration of leader election client.
	LeaderElection componentbaseconfigv1alpha1.LeaderElectionConfiguration `json:"leaderElection"`
	// LogLevel is the level/severity for the logs. Must be one of [info,debug,error].
	LogLevel string `json:"logLevel"`
	// LogFormat is the output format for the logs. Must be one of [text,json].
	LogFormat string `json:"logFormat"`
	// Server defines the configuration of the HTTP server.
	Server ServerConfiguration `json:"server"`
	// Debugging holds configuration for Debugging related features.
	// +optional
	Debugging *componentbaseconfigv1alpha1.DebuggingConfiguration `json:"debugging,omitempty"`
	// Controllers defines the configuration of the controllers.
	Controllers ControllerConfiguration `json:"controllers"`
	// Class is the primary "dns.gardener.cloud/class" the dns-controller-manager is responsible for.
	// If not set, the default class "gardendns" is used.
	Class string `json:"class"`
	// SecondaryClasses are additional classes, the "dns.gardener.cloud/class" the dns-controller-manager is responsible for.
	// DNSProviders and DNSEntries with such classes will be processed, but the class annotation will be changed to the primary one.
	// +optional
	SecondaryClasses []string `json:"secondaryClasses,omitempty"`
	// DeployCRDs indicates whether the required CRDs should be deployed to the main cluster on startup.
	// This does not include the control plane cluster, if different.
	// +optional
	DeployCRDs *bool `json:"deployCRDs,omitempty"`
	// ConditionalDeployCRDs indicates whether to check before deploying CRDs if there is a managed resource in the garden namespace managing it.
	// +optional
	ConditionalDeployCRDs *bool `json:"conditionalDeployCRDs,omitempty"`
	// AddShootNoCleanupLabelToCRDs indicates whether to add the "shoot.gardener.cloud/no-cleanup" label to deployed CRDs.
	// This prevents Gardener from cleaning them up when the shoot is deleted.
	// +optional
	AddShootNoCleanupLabelToCRDs *bool `json:"addShootNoCleanupLabelToCRDs,omitempty"`
	// ProviderAdvancedOptions contains advanced options for the DNS provider types.
	// +optional
	ProviderAdvancedOptions map[string]AdvancedOptions `json:"providerAdvancedOptions,omitempty"`
}

// ClientConnection contains client connection configurations
// for the primary cluster (certificates and source resources).
type ClientConnection struct {
	componentbaseconfigv1alpha1.ClientConnectionConfiguration
	// CacheResyncPeriod specifies the duration how often the cache for the cluster is resynced.
	CacheResyncPeriod *metav1.Duration `json:"cacheResyncPeriod"`
}

// ControlPlaneClientConnection contains client connection configurations
// for the cluster containing the provided issuers.
type ControlPlaneClientConnection struct {
	componentbaseconfigv1alpha1.ClientConnectionConfiguration
	// CacheResyncPeriod specifies the duration how often the cache for the cluster is resynced.
	CacheResyncPeriod *metav1.Duration `json:"cacheResyncPeriod"`
}

// ServerConfiguration contains details for the HTTP(S) servers.
type ServerConfiguration struct {
	// Webhooks is the configuration for the HTTPS webhook server.
	Webhooks Server `json:"webhooks"`
	// HealthProbes is the configuration for serving the healthz and readyz endpoints.
	// +optional
	HealthProbes *Server `json:"healthProbes,omitempty"`
	// Metrics is the configuration for serving the metrics endpoint.
	// +optional
	Metrics *Server `json:"metrics,omitempty"`
}

// Server contains information for HTTP(S) server configuration.
type Server struct {
	// BindAddress is the IP address on which to listen for the specified port.
	BindAddress string `json:"bindAddress"`
	// Port is the port on which to serve requests.
	Port int `json:"port"`
}

// ControllerConfiguration defines the configuration of the controllers.
type ControllerConfiguration struct {
	// DNSProvider is the configuration for the DNSProvider controller.
	DNSProvider DNSProviderControllerConfig `json:"dnsProvider"`
	// DNSEntry is the configuration for the DNSEntry controller.
	DNSEntry DNSEntryControllerConfig `json:"dnsEntry"`
	// DNSAnnotation is the configuration for the DNSAnnotation controller.
	DNSAnnotation DNSAnnotationControllerConfig `json:"dnsAnnotation"`
	// Source is the common configuration for source controllers.
	Source SourceControllerConfig `json:"source"`
	// SkipNameValidation if true, the controller registration will skip the validation of its names in the controller runtime.
	// +optional
	SkipNameValidation *bool `json:"skipNameValidation,omitempty"`
}

// DNSProviderControllerConfig is the configuration for the DNSProvider controller.
type DNSProviderControllerConfig struct {
	// ConcurrentSyncs is the number of concurrent worker routines for this controller.
	// +optional
	ConcurrentSyncs *int `json:"concurrentSyncs,omitempty"`
	// SyncPeriod is the periodic reconciliation interval for all DNSProvider objects.
	// Default is 1 hour.
	// +optional
	SyncPeriod *metav1.Duration `json:"syncPeriod,omitempty"`
	// RecheckPeriod is the duration how often the controller rechecks a provider on a recoverable error.
	// Default value is 5 minutes.
	// +optional
	RecheckPeriod *metav1.Duration `json:"recheckPeriod,omitempty"`
	// ReconciliationTimeout is the maximum duration a reconciliation of a DNSProvider is allowed to take.
	// Default value is 2 minutes.
	// +optional
	ReconciliationTimeout *metav1.Duration `json:"reconciliationTimeout,omitempty"`
	// Namespace is the namespace on the secondary cluster containing the provided DNSProviders.
	Namespace string `json:"namespace"`
	// EnabledProviderTypes is the list of DNS provider types that should be enabled.
	// If not set, all provider types are enabled.
	// +optional
	EnabledProviderTypes []string `json:"enabledProviderTypes,omitempty"`
	// DisabledProviderTypes is the list of DNS provider types that should be disabled.
	// If not set, no provider types are disabled.
	// +optional
	DisabledProviderTypes []string `json:"disabledProviderTypes,omitempty"`
	// DefaultRateLimits defines the rate limiter configuration for a DNSProvider account if not overridden by the DNSProvider.
	// +optional
	DefaultRateLimits *RateLimiterOptions `json:"defaultRateLimits,omitempty"`
	// DefaultTTL is the default TTL used for DNS entries if not specified explicitly. May be overridden by the DNSProvider.
	// +optional
	DefaultTTL *int64 `json:"defaultTTL,omitempty"`
	// ZoneCacheTTL is the TTL for caching provider zones.
	// Default is 30 minutes.
	// +optional
	ZoneCacheTTL *metav1.Duration `json:"zoneCacheTTL,omitempty"`
	// MigrationMode if true, the controller runs in migration mode and will not add finalizers to secrets.
	// This is useful when migrating if an old controller is still running on the control plane cluster for other DNS classes.
	// +optional
	MigrationMode *bool `json:"migrationMode,omitempty"`
	// GCPConfig is the configuration for the GCP Cloud DNS provider.
	// +optional
	GCPConfig *GCPConfig `json:"gcpConfig,omitempty"`
	// OpenStackConfig is the configuration for the OpenStack Designate provider.
	// +optional
	OpenStackConfig *OpenStackConfig `json:"openStackConfig,omitempty"`
	// GDCConfig is the configuration for the GDC (gdch-dns) provider.
	// +optional
	GDCConfig *GDCConfig `json:"gdcConfig,omitempty"`
}

// GCPConfig is the configuration for the GCP Cloud DNS provider.
type GCPConfig struct {
	// WorkloadIdentityConfig is the configuration for GCP workload identity.
	WorkloadIdentityConfig GCPWorkloadIdentityConfig `json:"workloadIdentityConfig"`
	// ServiceAccountConfig is the configuration for GCP service account credentials.
	ServiceAccountConfig GCPServiceAccountConfig `json:"serviceAccountConfig"`
}

// GCPServiceAccountConfig is the configuration for GCP service account credentials.
type GCPServiceAccountConfig struct {
	// AllowedTokenURLs are the allowed token URLs for the service account token_uri field.
	AllowedTokenURLs []string `json:"allowedTokenURLs"`
}

// GCPWorkloadIdentityConfig is the configuration for GCP workload identity.
type GCPWorkloadIdentityConfig struct {
	// AllowedTokenURLs are the allowed token URLs.
	AllowedTokenURLs []string `json:"allowedTokenURLs"`
	// AllowedServiceAccountImpersonationURLRegExps are the allowed service account impersonation URL regular expressions.
	AllowedServiceAccountImpersonationURLRegExps []string `json:"allowedServiceAccountImpersonationURLRegExps"`
}

// OpenStackConfig is the configuration for the OpenStack Designate provider.
type OpenStackConfig struct {
	// AllowedAuthURLs restricts the auth URLs tenants may configure. If empty, any URL is allowed.
	// +optional
	AllowedAuthURLs []string `json:"allowedAuthURLs,omitempty"`
}

// GDCConfig is the configuration for the GDC (gdch-dns) provider.
type GDCConfig struct {
	// AllowedTokenURIs restricts the token_uri values tenants may configure in serviceaccount.json. Entries are https origins (https://host[:port]); only scheme, host and port are compared, any path or query is ignored. If empty, any https URL is allowed.
	// +optional
	AllowedTokenURIs []string `json:"allowedTokenURIs,omitempty"`
	// AllowedOrgClusterURLs restricts the orgClusterURL values tenants may configure in gdch-config. Entries are https origins (https://host[:port]); only scheme, host and port are compared, any path or query is ignored. If empty, any https URL is allowed.
	// +optional
	AllowedOrgClusterURLs []string `json:"allowedOrgClusterURLs,omitempty"`
}

// DNSEntryControllerConfig is the configuration for the DNSEntry controller.
type DNSEntryControllerConfig struct {
	// ConcurrentSyncs is the number of concurrent worker routines for this controller.
	// +optional
	ConcurrentSyncs *int `json:"concurrentSyncs,omitempty"`
	// SyncPeriod is the periodic reconciliation interval for all DNSEntry objects.
	// Note that even if not set, `DNSEntry` objects may still be reconciled periodically if `CacheResyncPeriod` is set
	// for the `ControlPlaneClientConnection` (`ClientConnection` in single-cluster mode).
	// +optional
	SyncPeriod *metav1.Duration `json:"syncPeriod,omitempty"`
	// ReconciliationTimeout is the maximum duration a reconciliation of a DNSEntry is allowed to take.
	// Default value is 2 minutes.
	// +optional
	ReconciliationTimeout *metav1.Duration `json:"reconciliationTimeout,omitempty"`
	// MaxConcurrentLookups is the number of concurrent DNS lookups for the lookup processor.
	// +optional
	MaxConcurrentLookups *int `json:"maxConcurrentLookups,omitempty"`
	// DefaultCNAMELookupInterval is the default interval for CNAME lookups in seconds.
	// +optional
	DefaultCNAMELookupInterval *int64 `json:"defaultCNAMELookupInterval,omitempty"`
	// PropagationWaitTime is the duration to wait after a DNSEntry object has been updated before its old/new domain names are allowed to be reconciled again.
	// This avoids potential phantom reads from authoritative DNS servers. Default value is 10 seconds.
	// +optional
	PropagationWaitTime *metav1.Duration `json:"propagationWaitTime,omitempty"`
	// ReconciliationDelayAfterUpdate is the duration to wait after a DNSEntry object has been updated before its reconciliation is performed.
	// +optional
	ReconciliationDelayAfterUpdate *metav1.Duration `json:"reconciliationDelayAfterUpdate,omitempty"`
	// ZoneMetricsInterval is the interval for refreshing the per-zone DNS entry count metrics.
	// A value of 0 disables the periodic update. Default value is 30 seconds.
	// +optional
	ZoneMetricsInterval *metav1.Duration `json:"zoneMetricsInterval,omitempty"`
	// DriftCheckPeriod is the minimum interval between two record-type drift recovery attempts for the same DNSEntry.
	// When an entry is in Error or Stale state, the reconciler additionally queries the alternative address record types
	// (A, AAAA, CNAME) at the same name to detect a foreign record blocking the entry. This bounds the resulting query
	// amplification: too short causes repeated full-spectrum queries during persistent error states, too long slows
	// recovery once the conflict is resolved. Default value is 12 hours.
	// +optional
	DriftCheckPeriod *metav1.Duration `json:"driftCheckPeriod,omitempty"`
	// EntryFailureBackoffBase is the base delay of the exponential backoff applied to a DNSEntry that keeps ending up in
	// error state (e.g. because a provider update repeatedly fails). While within the backoff window the entry is not
	// reconciled again, reducing the reconciliation frequency of persistently failing entries. Default value is 30 seconds.
	// +optional
	EntryFailureBackoffBase *metav1.Duration `json:"entryFailureBackoffBase,omitempty"`
	// EntryFailureBackoffFactor is the multiplier applied per consecutive failure to the entry failure backoff. Default value is 2.
	// +optional
	EntryFailureBackoffFactor *int `json:"entryFailureBackoffFactor,omitempty"`
	// EntryFailureBackoffMax is the maximum delay for the entry failure backoff. Default value is 30 minutes.
	// +optional
	EntryFailureBackoffMax *metav1.Duration `json:"entryFailureBackoffMax,omitempty"`
}

// DNSAnnotationControllerConfig is the configuration for the DNSAnnotation controller.
type DNSAnnotationControllerConfig struct {
	// ConcurrentSyncs is the number of concurrent reconciliations for this controller.
	// +optional
	ConcurrentSyncs *int `json:"concurrentSyncs,omitempty"`
}

// RateLimiterOptions defines the rate limiter configuration.
type RateLimiterOptions struct {
	Enabled bool    `json:"enabled"`
	QPS     float32 `json:"qps"`
	Burst   int     `json:"burst"`
}

// AdvancedOptions contains advanced options for a DNS provider type.
type AdvancedOptions struct {
	// RateLimits contains the rate limiter configuration for the provider.
	// +optional
	RateLimits *RateLimiterOptions `json:"rateLimits,omitempty"`
	// BatchSize is the batch size for change requests (currently only used for aws-route53).
	// +optional
	BatchSize *int `json:"batchSize,omitempty"`
	// MaxRetries is the maximum number of retries to avoid paging stops on throttling (currently only used for aws-route53).
	// +optional
	MaxRetries *int `json:"maxRetries,omitempty"`
	// BlockedZones is a list of zone IDs that are blocked from being used by the provider.
	// +optional
	BlockedZones []string `json:"blockedZones,omitempty"`
}

// SourceControllerConfig is the configuration for the source controllers.
type SourceControllerConfig struct {
	// ConcurrentSyncs is the number of concurrent reconciliations for source controllers.
	// +optional
	ConcurrentSyncs *int `json:"concurrentSyncs,omitempty"`
	// SourceClass is the class value for sources.
	// +optional
	SourceClass *string `json:"sourceClass,omitempty"`
	// TargetClass is the class value for target DNSEntries.
	// +optional
	TargetClass *string `json:"targetClass,omitempty"`
	// TargetNamespace is the namespace for target DNSEntries.
	// +optional
	TargetNamespace *string `json:"targetNamespace,omitempty"`
	// TargetNamePrefix is the prefix for target DNSEntries object names.
	// +optional
	TargetNamePrefix *string `json:"targetNamePrefix,omitempty"`
	// TargetLabels are the labels to be added to target DNSEntries and DNSProviders.
	TargetLabels map[string]string `json:"targetLabels,omitempty"`
	// TargetClusterID is the cluster ID of the target cluster.
	// +optional
	TargetClusterID *string `json:"targetClusterID,omitempty"`
	// SourceClusterID is the cluster ID of the source cluster.
	// +optional
	SourceClusterID *string `json:"sourceClusterID,omitempty"`
	// DNSProviderReplication indicates whether DNSProvider replication from source to target cluster is enabled.
	// +optional
	DNSProviderReplication *bool `json:"dnsProviderReplication,omitempty"`
	// DNSProviderNamespaceRestriction restricts replicated shoot DNSProviders so that they can only be used by
	// source resources (e.g. DNSEntries, Services) in the same namespace where the original shoot DNSProvider was defined.
	// Only effective when dnsProviderReplication is enabled.
	// Also restricts DNSAnnotation resources to only reference objects in their own namespace.
	// +optional
	DNSProviderNamespaceRestriction *bool `json:"dnsProviderNamespaceRestriction,omitempty"`
}

const (
	// DefaultLockObjectNamespace is the default lock namespace for leader election.
	DefaultLockObjectNamespace = "kube-system"
	// DefaultLockObjectName is the default lock name for leader election.
	DefaultLockObjectName = "dns-controller-manager-controllers"
)
