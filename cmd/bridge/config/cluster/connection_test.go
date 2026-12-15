package cluster

import (
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
	"k8s.io/client-go/util/cert"
)

// writeKubeconfig writes a kubeconfig with a single context called "test".
func writeKubeconfig(t *testing.T, cluster *clientcmdapi.Cluster, user *clientcmdapi.AuthInfo) string {
	t.Helper()
	config := clientcmdapi.NewConfig()
	config.Clusters["c"] = cluster
	config.AuthInfos["u"] = user
	config.Contexts["test"] = &clientcmdapi.Context{Cluster: "c", AuthInfo: "u"}
	config.CurrentContext = "test"
	path := filepath.Join(t.TempDir(), "config")
	require.NoError(t, clientcmd.WriteToFile(*config, path))
	return path
}

// newAPIServer stands in for a k3s API server: self-signed serving certificate,
// client certificate requested.
func newAPIServer(t *testing.T) (server *httptest.Server, caPEM []byte, clientCertificates *int) {
	t.Helper()
	count := 0
	server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count = len(r.TLS.PeerCertificates)
	}))
	server.StartTLS()
	t.Cleanup(server.Close)
	server.TLS.ClientAuth = 1 // tls.RequestClientCert
	caPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	return server, caPEM, &count
}

func get(connection *Connection) error {
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: connection.TLSConfig}}
	response, err := client.Get(connection.Endpoint.String())
	if err == nil {
		response.Body.Close()
	}
	return err
}

func TestLoadClientCertificateUser(t *testing.T) {
	server, caPEM, clientCertificates := newAPIServer(t)
	certPEM, keyPEM, err := cert.GenerateSelfSignedCertKey("system-admin", nil, nil)
	require.NoError(t, err)
	path := writeKubeconfig(t,
		&clientcmdapi.Cluster{Server: server.URL, CertificateAuthorityData: caPEM},
		&clientcmdapi.AuthInfo{ClientCertificateData: certPEM, ClientKeyData: keyPEM})

	connection, err := load(path, "", "")
	require.NoError(t, err)
	require.Nil(t, connection.TokenSource)
	require.Equal(t, "test", connection.ContextName)
	require.NoError(t, get(connection))
	require.NotZero(t, *clientCertificates, "client certificate should be presented")

	connection.DropCredentials()
	require.NoError(t, get(connection), "CA trust must survive dropping credentials")
	require.Zero(t, *clientCertificates, "client certificate must not be presented any more")
}

func TestLoadTokenUser(t *testing.T) {
	path := writeKubeconfig(t,
		&clientcmdapi.Cluster{Server: "https://k3s.lan:6443"},
		&clientcmdapi.AuthInfo{Token: "secret"})

	connection, err := load(path, "", "")
	require.NoError(t, err)
	token, err := connection.TokenSource.Token()
	require.NoError(t, err)
	require.Equal(t, "secret", token.AccessToken)
	require.Equal(t, "https://k3s.lan:6443", connection.PublicEndpoint)

	connection.DropCredentials()
	require.Nil(t, connection.TokenSource)
}

func TestLoadErrors(t *testing.T) {
	cluster := &clientcmdapi.Cluster{Server: "https://k3s.lan:6443"}

	t.Run("exec plugin", func(t *testing.T) {
		_, err := load(writeKubeconfig(t, cluster, &clientcmdapi.AuthInfo{Exec: &clientcmdapi.ExecConfig{
			APIVersion: "client.authentication.k8s.io/v1", Command: "aws", InteractiveMode: clientcmdapi.NeverExecInteractiveMode,
		}}), "", "")
		require.ErrorContains(t, err, `"aws" is not supported`)
	})
	t.Run("impersonation", func(t *testing.T) {
		_, err := load(writeKubeconfig(t, cluster, &clientcmdapi.AuthInfo{Token: "t", Impersonate: "bob"}), "", "")
		require.ErrorContains(t, err, "impersonation")
	})
	t.Run("unknown context", func(t *testing.T) {
		_, err := load(writeKubeconfig(t, cluster, &clientcmdapi.AuthInfo{Token: "t"}), "nope", "")
		require.ErrorContains(t, err, "nope")
	})
	t.Run("directory", func(t *testing.T) {
		_, err := load(t.TempDir(), "", "")
		require.ErrorContains(t, err, "is a directory")
	})
	t.Run("missing certificate file", func(t *testing.T) {
		_, err := load(writeKubeconfig(t, cluster, &clientcmdapi.AuthInfo{
			ClientCertificate: "/missing.crt", ClientKey: "/missing.key",
		}), "", "")
		require.Error(t, err)
		require.NotErrorIs(t, err, os.ErrInvalid)
	})
}

func TestReroute(t *testing.T) {
	tests := []struct {
		name, server, serverName string
		host                     containerHost
		wantEndpoint, wantName   string
	}{
		{"k3d", "https://0.0.0.0:41235", "", dockerHostName, "https://host.docker.internal:41235", "0.0.0.0"},
		{"k3s", "https://127.0.0.1:6443", "", dockerHostName, "https://host.docker.internal:6443", "127.0.0.1"},
		{"localhost without port", "https://localhost", "", dockerHostName, "https://host.docker.internal", "localhost"},
		{"explicit server name wins", "https://[::1]:6443", "kubernetes", dockerHostName, "https://host.docker.internal:6443", "kubernetes"},
		{"remote", "https://192.168.1.5:6443", "", dockerHostName, "https://192.168.1.5:6443", ""},
		{"not in a container", "https://127.0.0.1:6443", "", "", "https://127.0.0.1:6443", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			endpoint, err := url.Parse(tt.server)
			require.NoError(t, err)
			tlsConfig := &rest.TLSClientConfig{ServerName: tt.serverName}
			tt.host.reroute(endpoint, tlsConfig)
			require.Equal(t, tt.wantEndpoint, endpoint.String())
			require.Equal(t, tt.wantName, tlsConfig.ServerName)
		})
	}
}
