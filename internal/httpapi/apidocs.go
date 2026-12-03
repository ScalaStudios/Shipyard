package httpapi

import (
	_ "embed"
	"net/http"
	"regexp"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

//go:embed openapi.yaml
var openapiYAML []byte

var (
	openapiOnce sync.Once
	openapiDoc  any
	openapiErr  error
)

func parsedOpenAPI() (any, error) {
	openapiOnce.Do(func() {
		openapiErr = yaml.Unmarshal(openapiYAML, &openapiDoc)
		if openapiErr == nil {
			annotatePermissions(openapiDoc)
		}
	})
	return openapiDoc, openapiErr
}

var pathParam = regexp.MustCompile(`\{[^}]+\}`)

func annotatePermissions(doc any) {
	root, _ := doc.(map[string]any)
	paths, _ := root["paths"].(map[string]any)
	byShape := map[string]string{}
	for path := range paths {
		byShape[pathParam.ReplaceAllString(path, "{}")] = path
	}
	for pattern, perm := range routePermissions {
		method, path, _ := strings.Cut(pattern, " ")
		item, _ := paths[byShape[pathParam.ReplaceAllString(path, "{}")]].(map[string]any)
		if op, ok := item[strings.ToLower(method)].(map[string]any); ok {
			op["x-required-permission"] = string(perm)
		}
	}
}

func (s *Server) handleOpenAPIYAML(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/yaml")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(openapiYAML)
}

func (s *Server) handleOpenAPIJSON(w http.ResponseWriter, _ *http.Request) {
	doc, err := parsedOpenAPI()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "invalid openapi spec")
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

const apiDocsHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Shipyard API</title>
</head>
<body>
<script id="api-reference" data-url="/api/v1/openapi.json"></script>
<script src="https://cdn.jsdelivr.net/npm/@scalar/api-reference@1.81.0/dist/browser/standalone.js" integrity="sha384-DXupxC0wR1MllQMEexwTowkgKaBvZGJuwz+TU+7cHC09aC+q5vPMiJS2TW3GWjPN" crossorigin="anonymous"></script>
</body>
</html>`

func (s *Server) handleAPIDocs(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src https://cdn.jsdelivr.net; style-src 'unsafe-inline' https://cdn.jsdelivr.net https://fonts.scalar.com; font-src https://cdn.jsdelivr.net https://fonts.scalar.com data:; img-src 'self' data: https:; connect-src 'self'; frame-ancestors 'none'")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(apiDocsHTML))
}
