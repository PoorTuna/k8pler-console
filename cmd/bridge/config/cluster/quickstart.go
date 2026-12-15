package cluster

import (
	"errors"
	"flag"
	"fmt"
	"os"
)

// bundledLogoFile is where the container image ships the product logo.
const bundledLogoFile = "/opt/bridge/logo.png"

// Options are the kubeconfig flags.
type Options struct {
	Kubeconfig string
	Context    string
}

func (o *Options) AddFlags(fs *flag.FlagSet) {
	fs.StringVar(&o.Kubeconfig, "kubeconfig", "", "Path to a kubeconfig file. Connects to that cluster as the kubeconfig's user, without a login page. Defaults to $KUBECONFIG or ~/.kube/config when running outside a cluster with no --k8s-mode set.")
	fs.StringVar(&o.Context, "kubeconfig-context", "", "The kubeconfig context to use. Defaults to the current context.")
}

// Connect resolves the kubeconfig and fills in the flags the user left unset so
// that a kubeconfig alone is enough to run the console. It returns nil when the
// bridge should not use a kubeconfig (in-cluster, or a manual off-cluster setup).
func (o *Options) Connect(fs *flag.FlagSet) (*Connection, error) {
	explicitlySet := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { explicitlySet[f.Name] = true })

	requested := o.Kubeconfig != "" || o.Context != ""
	if requested && (explicitlySet["k8s-mode-off-cluster-endpoint"] || fs.Lookup("k8s-mode").Value.String() == "in-cluster" && explicitlySet["k8s-mode"]) {
		return nil, errors.New("--kubeconfig cannot be combined with --k8s-mode=in-cluster or --k8s-mode-off-cluster-endpoint")
	}
	if !requested && (explicitlySet["k8s-mode"] || explicitlySet["k8s-mode-off-cluster-endpoint"] || runningInCluster()) {
		return nil, nil
	}

	connection, err := Load(o.Kubeconfig, o.Context)
	if errors.Is(err, errNoKubeconfig) {
		return nil, fmt.Errorf("%w; pass --kubeconfig, set $KUBECONFIG, or with Docker mount one: -v ~/.kube/config:/kubeconfig:ro", err)
	}
	if err != nil {
		return nil, err
	}

	defaults := map[string]string{
		"k8s-mode":               "off-cluster",
		"user-auth":              "disabled",
		"user-settings-location": "localstorage",
		"base-address":           "http://localhost:9000",
		"custom-product-name":    "k8pler",
	}
	if _, err := os.Stat(bundledLogoFile); err == nil {
		defaults["custom-logo-file"] = bundledLogoFile
	}
	for name, value := range defaults {
		if explicitlySet[name] {
			continue
		}
		if err := fs.Set(name, value); err != nil {
			return nil, fmt.Errorf("failed to default --%s: %w", name, err)
		}
	}
	return connection, nil
}

func runningInCluster() bool {
	return os.Getenv("KUBERNETES_SERVICE_HOST") != ""
}
