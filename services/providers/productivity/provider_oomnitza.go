package productivity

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

const oomnitzaValidationPath = "/api/v3/assets"

type oomnitzaExecutor struct {
	client       *http.Client
	baseURL      string
	allowPrivate bool
}

func NewOomnitzaExecutor() *oomnitzaExecutor {
	return &oomnitzaExecutor{client: http.DefaultClient, allowPrivate: providers.AllowPrivateNetwork()}
}

type oomnitzaCredential struct {
	APIKey  string `json:"apiKey"`
	BaseURL string `json:"baseUrl"`
}

func (e *oomnitzaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !oomnitzaActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential oomnitzaCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Oomnitza Connection credential must be JSON with an apiKey and baseUrl.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	if apiKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Oomnitza Connection credential needs an apiKey.")
	}
	baseURL, host, err := oomnitzaBaseURL(credential.BaseURL, e.allowPrivate, e.baseURL)
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	var path string
	switch req.ActionID {
	case "oomnitza.identify":
		return map[string]any{
			"baseUrl":            baseURL,
			"host":               host,
			"validationEndpoint": oomnitzaValidationPath,
		}, nil
	case "oomnitza.list_assets", "oomnitza.list_users":
		if req.ActionID == "oomnitza.list_assets" {
			path = "/api/v3/assets"
		} else {
			path = "/api/v3/users"
		}
		oomnitzaListQuery(query, req.Input)
	case "oomnitza.get_asset":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path = "/api/v3/assets/" + providers.JSEncode(id)
		oomnitzaGetQuery(query, req.Input)
	case "oomnitza.get_user":
		username, err := providers.ProviderInputString(req.Input, "username")
		if err != nil {
			return nil, err
		}
		path = "/api/v3/users/" + providers.JSEncode(username)
		oomnitzaGetQuery(query, req.Input)
	}

	target := baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization2": apiKey},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderErrorMessage(payload)
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		if message == "" {
			message = http.StatusText(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, apiKey)
	}

	switch req.ActionID {
	case "oomnitza.list_assets", "oomnitza.list_users":
		field := "assets"
		if req.ActionID == "oomnitza.list_users" {
			field = "users"
		}
		return oomnitzaListPayload(payload, field)
	case "oomnitza.get_asset", "oomnitza.get_user":
		field := "asset"
		if req.ActionID == "oomnitza.get_user" {
			field = "user"
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Oomnitza %s response must be an object.", field)
		}
		return map[string]any{field: record, "raw": payload}, nil
	default:
		return payload, nil
	}
}

var oomnitzaActionNames = map[string]bool{
	"oomnitza.identify":    true,
	"oomnitza.list_assets": true,
	"oomnitza.get_asset":   true,
	"oomnitza.list_users":  true,
	"oomnitza.get_user":    true,
}

func oomnitzaBaseURL(value string, allowPrivate bool, testBaseURL string) (string, string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Oomnitza Connection credential needs baseUrl.")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Oomnitza Connection baseUrl must be an HTTPS URL without credentials.")
	}
	if !allowPrivate {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Oomnitza Connection baseUrl must not target a private address.")
		}
	}
	if testBaseURL != "" {
		// Tests point the transport at a local fake server while keeping the
		// credential's public URL in identify output.
		return strings.TrimRight(testBaseURL, "/"), parsed.Hostname(), nil
	}
	return strings.TrimRight(parsed.Scheme+"://"+parsed.Host, "/"), parsed.Hostname(), nil
}

func oomnitzaListQuery(query url.Values, input map[string]any) {
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err == nil && ok {
		query.Set("limit", strconv.Itoa(limit))
	}
	if skip, ok, err := providers.ProviderOptionalInt(input, "skip"); err == nil && ok {
		query.Set("skip", strconv.Itoa(skip))
	}
	if filter := providers.ProviderOptionalString(input, "filter"); filter != "" {
		query.Set("filter", filter)
	}
	if sortBy := providers.ProviderOptionalString(input, "sortBy"); sortBy != "" {
		query.Set("sortby", sortBy)
	}
	if fields, ok, err := providers.ProviderOptionalStrings(input, "fields"); err == nil && ok {
		cleaned := make([]string, 0, len(fields))
		for _, field := range fields {
			if trimmed := strings.TrimSpace(field); trimmed != "" {
				cleaned = append(cleaned, trimmed)
			}
		}
		if len(cleaned) > 0 {
			query.Set("fields", strings.Join(cleaned, ","))
		}
	}
	if input["includeDeleted"] == true {
		query.Set("include_deleted", "1")
	}
}

func oomnitzaGetQuery(query url.Values, input map[string]any) {
	if input["includeDeleted"] == true {
		query.Set("include_deleted", "1")
	}
}

func oomnitzaListPayload(payload any, field string) (any, error) {
	var items []any
	switch typed := payload.(type) {
	case []any:
		items = typed
	case map[string]any:
		for _, key := range []string{field, "data", "items", "results"} {
			if array, ok := typed[key].([]any); ok {
				items = array
				break
			}
		}
		if items == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Oomnitza %s response is missing an array payload.", field)
		}
	default:
		return nil, contract.Errorf(contract.ErrProviderRequest, "Oomnitza %s response must be an array or object.", field)
	}
	normalized := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Oomnitza %s response must contain objects.", field)
		}
		normalized = append(normalized, record)
	}

	return map[string]any{field: normalized, "raw": payload}, nil
}
