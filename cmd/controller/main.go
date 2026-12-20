/*
Copyright 2026 berquerant.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package main

import (
	"crypto/tls"
	"errors"
	"flag"
	"os"

	// Import all Kubernetes client auth plugins (e.g. Azure, GCP, OIDC, etc.)
	// to ensure that exec-entrypoint and run can make use of them.
	_ "k8s.io/client-go/plugin/pkg/client/auth"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	"sigs.k8s.io/controller-runtime/pkg/metrics/filters"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook"

	daemonjobv1 "github.com/berquerant/daemonjob/api/v1"
	"github.com/berquerant/daemonjob/internal/controller"
	// +kubebuilder:scaffold:imports
)

var (
	scheme   = runtime.NewScheme()
	setupLog = ctrl.Log.WithName("setup")

	errInvalidBroadcastImage = errors.New("InvalidBroadcastImage")
	errInvalidBroadcastRole  = errors.New("InvalidBroadcastRole")
)

func init() {
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))

	utilruntime.Must(daemonjobv1.AddToScheme(scheme))
	// +kubebuilder:scaffold:scheme
}

type controllerConfig struct {
	metricsAddr              string
	metricsCertPath          string
	metricsCertName          string
	metricsCertKey           string
	webhookCertPath          string
	webhookCertName          string
	webhookCertKey           string
	enableLeaderElection     bool
	probeAddr                string
	secureMetrics            bool
	enableHTTP2              bool
	broadcastImageRepository string
	broadcastImageTag        string
	broadcastRole            string
	broadcastNodeRole        string
}

func parseFlags(
	fs *flag.FlagSet,
	args []string,
	getenv func(string) string,
) (*controllerConfig, zap.Options, error) {
	cfg := &controllerConfig{}
	fs.StringVar(&cfg.metricsAddr, "metrics-bind-address", "0", "The address the metrics endpoint binds to. "+
		"Use :8443 for HTTPS or :8080 for HTTP, or leave as 0 to disable the metrics service.")
	fs.StringVar(&cfg.probeAddr, "health-probe-bind-address", ":8081", "The address the probe endpoint binds to.")
	fs.BoolVar(&cfg.enableLeaderElection, "leader-elect", false,
		"Enable leader election for controller manager. "+
			"Enabling this will ensure there is only one active controller manager.")
	fs.BoolVar(&cfg.secureMetrics, "metrics-secure", true,
		"If set, the metrics endpoint is served securely via HTTPS. Use --metrics-secure=false to use HTTP instead.")
	fs.StringVar(&cfg.webhookCertPath, "webhook-cert-path", "", "The directory that contains the webhook certificate.")
	fs.StringVar(&cfg.webhookCertName, "webhook-cert-name", "tls.crt", "The name of the webhook certificate file.")
	fs.StringVar(&cfg.webhookCertKey, "webhook-cert-key", "tls.key", "The name of the webhook key file.")
	fs.StringVar(&cfg.metricsCertPath, "metrics-cert-path", "",
		"The directory that contains the metrics server certificate.")
	fs.StringVar(&cfg.metricsCertName, "metrics-cert-name", "tls.crt", "The name of the metrics server certificate file.")
	fs.StringVar(&cfg.metricsCertKey, "metrics-cert-key", "tls.key", "The name of the metrics server key file.")
	fs.BoolVar(&cfg.enableHTTP2, "enable-http2", false,
		"If set, HTTP/2 will be enabled for the metrics and webhook servers")
	fs.StringVar(&cfg.broadcastImageRepository, "broadcast-image-repository",
		getenv("BROADCAST_IMAGE_REPOSITORY"), "The repository of the broadcast container image.")
	fs.StringVar(&cfg.broadcastImageTag, "broadcast-image-tag",
		getenv("BROADCAST_IMAGE_TAG"), "The tag of the broadcast container image.")
	fs.StringVar(&cfg.broadcastRole, "broadcast-role",
		getenv("BROADCAST_ROLE"),
		"The name of the ClusterRole bound via RoleBinding for the broadcast container.")
	fs.StringVar(&cfg.broadcastNodeRole, "broadcast-node-role",
		getenv("BROADCAST_NODE_ROLE"),
		"The name of the ClusterRole bound via ClusterRoleBinding for node read access.")

	opts := zap.Options{
		Development: true,
	}
	opts.BindFlags(fs)
	if err := fs.Parse(args); err != nil {
		return nil, opts, err
	}
	return cfg, opts, nil
}

func (c *controllerConfig) validate() (string, error) {
	if c.broadcastImageRepository == "" {
		return "broadcast-image-repository should not be empty", errInvalidBroadcastImage
	}
	if c.broadcastImageTag == "" {
		return "broadcast-image-tag should not be empty", errInvalidBroadcastImage
	}
	if c.broadcastRole == "" {
		return "broadcast-role should not be empty", errInvalidBroadcastRole
	}
	if c.broadcastNodeRole == "" {
		return "broadcast-node-role should not be empty", errInvalidBroadcastRole
	}
	return "", nil
}

func (c *controllerConfig) broadcastImage() string {
	return c.broadcastImageRepository + ":" + c.broadcastImageTag
}

func buildTLSOpts(enableHTTP2 bool) []func(*tls.Config) {
	if enableHTTP2 {
		return nil
	}
	// If enable-http2 is false (the default), disable HTTP/2 to mitigate
	// HTTP/2 Stream Cancellation and Rapid Reset CVEs:
	// - https://github.com/advisories/GHSA-qppj-fm5r-hxr3
	// - https://github.com/advisories/GHSA-4374-p667-p6c8
	disableHTTP2 := func(c *tls.Config) {
		setupLog.Info("Disabling HTTP/2")
		c.NextProtos = []string{"http/1.1"}
	}
	return []func(*tls.Config){disableHTTP2}
}

func buildWebhookServer(cfg *controllerConfig, tlsOpts []func(*tls.Config)) webhook.Server {
	opts := webhook.Options{
		TLSOpts: tlsOpts,
	}
	if len(cfg.webhookCertPath) > 0 {
		setupLog.Info("Initializing webhook certificate watcher using provided certificates",
			"webhook-cert-path", cfg.webhookCertPath,
			"webhook-cert-name", cfg.webhookCertName,
			"webhook-cert-key", cfg.webhookCertKey)

		opts.CertDir = cfg.webhookCertPath
		opts.CertName = cfg.webhookCertName
		opts.KeyName = cfg.webhookCertKey
	}
	return webhook.NewServer(opts)
}

func buildMetricsServerOptions(cfg *controllerConfig, tlsOpts []func(*tls.Config)) metricsserver.Options {
	// Metrics endpoint is enabled in 'config/default/kustomization.yaml'.
	// More info:
	// - https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.24.1/pkg/metrics/server
	// - https://book.kubebuilder.io/reference/metrics.html
	opts := metricsserver.Options{
		BindAddress:   cfg.metricsAddr,
		SecureServing: cfg.secureMetrics,
		TLSOpts:       tlsOpts,
	}
	if cfg.secureMetrics {
		// FilterProvider protects the metrics endpoint with Kubernetes authn/authz.
		// RBAC is configured in 'config/rbac/kustomization.yaml'. More info:
		// https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.24.1/pkg/metrics/filters#WithAuthenticationAndAuthorization
		opts.FilterProvider = filters.WithAuthenticationAndAuthorization
	}
	// If no certificate is specified, controller-runtime generates self-signed certificates
	// for the metrics server. For production, supply cert-manager certificates via --metrics-cert-path.
	if len(cfg.metricsCertPath) > 0 {
		setupLog.Info("Initializing metrics certificate watcher using provided certificates",
			"metrics-cert-path", cfg.metricsCertPath,
			"metrics-cert-name", cfg.metricsCertName,
			"metrics-cert-key", cfg.metricsCertKey)

		opts.CertDir = cfg.metricsCertPath
		opts.CertName = cfg.metricsCertName
		opts.KeyName = cfg.metricsCertKey
	}
	return opts
}

func nodeMetadataTransform(obj any) (any, error) {
	node, ok := obj.(*corev1.Node)
	if !ok {
		return obj, nil
	}
	// Retain metadata only to reduce informer cache memory usage.
	return &corev1.Node{
		TypeMeta:   node.TypeMeta,
		ObjectMeta: node.ObjectMeta,
	}, nil
}

func registerControllers(mgr ctrl.Manager, cfg *controllerConfig) error {
	broadcastImage := cfg.broadcastImage()
	if err := (&controller.DaemonJobReconciler{
		Client:            mgr.GetClient(),
		Scheme:            mgr.GetScheme(),
		BroadcastImage:    broadcastImage,
		BroadcastRole:     cfg.broadcastRole,
		BroadcastNodeRole: cfg.broadcastNodeRole,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "Failed to create controller", "controller", "daemonjob")
		return err
	}
	if err := (&controller.DaemonCronJobReconciler{
		Client:            mgr.GetClient(),
		Scheme:            mgr.GetScheme(),
		BroadcastImage:    broadcastImage,
		BroadcastRole:     cfg.broadcastRole,
		BroadcastNodeRole: cfg.broadcastNodeRole,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "Failed to create controller", "controller", "daemoncronjob")
		return err
	}
	if err := (&controller.DaemonCronJobSetReconciler{
		Client: mgr.GetClient(),
		Scheme: mgr.GetScheme(),
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "Failed to create controller", "controller", "daemoncronjobset")
		return err
	}
	// +kubebuilder:scaffold:builder
	return nil
}

func main() {
	cfg, opts, err := parseFlags(flag.CommandLine, os.Args[1:], os.Getenv)
	if err != nil {
		os.Exit(2)
	}

	ctrl.SetLogger(zap.New(zap.UseFlagOptions(&opts)))

	if msg, err := cfg.validate(); err != nil {
		setupLog.Error(err, msg)
		os.Exit(1)
	}

	tlsOpts := buildTLSOpts(cfg.enableHTTP2)
	webhookServer := buildWebhookServer(cfg, tlsOpts)
	metricsServerOptions := buildMetricsServerOptions(cfg, tlsOpts)

	mgr, err := ctrl.NewManager(ctrl.GetConfigOrDie(), ctrl.Options{
		Scheme:                 scheme,
		Metrics:                metricsServerOptions,
		WebhookServer:          webhookServer,
		HealthProbeBindAddress: cfg.probeAddr,
		Cache: cache.Options{
			ByObject: map[client.Object]cache.ByObject{
				&corev1.Node{}: {
					Transform: nodeMetadataTransform,
				},
			},
		},
		LeaderElection:   cfg.enableLeaderElection,
		LeaderElectionID: "1e98011f.berquerant.github.io",
	})
	if err != nil {
		setupLog.Error(err, "Failed to start manager")
		os.Exit(1)
	}

	if err := registerControllers(mgr, cfg); err != nil {
		os.Exit(1)
	}

	if err := mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		setupLog.Error(err, "Failed to set up health check")
		os.Exit(1)
	}
	if err := mgr.AddReadyzCheck("readyz", healthz.Ping); err != nil {
		setupLog.Error(err, "Failed to set up ready check")
		os.Exit(1)
	}

	setupLog.Info("Starting manager")
	if err := mgr.Start(ctrl.SetupSignalHandler()); err != nil {
		setupLog.Error(err, "Failed to run manager")
		os.Exit(1)
	}
}
