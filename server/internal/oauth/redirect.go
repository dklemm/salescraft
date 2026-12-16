package oauth

import (
	"net"
	"net/url"
	"regexp"
	"strings"
)

// MaxURL is the longest client id, redirect URI or resource crmd takes.
const MaxURL = 2048

// MaxRedirectURIs is the most redirect URIs a client may register.
const MaxRedirectURIs = 10

// schemePattern is a URI scheme in its canonical lower case (RFC 3986 §3.1).
var schemePattern = regexp.MustCompile(`^[a-z][a-z0-9+.-]*$`)

// refusedSchemes are schemes no redirect may use: those a browser runs, shows or fetches in place
// rather than handing to an app.
var refusedSchemes = map[string]bool{
	"javascript": true, "data": true, "vbscript": true, "file": true, "about": true, "blob": true,
	"ftp": true, "ws": true, "wss": true, "mailto": true, "tel": true, "sms": true,
}

// CheckRedirectURI reports why a client may not register s as a redirect URI, or "" when it may: an
// absolute URI without a fragment or user information, of at most MaxURL bytes, that is https, http
// on a loopback host (a native app's local listener, RFC 8252 §7.3), or an app's own private-use
// scheme (RFC 8252 §7.1).
func CheckRedirectURI(s string) string {
	if s == "" || len(s) > MaxURL {
		return "a redirect URI is 1 to 2048 characters"
	}
	u, err := url.Parse(s)
	if err != nil || !u.IsAbs() {
		return "a redirect URI is an absolute URI"
	}
	if u.Fragment != "" || strings.Contains(s, "#") {
		return "a redirect URI has no fragment"
	}
	if u.User != nil {
		return "a redirect URI has no user information"
	}
	if !schemePattern.MatchString(u.Scheme) || refusedSchemes[u.Scheme] {
		return "a redirect URI is https, http on a loopback address, or an app's own scheme"
	}
	switch u.Scheme {
	case "https":
		if u.Hostname() == "" {
			return "an https redirect URI names a host"
		}
	case "http":
		if !loopbackHost(u.Hostname()) {
			return "an http redirect URI is on a loopback address (localhost, 127.0.0.1 or [::1]); use https otherwise"
		}
	}
	return ""
}

// loopbackHost reports whether a host names the machine itself: localhost or a loopback address.
func loopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// RedirectMatches reports whether given is the registered redirect URI: the same string, except that a
// loopback http redirect may name any port (RFC 8252 §7.3; the port of a native app's listener is only
// known when it asks).
func RedirectMatches(registered, given string) bool {
	if registered == given {
		return true
	}
	r, err1 := url.Parse(registered)
	g, err2 := url.Parse(given)
	if err1 != nil || err2 != nil || r.Scheme != "http" || g.Scheme != "http" || !loopbackHost(r.Hostname()) {
		return false
	}
	if CheckRedirectURI(given) != "" {
		return false
	}
	return r.Hostname() == g.Hostname() && r.EscapedPath() == g.EscapedPath() && r.RawQuery == g.RawQuery &&
		r.User == nil && g.User == nil && g.Fragment == "" && !strings.Contains(given, "#")
}

// matchRedirect is the redirect URI of the request among the client's: given, when it matches one of
// them; the only one, when given is empty and there is exactly one (RFC 6749 §3.1.2.3).
func matchRedirect(registered []string, given string) (string, bool) {
	if given == "" {
		if len(registered) == 1 {
			return registered[0], true
		}
		return "", false
	}
	for _, r := range registered {
		if RedirectMatches(r, given) {
			return given, true
		}
	}
	return "", false
}

// RedirectHost is the host a redirect URI sends the browser to, as the consent page shows it: the
// host of an http(s) URI, otherwise the scheme (an app's own).
func RedirectHost(s string) string {
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	if u.Scheme == "http" || u.Scheme == "https" {
		return u.Host
	}
	return u.Scheme + ":"
}

// withParams is the redirect URI with the parameters added to its query, keeping those it has.
func withParams(redirect string, params url.Values) string {
	u, err := url.Parse(redirect)
	if err != nil {
		return redirect // checked when it was registered; never reached
	}
	q := u.Query()
	for k, vs := range params {
		for _, v := range vs {
			if v != "" {
				q.Set(k, v)
			}
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}
