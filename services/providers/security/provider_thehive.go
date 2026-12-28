package security

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

type thehiveExecutor struct {
	client *http.Client
}

func NewTheHiveExecutor() *thehiveExecutor {
	return &thehiveExecutor{client: http.DefaultClient}
}

func (e *thehiveExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		APIKey  string `json:"apiKey"`
		BaseURL string `json:"baseUrl"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The TheHive Connection credential must be JSON with an apiKey.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	baseURL, err := thehiveBaseURL(credential.BaseURL)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	method, path, body, key := thehiveRoute(req.ActionID, input)
	if path == "" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	for _, field := range thehiveRequired(req.ActionID) {
		if _, err := providers.ProviderInputString(input, field); err != nil {
			return nil, err
		}
	}
	headers := map[string]string{"accept": "application/json", "Authorization": "Bearer " + secret}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	payload, err := providers.ProviderRequestJSON(ctx, e.client, providers.ProviderCall{
		Method: method, URL: strings.TrimRight(baseURL, "/") + path, Body: body, Headers: headers,
	}, secret)
	if err != nil {
		return nil, err
	}
	if key == "alerts" || key == "cases" {
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "TheHive query response is not an entity array.")
		}
		limit, _, _ := providers.ProviderOptionalInt(input, "limit")
		if limit <= 0 {
			limit = 100
		}
		offset, _, _ := providers.ProviderOptionalInt(input, "offset")
		if offset < 0 {
			offset = 0
		}
		var nextOffset any
		if len(items) == limit {
			nextOffset = offset + len(items)
		}
		return map[string]any{key: items, "offset": offset, "limit": limit, "nextOffset": nextOffset}, nil
	}
	if _, ok := payload.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "TheHive response is missing the %s object.", key)
	}
	return map[string]any{key: payload}, nil
}

func thehiveBaseURL(value string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil || (parsed.Path != "" && parsed.Path != "/") {
		return "", contract.Errorf(contract.ErrInvalidInput, "baseUrl must be an http(s) TheHive instance root URL without credentials or a path.")
	}
	return strings.TrimRight(parsed.Scheme+"://"+parsed.Host, "/"), nil
}

func thehiveRoute(action string, input map[string]any) (string, string, any, string) {
	switch action {
	case "thehive.create_alert":
		return http.MethodPost, "/api/alert", input, "alert"
	case "thehive.get_alert":
		return http.MethodGet, "/api/alert/" + providers.JSEncode(providers.ProviderOptionalString(input, "alertId")), nil, "alert"
	case "thehive.list_alerts":
		return http.MethodPost, "/api/v1/query", thehivePageQuery(input, "listAlert"), "alerts"
	case "thehive.create_case":
		return http.MethodPost, "/api/case", input, "case"
	case "thehive.get_case":
		return http.MethodGet, "/api/case/" + providers.JSEncode(providers.ProviderOptionalString(input, "caseId")), nil, "case"
	case "thehive.list_cases":
		return http.MethodPost, "/api/v1/query", thehivePageQuery(input, "listCase"), "cases"
	}
	return "", "", nil, ""
}

func thehivePageQuery(input map[string]any, name string) map[string]any {
	limit, ok, err := providers.ProviderOptionalInt(input, "limit")
	if err != nil || !ok || limit <= 0 {
		limit = 100
	}
	offset, ok, err := providers.ProviderOptionalInt(input, "offset")
	if err != nil || !ok || offset < 0 {
		offset = 0
	}
	return map[string]any{"query": []any{
		map[string]any{"_name": name},
		map[string]any{"_name": "page", "from": offset, "to": offset + limit},
	}}
}

func thehiveRequired(action string) []string {
	switch action {
	case "thehive.create_alert":
		return []string{"type", "source", "sourceRef", "title", "description"}
	case "thehive.create_case":
		return []string{"title", "description"}
	case "thehive.get_alert":
		return []string{"alertId"}
	case "thehive.get_case":
		return []string{"caseId"}
	default:
		return nil
	}
}
