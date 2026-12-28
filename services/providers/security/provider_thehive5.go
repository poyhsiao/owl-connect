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

type thehive5Executor struct {
	client              *http.Client
	AllowPrivateNetwork bool
}

func NewTheHive5Executor() *thehive5Executor {
	return &thehive5Executor{client: http.DefaultClient, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

func (e *thehive5Executor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		APIKey  string `json:"apiKey"`
		BaseURL string `json:"baseUrl"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The TheHive 5 Connection credential must be JSON with an apiKey and baseUrl.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	baseURL, err := thehive5BaseURLValue(credential.BaseURL, e.AllowPrivateNetwork)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	path := ""
	notFoundAsInvalidInput := false
	var body any
	switch req.ActionID {
	case "thehive5.create_alert":
		method, path, body = http.MethodPost, "/api/v1/alert", input
	case "thehive5.get_alert":
		id, err := providers.ProviderInputString(input, "alertId")
		if err != nil {
			return nil, err
		}
		path, notFoundAsInvalidInput = "/api/v1/alert/"+providers.JSEncode(id), true
	case "thehive5.list_alerts":
		method, path, body = http.MethodPost, "/api/v1/query", thehive5Query(input, "listAlert")
	case "thehive5.create_case":
		method, path, body = http.MethodPost, "/api/v1/case", input
	case "thehive5.get_case":
		id, err := providers.ProviderInputString(input, "caseId")
		if err != nil {
			return nil, err
		}
		path, notFoundAsInvalidInput = "/api/v1/case/"+providers.JSEncode(id), true
	case "thehive5.list_cases":
		method, path, body = http.MethodPost, "/api/v1/query", thehive5Query(input, "listCase")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	headers := map[string]string{"Authorization": "Bearer " + secret}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: baseURL + path, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderErrorMessage(payload)
		if message == "" {
			message = "TheHive 5 request failed with HTTP " + http.StatusText(status)
		}
		if status == http.StatusNotFound && notFoundAsInvalidInput {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", providers.ProviderRedactKey(message, secret))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}

	switch req.ActionID {
	case "thehive5.create_alert", "thehive5.get_alert":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "TheHive 5 response is missing the alert object.")
		}
		return map[string]any{"alert": record}, nil
	case "thehive5.create_case", "thehive5.get_case":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "TheHive 5 response is missing the case object.")
		}
		return map[string]any{"case": record}, nil
	}

	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "TheHive 5 query response must be an entity array.")
	}
	limit := 100
	if value, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if ok {
		limit = value
	}
	offset := 0
	if value, ok, err := providers.ProviderOptionalInt(input, "offset"); err != nil {
		return nil, err
	} else if ok {
		offset = value
	}
	var nextOffset any
	if len(items) == limit {
		nextOffset = offset + len(items)
	}
	key := "alerts"
	if req.ActionID == "thehive5.list_cases" {
		key = "cases"
	}

	return map[string]any{key: items, "offset": offset, "limit": limit, "nextOffset": nextOffset}, nil
}

func thehive5Query(input map[string]any, name string) map[string]any {
	limit := 100
	if value, ok, err := providers.ProviderOptionalInt(input, "limit"); err == nil && ok {
		limit = value
	}
	offset := 0
	if value, ok, err := providers.ProviderOptionalInt(input, "offset"); err == nil && ok {
		offset = value
	}

	return map[string]any{
		"query": []any{
			map[string]any{"_name": name},
			map[string]any{"_name": "page", "from": offset, "to": offset + limit},
		},
	}
}

func thehive5BaseURLValue(value string, allowPrivate bool) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The TheHive 5 Connection credential needs baseUrl.")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The TheHive 5 Connection baseUrl must be an absolute http or https URL.")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Path != "" && parsed.Path != "/") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The TheHive 5 Connection baseUrl must be an instance root URL without path, query or credentials.")
	}
	if !allowPrivate {
		if parsed.Scheme != "https" {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The TheHive 5 Connection baseUrl must use HTTPS.")
		}
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The TheHive 5 Connection baseUrl must not target a private address.")
		}
	}

	return strings.TrimRight(parsed.Scheme+"://"+parsed.Host, "/"), nil
}
