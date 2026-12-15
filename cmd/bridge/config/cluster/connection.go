// Package cluster turns a kubeconfig into everything the bridge needs to talk
// to a remote API server: endpoint, TLS trust, and the kubeconfig user's
// credentials (a bearer token, or the client certificate k3s/k3d/kind issue).
package cluster

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net/url"
	"os"

	"golang.org/x/oauth2"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/transport"
)

var errNoKubeconfig = errors.New("no kubeconfig found, or it has no contexts")

// Connection is a resolved kubeconfig context.
type Connection struct {
	// Endpoint is the address the bridge dials.
	Endpoint *url.URL
	// PublicEndpoint is the server address as written in the kubeconfig. It
	// differs from Endpoint when a loopback address was rerouted.
	PublicEndpoint string
	// TLSConfig trusts the cluster's CA and carries the client certificate, if any.
	TLSConfig *tls.Config
	// TokenSource is nil when the user authenticates with a client certificate.
	TokenSource oauth2.TokenSource
	// ContextName is the kubeconfig context in use.
	ContextName string
}

// Load resolves a kubeconfig context. An empty path falls back to $KUBECONFIG
// and then ~/.kube/config; an empty contextName uses the current context.
func Load(path, contextName string) (*Connection, error) {
	return load(path, contextName, detectContainerHost())
}

func load(path, contextName string, host containerHost) (*Connection, error) {
	if err := rejectDirectory(path); err != nil {
		return nil, err
	}

	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	rules.ExplicitPath = path
	raw, err := rules.Load()
	if err != nil {
		return nil, fmt.Errorf("failed to read kubeconfig: %w", err)
	}
	if len(raw.Contexts) == 0 {
		return nil, errNoKubeconfig
	}
	if contextName == "" {
		contextName = raw.CurrentContext
	}

	overrides := &clientcmd.ConfigOverrides{CurrentContext: contextName}
	config, err := clientcmd.NewNonInteractiveClientConfig(*raw, contextName, overrides, rules).ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to use kubeconfig context %q: %w", contextName, err)
	}
	if err := rejectUnsupported(config); err != nil {
		return nil, fmt.Errorf("kubeconfig context %q: %w", contextName, err)
	}

	return newConnection(config, contextName, host)
}

func newConnection(config *rest.Config, contextName string, host containerHost) (*Connection, error) {
	endpoint, _, err := rest.DefaultServerUrlFor(config)
	if err != nil {
		return nil, fmt.Errorf("invalid server %q: %w", config.Host, err)
	}
	publicEndpoint := endpoint.String()
	host.reroute(endpoint, &config.TLSClientConfig)

	tlsConfig, err := rest.TLSConfigFor(config)
	if err != nil {
		return nil, fmt.Errorf("failed to load TLS settings for context %q (certificates referenced by path must be readable here; `kubectl config view --raw --flatten` inlines them): %w", contextName, err)
	}
	if tlsConfig == nil {
		tlsConfig = &tls.Config{}
	}

	return &Connection{
		Endpoint:       endpoint,
		PublicEndpoint: publicEndpoint,
		TLSConfig:      tlsConfig,
		TokenSource:    tokenSourceFor(config),
		ContextName:    contextName,
	}, nil
}

// DropCredentials keeps the endpoint and CA trust but forgets who the
// kubeconfig user is. This is mandatory when the console has its own login: the
// API server prefers a client certificate over a bearer token, so leaving it in
// place would run every logged-in user's requests as the kubeconfig user.
func (c *Connection) DropCredentials() {
	c.TokenSource = nil
	c.TLSConfig.Certificates = nil
	c.TLSConfig.GetClientCertificate = nil
}

func tokenSourceFor(config *rest.Config) oauth2.TokenSource {
	switch {
	case config.BearerTokenFile != "":
		return transport.NewCachedFileTokenSource(config.BearerTokenFile)
	case config.BearerToken != "":
		return oauth2.StaticTokenSource(&oauth2.Token{AccessToken: config.BearerToken})
	default:
		return nil
	}
}

// rejectDirectory catches the classic `docker run -v` mistake: Docker silently
// creates a directory when the file on the host side of a mount doesn't exist.
func rejectDirectory(path string) error {
	if path == "" {
		path = os.Getenv(clientcmd.RecommendedConfigPathEnvVar)
	}
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return fmt.Errorf("kubeconfig %q is a directory, not a file; if it is a Docker mount, the host path probably does not exist", path)
	}
	return nil
}

// rejectUnsupported fails on kubeconfig features the bridge can't honor, rather
// than silently connecting as somebody else.
func rejectUnsupported(config *rest.Config) error {
	const useToken = "create a ServiceAccount token and use that in the kubeconfig instead"
	switch {
	case config.ExecProvider != nil:
		return fmt.Errorf("exec credential plugin %q is not supported; %s", config.ExecProvider.Command, useToken)
	case config.AuthProvider != nil:
		return fmt.Errorf("auth provider %q is not supported; %s", config.AuthProvider.Name, useToken)
	case config.Username != "":
		return fmt.Errorf("basic auth is not supported; %s", useToken)
	case config.Impersonate.UserName != "":
		return errors.New("impersonation (`as`) is not supported")
	case config.Proxy != nil:
		return errors.New("`proxy-url` is not supported; set HTTPS_PROXY instead")
	}
	return nil
}
