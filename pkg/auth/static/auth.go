package static

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/gorilla/websocket"
	"golang.org/x/oauth2"
	"k8s.io/klog/v2"

	"github.com/openshift/console/pkg/auth"
	"github.com/openshift/console/pkg/auth/sessions"
)

// StaticAuthenticator runs every request as one fixed identity, with no login.
//
// With no login there is no session cookie either, so nothing but the checks in
// this file stops a malicious website open in the same browser from driving the
// console: see verifyHost and verifyWebsocketOrigin.
type StaticAuthenticator struct {
	// tokenSource is nil when the identity is a client certificate, which lives
	// in the proxy's TLS config instead.
	tokenSource oauth2.TokenSource
	baseURL     *url.URL
	checkHost   bool
}

// NewStaticAuthenticator authenticates every request with the same token.
func NewStaticAuthenticator(user auth.User, baseURL *url.URL) *StaticAuthenticator {
	return &StaticAuthenticator{
		tokenSource: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: user.Token}),
		baseURL:     baseURL,
	}
}

// NewAmbientAuthenticator authenticates every request with credentials the
// bridge found by itself: a kubeconfig user, or its own ServiceAccount. A nil
// tokenSource means a TLS client certificate does the job. Requests must be
// addressed to baseURL's host or to loopback.
func NewAmbientAuthenticator(tokenSource oauth2.TokenSource, baseURL *url.URL) *StaticAuthenticator {
	return &StaticAuthenticator{
		tokenSource: tokenSource,
		baseURL:     baseURL,
		checkHost:   true,
	}
}

func (s *StaticAuthenticator) Authenticate(w http.ResponseWriter, req *http.Request) (*auth.User, error) {
	if err := s.verifyHost(req); err != nil {
		klog.Warningf("request refused: %v", err)
		return nil, err
	}
	if err := s.verifyWebsocketOrigin(req); err != nil {
		klog.Warningf("request refused: %v", err)
		return nil, err
	}
	if s.tokenSource == nil {
		return &auth.User{}, nil
	}

	token, err := s.tokenSource.Token()
	if err != nil {
		return nil, fmt.Errorf("failed to get the static user's token: %w", err)
	}
	return &auth.User{Token: token.AccessToken}, nil
}

// verifyHost defeats DNS rebinding, where an attacker's domain is made to
// resolve to the console's address to get around the same-origin policy.
func (s *StaticAuthenticator) verifyHost(req *http.Request) error {
	if !s.checkHost {
		return nil
	}
	host := hostname(req.Host)
	if isLoopback(host) || strings.EqualFold(host, s.baseURL.Hostname()) {
		return nil
	}
	return fmt.Errorf("untrusted Host %q: set --base-address to the address the console is opened at (currently %q)", req.Host, s.baseURL)
}

// verifyWebsocketOrigin blocks cross-site websockets. Browsers don't apply the
// same-origin policy to them, and they are GETs, which skip CSRF verification;
// without this any website could open a shell in a pod.
func (s *StaticAuthenticator) verifyWebsocketOrigin(req *http.Request) error {
	if !websocket.IsWebSocketUpgrade(req) {
		return nil
	}
	origin := req.Header.Get("Origin")
	if origin == "" {
		return nil // Not a browser.
	}
	originURL, err := url.Parse(origin)
	if err != nil {
		return fmt.Errorf("invalid websocket Origin %q: %w", origin, err)
	}
	if strings.EqualFold(originURL.Host, req.Host) || s.isBaseOrigin(originURL) {
		return nil
	}
	return fmt.Errorf("cross-site websocket from Origin %q denied", origin)
}

func (s *StaticAuthenticator) isBaseOrigin(origin *url.URL) bool {
	return s.baseURL.Host != "" &&
		strings.EqualFold(origin.Host, s.baseURL.Host) &&
		origin.Scheme == s.baseURL.Scheme
}

func hostname(hostport string) string {
	return (&url.URL{Host: hostport}).Hostname()
}

func isLoopback(host string) bool {
	ip := net.ParseIP(host)
	return strings.EqualFold(host, "localhost") || ip != nil && ip.IsLoopback()
}

func (s *StaticAuthenticator) LoginFunc(w http.ResponseWriter, req *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
func (s *StaticAuthenticator) LogoutFunc(w http.ResponseWriter, req *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func (s *StaticAuthenticator) CallbackFunc(fn func(loginInfo sessions.LoginJSON, successURL string, w http.ResponseWriter)) func(w http.ResponseWriter, req *http.Request) {
	return func(w http.ResponseWriter, req *http.Request) { w.WriteHeader(http.StatusNoContent) }
}

func (s *StaticAuthenticator) GetOCLoginCommand() string            { return "" }
func (s *StaticAuthenticator) LogoutRedirectURL() string            { return "" }
func (s *StaticAuthenticator) GetSpecialURLs() auth.SpecialAuthURLs { return auth.SpecialAuthURLs{} }
