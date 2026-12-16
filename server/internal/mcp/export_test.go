package mcp

import (
	"log/slog"
	"net/http"
)

// AsData is asData, for the property tests of the external test package.
var AsData = asData

// Problems runs next behind the writer that turns the SDK's text/plain refusals into problems, as
// ServeHTTP does, for the tests of its failure branch.
func Problems(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pw := &problems{ResponseWriter: w}
		next.ServeHTTP(pw, r)
		pw.finish(r, log)
	})
}
