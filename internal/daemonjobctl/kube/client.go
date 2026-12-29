// Copyright 2026 berquerant.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package kube

import (
	"context"
	"fmt"
	"io"

	daemonjobv1 "github.com/berquerant/daemonjob/api/v1"
	"github.com/berquerant/daemonjob/internal/daemonjobctl"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	"k8s.io/client-go/kubernetes"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// ConnectionOptions configures how daemonjobctl connects to a Kubernetes cluster.
type ConnectionOptions struct {
	// Kubeconfig overrides the default kubeconfig path resolution (KUBECONFIG / ~/.kube/config).
	Kubeconfig string
	// Context overrides the current-context from kubeconfig.
	Context string
	// Namespace overrides the namespace resolved from kubeconfig context (falling back to "default").
	Namespace string
}

// PodLogOpener abstracts pod log streaming for testability.
type PodLogOpener interface {
	OpenLogStream(ctx context.Context, namespace, podName string, opts *corev1.PodLogOptions) (io.ReadCloser, error)
}

// Clients bundles Kubernetes clients used by online daemonjobctl commands.
type Clients struct {
	Client           client.WithWatch
	Logs             PodLogOpener
	DefaultNamespace string
}

// ClientFactory builds Clients from ConnectionOptions.
type ClientFactory func(opts ConnectionOptions) (*Clients, error)

// ResolveNamespace returns the effective namespace, preferring explicit override over
// contextNamespace and finally daemonjobctl.DefaultNamespace.
func (o ConnectionOptions) ResolveNamespace(contextNamespace string) string {
	if o.Namespace != "" {
		return o.Namespace
	}
	if contextNamespace != "" {
		return contextNamespace
	}
	return daemonjobctl.DefaultNamespace
}

// NewScheme constructs a runtime.Scheme registered with core Kubernetes types and daemonjob v1 CRDs.
func NewScheme() *runtime.Scheme {
	scheme := runtime.NewScheme()
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(daemonjobv1.AddToScheme(scheme))
	return scheme
}

// NewClients loads kubeconfig using clientcmd rules and builds controller-runtime and pod-log clients.
// Offline commands must never invoke this function.
func NewClients(opts ConnectionOptions) (*Clients, error) {
	loadingRules := clientcmd.NewDefaultClientConfigLoadingRules()
	if opts.Kubeconfig != "" {
		loadingRules.ExplicitPath = opts.Kubeconfig
	}

	overrides := &clientcmd.ConfigOverrides{}
	if opts.Context != "" {
		overrides.CurrentContext = opts.Context
	}
	if opts.Namespace != "" {
		overrides.Context.Namespace = opts.Namespace
	}

	clientConfig := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loadingRules, overrides)
	restCfg, err := clientConfig.ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("load kubeconfig: %w", err)
	}

	ctxNS, _, err := clientConfig.Namespace()
	if err != nil {
		ctxNS = ""
	}
	ns := opts.ResolveNamespace(ctxNS)

	return NewClientsFromRESTConfig(restCfg, ns)
}

// NewClientsFromRESTConfig constructs Clients from an already-resolved rest.Config.
func NewClientsFromRESTConfig(restCfg *rest.Config, defaultNamespace string) (*Clients, error) {
	if defaultNamespace == "" {
		defaultNamespace = daemonjobctl.DefaultNamespace
	}
	scheme := NewScheme()
	c, err := client.NewWithWatch(restCfg, client.Options{Scheme: scheme})
	if err != nil {
		return nil, fmt.Errorf("create kubernetes client: %w", err)
	}

	cs, err := kubernetes.NewForConfig(restCfg)
	if err != nil {
		return nil, fmt.Errorf("create kubernetes clientset: %w", err)
	}

	return &Clients{
		Client:           c,
		Logs:             &clientsetLogOpener{clientset: cs},
		DefaultNamespace: defaultNamespace,
	}, nil
}

type clientsetLogOpener struct {
	clientset kubernetes.Interface
}

func (o *clientsetLogOpener) OpenLogStream(ctx context.Context, namespace, podName string, opts *corev1.PodLogOptions) (io.ReadCloser, error) {
	return o.clientset.CoreV1().Pods(namespace).GetLogs(podName, opts).Stream(ctx)
}
