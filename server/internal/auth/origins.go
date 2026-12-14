package auth

import (
	"net"
	"net/url"
	"strings"

	"github.com/chaordic-io/crm/server/internal/config"
)

// Origins knows where each workspace is served: the host a request names its workspace by, and the
// origin links in emails point to (docs/SPEC.md §4.6). Hosted, a workspace is the subdomain
// <slug>.<BaseDomain>, served over HTTPS. Self-hosted (SingleWorkspace set), every request is for
// that one workspace and links use PublicURL.
type Origins config.LinkOrigin

// ErrNoOrigin is an Origins that cannot build a link: no base domain, and no single workspace with a
// public URL (config.ErrNoLinkOrigin).
var ErrNoOrigin = config.ErrNoLinkOrigin

// Validate refuses Origins that cannot build a link (config.LinkOrigin.Validate). crmd's newAuth calls
// it before building the service, so links never silently become relative.
func (o Origins) Validate() error {
	return config.LinkOrigin(o).Validate() //nolint:wrapcheck // the same rule, answered as config states it (ErrNoOrigin)
}

// Slug returns the slug of the workspace a request's Host header names: the single workspace in
// self-hosting mode, otherwise the one label in front of the base domain (the port, if any, is
// ignored). ok is false when the host names no workspace.
func (o Origins) Slug(host string) (slug string, ok bool) {
	if o.SingleWorkspace != "" {
		return o.SingleWorkspace, true
	}
	base := hostname(o.BaseDomain)
	h := strings.ToLower(hostname(host))
	label, found := strings.CutSuffix(h, "."+base)
	if !found || base == "" || !config.ValidSlug(label) {
		return "", false
	}
	return label, true
}

// hostname is host without its port.
func hostname(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		return h
	}
	return host
}

// Origin is where the workspace with this slug is served: https://<slug>.<BaseDomain> hosted, the
// public URL in self-hosting mode (which config's checkMode and Validate require there; crmd's newAuth
// calls Validate before building the service).
func (o Origins) Origin(slug string) string {
	if o.SingleWorkspace != "" {
		return strings.TrimRight(o.PublicURL, "/")
	}
	return "https://" + slug + "." + o.BaseDomain
}

// Secure reports whether the workspaces are served over HTTPS, so cookies are Secure: always when
// hosted; in self-hosting mode unless the public URL is http:// (local use).
func (o Origins) Secure() bool {
	u, err := url.Parse(o.Origin("x"))
	return err != nil || u.Scheme != "http"
}

// Link is a link into the workspace's web app: the page at path, with the token in the fragment
// (#token=…), which browsers send to no server and put in no Referer header.
func (o Origins) Link(slug, path, token string) string {
	return o.Origin(slug) + path + "#token=" + token
}

// DefaultFrom is the sender of emails when the SMTP URL names none: no-reply@ the host links point to.
func (o Origins) DefaultFrom() string {
	u, err := url.Parse(o.Origin("x"))
	host := "localhost"
	if err == nil && u.Hostname() != "" {
		host = u.Hostname()
	}
	if o.SingleWorkspace == "" {
		host = hostname(o.BaseDomain)
	}
	return "no-reply@" + host
}

// The pages links open (built by the web app).
const (
	AcceptInvitePath  = "/accept-invite"
	ResetPasswordPath = "/reset-password"
	SetPasswordPath   = "/set-password"
)
