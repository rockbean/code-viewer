// Access control for the HTTP server.
//
// By default the server listens on a loopback address and accepts requests from this
// machine only. Listening on any other address (a LAN address, or 0.0.0.0) requires an
// access token, and every /api request must then carry it. Without a token such a
// server does not start.
package main

import (
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
)

var (
	authToken    string // empty means no token: loopback only
	bindHost     string // host part of -addr
	bindPort     string // port part of -addr
	bindLoopback bool
)

var (
	errNeedToken = errors.New("监听到非本机地址时必须指定访问令牌：使用 -token 或环境变量 CV_TOKEN")
	errBadHost   = errors.New("请求地址不被允许：服务只接受启动时指定的地址")
	errBadToken  = errors.New("访问令牌无效或未提供")
)

// loopbackHost reports whether a host name or address refers to this machine only.
func loopbackHost(h string) bool {
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

// setupAuth records the listen address and the token. A non-loopback address without a token is refused.
func setupAuth(addr, token string) error {
	h, p, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	bindHost, bindPort = h, p
	bindLoopback = loopbackHost(h)
	authToken = token
	if !bindLoopback && token == "" {
		return errNeedToken
	}
	return nil
}

// allowedHost accepts this machine's own names. For a non-loopback listen address it
// also accepts that address, on the same port. A listen address of 0.0.0.0 or :: accepts
// any host name on that port, since the token then carries the protection.
func allowedHost(hostport string) bool {
	h, p, err := net.SplitHostPort(hostport)
	if err != nil {
		return false
	}
	if loopbackHost(h) {
		return true
	}
	if bindLoopback || p != bindPort {
		return false
	}
	return bindHost == "" || bindHost == "0.0.0.0" || bindHost == "::" || strings.EqualFold(h, bindHost)
}

// allowedOrigin accepts an http origin that is this machine, or the same host the request came to.
func allowedOrigin(origin, reqHost string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, reqHost) || localOrigin(origin)
}

// tokenOK checks the token from the Authorization header, or from the token query
// parameter (WebSocket connections cannot set headers). With no token configured, every request passes.
func tokenOK(r *http.Request) bool {
	if authToken == "" {
		return true
	}
	got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if got == "" {
		got = r.URL.Query().Get("token")
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(authToken)) == 1
}

// guard runs before every route. It refuses requests addressed to another host name
// (this stops DNS rebinding from a web page). Every /api request needs the token when one is set.
// The page itself is not protected: it carries no data, and it reads the token from its address.
func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowedHost(r.Host) {
			fail(w, http.StatusForbidden, errBadHost)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") && !tokenOK(r) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="code-viewer"`)
			fail(w, http.StatusUnauthorized, errBadToken)
			return
		}
		next.ServeHTTP(w, r)
	})
}
