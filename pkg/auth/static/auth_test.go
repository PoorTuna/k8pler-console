package static

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"

	"github.com/openshift/console/pkg/auth"
)

func newRequest(host, websocketOrigin string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/api/kubernetes/version", nil)
	req.Host = host
	if websocketOrigin != "" {
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", "websocket")
		req.Header.Set("Origin", websocketOrigin)
	}
	return req
}

func TestAmbientAuthenticatorRequestChecks(t *testing.T) {
	baseURL := &url.URL{Scheme: "https", Host: "console.lan"}
	tests := []struct {
		name, host, origin string
		allowed            bool
	}{
		{"base address", "console.lan", "", true},
		{"localhost, any port", "localhost:8080", "", true},
		{"loopback IP", "127.0.0.1:9000", "", true},
		{"IPv6 loopback", "[::1]:9000", "", true},
		{"rebound domain", "evil.example:9000", "", false},
		{"same-origin websocket", "localhost:9000", "http://localhost:9000", true},
		{"websocket behind a Host-rewriting proxy", "localhost:9000", "https://console.lan", true},
		{"cross-site websocket", "localhost:9000", "https://evil.example", false},
		{"websocket from another local port", "localhost:9000", "http://localhost:3000", false},
		{"websocket from a sandboxed frame", "localhost:9000", "null", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewAmbientAuthenticator(nil, baseURL).Authenticate(nil, newRequest(tt.host, tt.origin))
			if tt.allowed {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}

func TestStaticAuthenticatorAcceptsAnyHostButNotCrossSiteWebsockets(t *testing.T) {
	authenticator := NewStaticAuthenticator(auth.User{Token: "t"}, &url.URL{})

	user, err := authenticator.Authenticate(nil, newRequest("10.0.0.1:9000", "http://10.0.0.1:9000"))
	require.NoError(t, err)
	require.Equal(t, "t", user.Token)

	_, err = authenticator.Authenticate(nil, newRequest("10.0.0.1:9000", "https://evil.example"))
	require.Error(t, err)
}

type rotatingSource struct{ tokens []string }

func (r *rotatingSource) Token() (*oauth2.Token, error) {
	token := r.tokens[0]
	r.tokens = r.tokens[1:]
	return &oauth2.Token{AccessToken: token}, nil
}

func TestAmbientAuthenticatorFollowsTokenRotation(t *testing.T) {
	authenticator := NewAmbientAuthenticator(&rotatingSource{tokens: []string{"old", "new"}}, &url.URL{})
	for _, want := range []string{"old", "new"} {
		user, err := authenticator.Authenticate(nil, newRequest("localhost", ""))
		require.NoError(t, err)
		require.Equal(t, want, user.Token)
	}
}
