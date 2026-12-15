package cluster

import (
	"flag"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

func newFlagSet(t *testing.T, args ...string) (*flag.FlagSet, *Options) {
	t.Helper()
	options := &Options{}
	fs := flag.NewFlagSet("bridge", flag.ContinueOnError)
	options.AddFlags(fs)
	fs.String("k8s-mode", "in-cluster", "")
	for _, name := range []string{"k8s-mode-off-cluster-endpoint", "user-auth", "user-settings-location", "base-address", "custom-product-name", "custom-logo-file"} {
		fs.String(name, "", "")
	}
	require.NoError(t, fs.Parse(args))
	return fs, options
}

func testKubeconfig(t *testing.T) string {
	return writeKubeconfig(t,
		&clientcmdapi.Cluster{Server: "https://k3s.lan:6443"}, &clientcmdapi.AuthInfo{Token: "t"})
}

func TestConnectDefaultsUnsetFlags(t *testing.T) {
	t.Setenv("KUBERNETES_SERVICE_HOST", "")
	t.Setenv("KUBECONFIG", testKubeconfig(t))
	fs, options := newFlagSet(t, "--base-address=https://console.lan")

	connection, err := options.Connect(fs)
	require.NoError(t, err)
	require.NotNil(t, connection)
	require.Equal(t, "off-cluster", fs.Lookup("k8s-mode").Value.String())
	require.Equal(t, "disabled", fs.Lookup("user-auth").Value.String())
	require.Equal(t, "https://console.lan", fs.Lookup("base-address").Value.String())
}

func TestConnectLeavesOtherModesAlone(t *testing.T) {
	t.Setenv("KUBECONFIG", testKubeconfig(t))

	t.Run("in cluster", func(t *testing.T) {
		t.Setenv("KUBERNETES_SERVICE_HOST", "10.43.0.1")
		fs, options := newFlagSet(t)
		connection, err := options.Connect(fs)
		require.NoError(t, err)
		require.Nil(t, connection)
	})
	t.Run("manual off-cluster", func(t *testing.T) {
		t.Setenv("KUBERNETES_SERVICE_HOST", "")
		fs, options := newFlagSet(t, "--k8s-mode=off-cluster", "--k8s-mode-off-cluster-endpoint=https://x:6443")
		connection, err := options.Connect(fs)
		require.NoError(t, err)
		require.Nil(t, connection)
		require.Empty(t, fs.Lookup("user-auth").Value.String())
	})
}

func TestConnectErrors(t *testing.T) {
	t.Setenv("KUBERNETES_SERVICE_HOST", "")

	t.Run("conflicting flags", func(t *testing.T) {
		fs, options := newFlagSet(t, "--kubeconfig="+testKubeconfig(t), "--k8s-mode=in-cluster")
		_, err := options.Connect(fs)
		require.ErrorContains(t, err, "cannot be combined")
	})
	t.Run("no kubeconfig", func(t *testing.T) {
		t.Setenv("KUBECONFIG", filepath.Join(t.TempDir(), "missing"))
		fs, options := newFlagSet(t)
		_, err := options.Connect(fs)
		require.ErrorContains(t, err, "no kubeconfig found")
	})
}
