package services

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
)

const defillamaBaseURL = "https://pro-api.llama.fi"

// defillamaRoutesData is the upstream route table transcribed from
// _reference/src/providers/defillama/*-definitions.ts. The shared executor is
// driven by it instead of one switch case per action.
//
//go:embed defillama_routes.json
var defillamaRoutesData []byte

type defillamaParameter struct {
	Name string `json:"name"`
	In   string `json:"in"`
}

type defillamaFreeRoute struct {
	BaseURL string `json:"baseUrl"`
	Path    string `json:"path"`
}

type defillamaRoute struct {
	Path       string               `json:"path"`
	Parameters []defillamaParameter `json:"parameters"`
	Free       *defillamaFreeRoute  `json:"free"`
	Wrap       bool                 `json:"wrap"`
}

var (
	defillamaRouteTableOnce sync.Once
	defillamaRouteTable     map[string]defillamaRoute
)

func defillamaRoutes() map[string]defillamaRoute {
	defillamaRouteTableOnce.Do(func() {
		if err := json.Unmarshal(defillamaRoutesData, &defillamaRouteTable); err != nil {
			panic(fmt.Sprintf("defillama route metadata is invalid: %v", err))
		}
	})

	return defillamaRouteTable
}

// defillamaExecutor runs every DeFiLlama action from the shared route table.
type defillamaExecutor struct {
	client  *http.Client
	baseURL string
	routes  map[string]defillamaRoute
	// freeBaseURLs overrides free-route hosts in tests.
	freeBaseURLs map[string]string
}

func newDefillamaExecutor() *defillamaExecutor {
	return &defillamaExecutor{
		client:  http.DefaultClient,
		baseURL: defillamaBaseURL,
		routes:  defillamaRoutes(),
	}
}

func (e *defillamaExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	name, ok := strings.CutPrefix(req.ActionID, "defillama.")
	if !ok {
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	route, ok := e.routes[name]
	if !ok {
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	apiKey, err := defillamaAPIKey(req.Credentials)
	if err != nil {
		return nil, err
	}

	return e.request(ctx, route, req.Input, apiKey)
}

func (e *defillamaExecutor) request(ctx context.Context, route defillamaRoute, input map[string]any, apiKey string) (any, error) {
	baseURL, pathTemplate := e.baseURL, route.Path
	if apiKey == "" {
		if route.Free == nil {
			return nil, runtimeErr(ErrInvalidInput, "This DeFiLlama action requires an API plan key.")
		}
		baseURL, pathTemplate = e.freeBaseURL(route.Free.BaseURL), route.Free.Path
	}
	if strings.HasPrefix(pathTemplate, "/usage/") {
		pathTemplate = "/usage"
	}
	path, err := defillamaFillPath(pathTemplate, input)
	if err != nil {
		return nil, err
	}
	if apiKey != "" {
		path, err = defillamaCredentialPath(path, apiKey)
		if err != nil {
			return nil, err
		}
	}

	query := url.Values{}
	for _, parameter := range route.Parameters {
		if parameter.In != "query" {
			continue
		}
		value, ok := input[parameter.Name]
		if !ok || value == nil {
			continue
		}
		if entries, ok := value.([]any); ok {
			for _, entry := range entries {
				query.Add(parameter.Name, defillamaQueryValue(entry))
			}

			continue
		}
		query.Set(parameter.Name, defillamaQueryValue(value))
	}

	target := baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}

	raw, status, err := doProviderCall(ctx, e.client, providerCall{Method: http.MethodGet, URL: target})
	if err != nil {
		return nil, defillamaRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		return nil, defillamaStatusError(status, raw, apiKey)
	}
	if apiKey != "" {
		raw = []byte(defillamaRedactKey(string(raw), apiKey))
	}

	body, err := providerJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if route.Wrap {
		return map[string]any{"data": body}, nil
	}

	return body, nil
}

func (e *defillamaExecutor) freeBaseURL(baseURL string) string {
	if override, ok := e.freeBaseURLs[baseURL]; ok {
		return override
	}

	return baseURL
}

// defillamaAPIKey reads the optional api_key connection credential. An empty
// credential means the keyless public path.
func defillamaAPIKey(credentials string) (string, error) {
	if strings.TrimSpace(credentials) == "" {
		return "", nil
	}

	var credential struct {
		APIKey string `json:"apiKey"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", runtimeErr(ErrCredentialInvalid, "The DeFiLlama Connection credential must be JSON with an apiKey.")
	}

	return strings.TrimSpace(credential.APIKey), nil
}

// defillamaFillPath substitutes {name} placeholders with escaped input values.
func defillamaFillPath(template string, input map[string]any) (string, error) {
	parts := strings.Split(template, "/")
	for i, part := range parts {
		if len(part) < 2 || !strings.HasPrefix(part, "{") || !strings.HasSuffix(part, "}") {
			continue
		}
		name := part[1 : len(part)-1]
		value, ok := input[name]
		if !ok || value == nil {
			return "", runtimeErr(ErrInvalidInput, "%s is required.", name)
		}
		segment, err := defillamaEncodeSegment(value)
		if err != nil {
			return "", err
		}
		parts[i] = segment
	}

	return strings.Join(parts, "/"), nil
}

// defillamaEncodeSegment mirrors encodeSegment: dot segments are rejected so a
// path parameter cannot climb out of its route.
func defillamaEncodeSegment(value any) (string, error) {
	segment := defillamaStringValue(value)
	if segment == "." || segment == ".." {
		return "", runtimeErr(ErrInvalidInput, "Path parameters cannot be dot segments.")
	}

	return url.PathEscape(segment), nil
}

// defillamaCredentialPath puts the API key in the URL path, never a header.
func defillamaCredentialPath(path, apiKey string) (string, error) {
	segment, err := defillamaEncodeSegment(apiKey)
	if err != nil {
		return "", err
	}
	if path == "/usage" {
		return "/usage/" + segment, nil
	}

	return "/" + segment + path, nil
}

func defillamaQueryValue(value any) string {
	switch value.(type) {
	case map[string]any, []any:
		if raw, err := json.Marshal(value); err == nil {
			return string(raw)
		}
	}

	return defillamaStringValue(value)
}

func defillamaStringValue(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case bool:
		return strconv.FormatBool(v)
	case json.Number:
		return v.String()
	default:
		if raw, err := json.Marshal(v); err == nil {
			return string(raw)
		}

		return fmt.Sprint(v)
	}
}

func defillamaStatusError(status int, raw []byte, apiKey string) error {
	text := string(raw)
	var body any
	if err := json.Unmarshal(raw, &body); err == nil {
		if record, ok := body.(map[string]any); ok {
			code := defillamaOptionalString(record["code"])
			detail := defillamaOptionalString(record["message"])
			if detail == "" {
				detail = defillamaOptionalString(record["error"])
			}
			if errorRecord, ok := record["error"].(map[string]any); ok {
				if code == "" {
					code = defillamaOptionalString(errorRecord["code"])
				}
				if detail == "" {
					detail = defillamaOptionalString(errorRecord["message"])
				}
			}
			text = defillamaJoinDetail(code, detail, text)
		}
	} else if len(text) > 1000 {
		text = text[:1000]
	}
	if len(text) > 1000 {
		text = text[:1000]
	}

	message := defillamaRedactKey(fmt.Sprintf("DeFiLlama request failed (%d): %s", status, text), apiKey)

	return providerStatusError(status, message)
}

func defillamaJoinDetail(code, detail, fallback string) string {
	if detail == "" {
		detail = fallback
	}
	if code == "" {
		return detail
	}

	return code + ": " + detail
}

func defillamaOptionalString(value any) string {
	text, _ := value.(string)

	return text
}

// defillamaRedactKey removes the API key, raw or URL-escaped, from a message.
func defillamaRedactKey(message, apiKey string) string {
	if apiKey == "" {
		return message
	}
	for _, candidate := range []string{url.PathEscape(apiKey), url.QueryEscape(apiKey), apiKey} {
		if candidate != "" {
			message = strings.ReplaceAll(message, candidate, "[REDACTED]")
		}
	}

	return message
}

func defillamaRedactError(err error, apiKey string) error {
	if apiKey == "" {
		return err
	}

	var runtimeError *RuntimeError
	if errors.As(err, &runtimeError) && runtimeError != nil {
		redacted := *runtimeError
		redacted.Message = defillamaRedactKey(redacted.Message, apiKey)

		return &redacted
	}

	return runtimeErr(ErrProviderRequest, "%s", defillamaRedactKey(err.Error(), apiKey))
}
