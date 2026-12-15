package cluster

import (
	"net"
	"net/url"
	"os"

	"k8s.io/client-go/rest"
	"k8s.io/klog/v2"
)

const dockerHostName = "host.docker.internal"

// containerHost is the name that reaches the machine running this container.
// Empty when not in a container, or when the container has no such name.
type containerHost string

func detectContainerHost() containerHost {
	if !inContainer() {
		return ""
	}
	if _, err := net.LookupHost(dockerHostName); err != nil {
		return ""
	}
	return dockerHostName
}

func inContainer() bool {
	for _, marker := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(marker); err == nil {
			return true
		}
	}
	return false
}

// reroute points a loopback endpoint at the container's host. k3d, kind and
// single-node k3s kubeconfigs all say 127.0.0.1 or 0.0.0.0, which inside a
// container is the container itself. TLS still verifies against the original
// name, because that is what the API server's certificate was issued for.
func (h containerHost) reroute(endpoint *url.URL, tlsConfig *rest.TLSClientConfig) {
	original := endpoint.Hostname()
	if h == "" || !isLoopback(original) {
		return
	}

	if port := endpoint.Port(); port != "" {
		endpoint.Host = net.JoinHostPort(string(h), port)
	} else {
		endpoint.Host = string(h)
	}
	if tlsConfig.ServerName == "" {
		tlsConfig.ServerName = original
	}
	klog.Infof("API server address %s is local to the Docker host, connecting via %s", original, endpoint.Host)
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsUnspecified())
}
