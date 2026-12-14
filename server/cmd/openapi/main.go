// Command openapi writes the API's OpenAPI document, generated from the server's command registry, to
// the file named by its argument (or stdout): `make gen` writes api/openapi.yaml with it.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/chaordic-io/crm/server/internal/app"
	"github.com/chaordic-io/crm/server/internal/httpapi"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) > 1 {
		_, _ = fmt.Fprintln(stderr, "usage: openapi [output file]")
		return 2
	}
	spec, err := httpapi.Spec(app.Commands(nil))
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "openapi: %v\n", err)
		return 1
	}
	if len(args) == 0 {
		if _, err := stdout.Write(spec); err != nil {
			_, _ = fmt.Fprintf(stderr, "openapi: %v\n", err)
			return 1
		}
		return 0
	}
	if err := os.WriteFile(args[0], spec, 0o644); err != nil { //nolint:gosec // a committed, public document
		_, _ = fmt.Fprintf(stderr, "openapi: %v\n", err)
		return 1
	}
	return 0
}
