// Package api holds the OpenAPI document of the api process (D-27, NFR-OPS-06). Only
// tests import it: they check the document against the routes the api registers and
// the answers it gives. The devtools profile serves the same file in Swagger UI.
package api

import _ "embed"

// OpenAPI is openapi.yaml, the document.
//
//go:embed openapi.yaml
var OpenAPI []byte
