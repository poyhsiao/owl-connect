package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	bannerbearBaseURL     = "https://api.bannerbear.com"
	bannerbearSyncBaseURL = "https://sync.api.bannerbear.com"
)

// bannerbearExecutor implements the Bannerbear template and image actions.
type bannerbearExecutor struct {
	client  *http.Client
	baseURL string
	syncURL string
}

func NewBannerbearExecutor() *bannerbearExecutor {
	return &bannerbearExecutor{
		client:  http.DefaultClient,
		baseURL: bannerbearBaseURL,
		syncURL: bannerbearSyncBaseURL,
	}
}

func (e *bannerbearExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "bannerbear.get_auth", "bannerbear.list_templates", "bannerbear.get_template",
		"bannerbear.create_image_sync", "bannerbear.get_image":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Bannerbear", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if projectID := bannerbearCredentialProjectID(req.Credentials); projectID != "" && input["project_id"] == nil {
		cloned := make(map[string]any, len(input)+1)
		for name, value := range input {
			cloned[name] = value
		}
		cloned["project_id"] = projectID
		input = cloned
	}

	switch req.ActionID {
	case "bannerbear.get_auth":
		query := url.Values{}
		bannerbearStringQuery(query, input, "project_id", "project_id")
		payload, err := e.call(ctx, http.MethodGet, e.baseURL, "/v2/auth", query, nil, auth, secret)
		if err != nil {
			return nil, err
		}

		return bannerbearRecord(payload), nil
	case "bannerbear.list_templates":
		query := url.Values{}
		for _, name := range []string{"tag", "name"} {
			bannerbearStringQuery(query, input, name, name)
		}
		for _, name := range []string{"page", "limit"} {
			if err := bannerbearIntQuery(query, input, name); err != nil {
				return nil, err
			}
		}
		bannerbearStringQuery(query, input, "project_id", "project_id")
		bannerbearBoolQuery(query, input, "extended")
		payload, err := e.call(ctx, http.MethodGet, e.baseURL, "/v2/templates", query, nil, auth, secret)
		if err != nil {
			return nil, err
		}

		return map[string]any{"templates": bannerbearArray(payload, "templates")}, nil
	case "bannerbear.get_template":
		uid, err := providers.ProviderInputString(input, "uid")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		bannerbearStringQuery(query, input, "project_id", "project_id")
		bannerbearBoolQuery(query, input, "extended")
		payload, err := e.call(ctx, http.MethodGet, e.baseURL, "/v2/templates/"+providers.JSEncode(uid), query, nil, auth, secret)
		if err != nil {
			return nil, err
		}

		return map[string]any{"template": bannerbearRecord(payload)}, nil
	case "bannerbear.create_image_sync":
		template, err := providers.ProviderInputString(input, "template")
		if err != nil {
			return nil, err
		}
		modifications, ok := input["modifications"].([]any)
		if !ok || len(modifications) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "modifications must be a non-empty array.")
		}
		body := map[string]any{"template": template, "modifications": modifications}
		if transparent, ok := input["transparent"].(bool); ok {
			body["transparent"] = transparent
		}
		if renderPDF, ok := input["render_pdf"].(bool); ok {
			body["render_pdf"] = renderPDF
		}
		for _, name := range []string{"metadata", "project_id"} {
			if value := providers.ProviderOptionalString(input, name); value != "" {
				body[name] = value
			}
		}
		payload, err := e.call(ctx, http.MethodPost, e.syncURL, "/v2/images", nil, body, auth, secret)
		if err != nil {
			return nil, err
		}

		return map[string]any{"image": bannerbearRecord(payload)}, nil
	default: // bannerbear.get_image
		uid, err := providers.ProviderInputString(input, "uid")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		bannerbearStringQuery(query, input, "project_id", "project_id")
		payload, err := e.call(ctx, http.MethodGet, e.baseURL, "/v2/images/"+providers.JSEncode(uid), query, nil, auth, secret)
		if err != nil {
			return nil, err
		}

		return map[string]any{"image": bannerbearRecord(payload)}, nil
	}
}

func bannerbearCredentialProjectID(credentials string) string {
	var credential struct {
		ProjectID string `json:"projectId"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return ""
	}

	return strings.TrimSpace(credential.ProjectID)
}

func (e *bannerbearExecutor) call(ctx context.Context, method, baseURL, path string, query url.Values, body any, auth providers.APIKeyAuth, secret string) (any, error) {
	target := strings.TrimRight(baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(bannerbearErrorMessage(payload), secret)
		return nil, bannerbearStatusError(status, message)
	}

	return payload, nil
}

func bannerbearStringQuery(query url.Values, input map[string]any, inputName, queryName string) {
	if value := providers.ProviderOptionalString(input, inputName); value != "" {
		query.Set(queryName, value)
	}
}

func bannerbearIntQuery(query url.Values, input map[string]any, name string) error {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return err
	}
	if ok {
		query.Set(name, strconv.Itoa(value))
	}

	return nil
}

func bannerbearBoolQuery(query url.Values, input map[string]any, name string) {
	if value, ok := input[name].(bool); ok {
		query.Set(name, strconv.FormatBool(value))
	}
}

func bannerbearRecord(payload any) map[string]any {
	if record, ok := payload.(map[string]any); ok {
		return record
	}

	return map[string]any{}
}

func bannerbearArray(payload any, field string) []any {
	if items, ok := payload.([]any); ok {
		return items
	}
	if record, ok := payload.(map[string]any); ok {
		if items, ok := record[field].([]any); ok {
			return items
		}
	}

	return []any{}
}

func bannerbearErrorMessage(payload any) string {
	record, _ := payload.(map[string]any)
	for _, name := range []string{"message", "error"} {
		if text, ok := record[name].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	if errors, ok := record["errors"].([]any); ok {
		parts := make([]string, 0, len(errors))
		for _, item := range errors {
			parts = append(parts, providers.ProviderStringValue(item))
		}
		if len(parts) > 0 {
			return strings.Join(parts, ", ")
		}
	}

	return ""
}

func bannerbearStatusError(status int, message string) error {
	if strings.TrimSpace(message) == "" {
		message = "Bannerbear request failed with HTTP " + strconv.Itoa(status) + "."
	}
	switch status {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

// bannerbearProxy forwards caller requests to the Bannerbear API with the
// connection's API key.
type bannerbearProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
	syncURL string
}

func NewBannerbearProxy() *bannerbearProxy {
	return &bannerbearProxy{
		baseURL: bannerbearBaseURL,
		syncURL: bannerbearSyncBaseURL,
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		},
	}
}

func (p *bannerbearProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Bannerbear")
	if err != nil {
		return nil, err
	}
	projectID := bannerbearCredentialProjectID(req.Credentials)
	endpoint, err := contract.NormalizeProxyEndpoint(req.Path)
	if err != nil {
		return nil, err
	}
	baseURL := p.baseURL
	if req.Method == http.MethodPost && endpoint == "/v2/images" {
		baseURL = p.syncURL
		if projectID != "" {
			body := map[string]any{}
			if len(req.Body) > 0 {
				if err := json.Unmarshal(req.Body, &body); err != nil {
					return nil, contract.Errorf(contract.ErrInvalidInput, "The proxy request body must be a JSON object.")
				}
			}
			if body == nil {
				body = map[string]any{}
			}
			if body["project_id"] == nil {
				body["project_id"] = projectID
				req.Body, err = json.Marshal(body)
				if err != nil {
					return nil, contract.Errorf(contract.ErrInvalidInput, "The proxy request body is invalid.")
				}
			}
		}
	} else if projectID != "" && len(req.Query["project_id"]) == 0 {
		query := url.Values{}
		for name, values := range req.Query {
			query[name] = append([]string(nil), values...)
		}
		query.Set("project_id", projectID)
		req.Query = query
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Bannerbear Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
