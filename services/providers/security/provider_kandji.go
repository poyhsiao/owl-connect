package security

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

// KandjiExecutor implements the Kandji blueprint and user API actions.
type KandjiExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewKandjiExecutor() *KandjiExecutor {
	return &KandjiExecutor{Client: http.DefaultClient}
}

func (e *KandjiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Kandji", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	var credential struct {
		APIURL string `json:"apiUrl"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Kandji Connection credential must be JSON with an apiKey and apiUrl.")
	}
	if strings.TrimSpace(credential.APIURL) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Kandji Connection credential needs an apiUrl.")
	}
	if _, err := kandjiNormalizeAPIURL(credential.APIURL); err != nil {
		return nil, err
	}
	action := strings.TrimPrefix(req.ActionID, "kandji.")
	path, query, err := kandjiRequest(action, req.Input)
	if err != nil {
		return nil, err
	}
	baseURL := e.BaseURL
	if baseURL == "" {
		baseURL = credential.APIURL
	}
	client := e.Client
	if client == nil {
		client = http.DefaultClient
	}
	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, kandjiErrorMessage(payload)), apiKey)
	}
	return kandjiResult(action, payload)
}

func kandjiNormalizeAPIURL(value string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Scheme != "https" || (parsed.Path != "" && parsed.Path != "/") ||
		!(strings.HasSuffix(parsed.Hostname(), ".api.kandji.io") || strings.HasSuffix(parsed.Hostname(), ".api.eu.kandji.io")) ||
		len(parsed.Hostname()) <= len(".api.kandji.io") {
		return "", contract.Errorf(contract.ErrInvalidInput, "apiUrl must be a Kandji tenant API root URL.")
	}
	return parsed.Scheme + "://" + parsed.Host, nil
}

func kandjiRequest(action string, input map[string]any) (string, url.Values, error) {
	query := url.Values{}
	switch action {
	case "list_blueprints", "list_users":
		path := "/api/v1/blueprints"
		if action == "list_users" {
			path = "/api/v1/users"
			for _, pair := range [][2]string{
				{"email", "email"}, {"id", "id"}, {"integrationId", "integration_id"}, {"cursor", "cursor"},
			} {
				if value, ok := input[pair[0]].(string); ok && value != "" {
					query.Set(pair[1], value)
				}
			}
			if archived, ok := input["archived"].(bool); ok {
				query.Set("archived", strconv.FormatBool(archived))
			}
			if size, ok, err := providers.ProviderOptionalInt(input, "sizePerPage"); err != nil {
				return "", nil, err
			} else if ok {
				query.Set("sizePerPage", strconv.Itoa(size))
			}
		} else {
			for _, pair := range [][2]string{{"id", "id"}, {"name", "name"}} {
				if value, ok := input[pair[0]].(string); ok && value != "" {
					query.Set(pair[1], value)
				}
			}
			if idIn, ok := input["idIn"].([]any); ok {
				parts := make([]string, 0, len(idIn))
				for _, item := range idIn {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set("id__in", strings.Join(parts, ","))
			}
			for _, key := range []string{"limit", "offset"} {
				if value, ok, err := providers.ProviderOptionalInt(input, key); err != nil {
					return "", nil, err
				} else if ok {
					query.Set(key, strconv.Itoa(value))
				}
			}
		}
		return path, query, nil
	case "get_blueprint", "get_user":
		field, resource := "blueprintId", "blueprints"
		if action == "get_user" {
			field, resource = "userId", "users"
		}
		id, err := kandjiID(input, field)
		if err != nil {
			return "", nil, err
		}
		return "/api/v1/" + resource + "/" + id, nil, nil
	}
	return "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
}

func kandjiID(input map[string]any, field string) (string, error) {
	id, err := providers.ProviderInputString(input, field)
	if err != nil {
		return "", err
	}
	if strings.ContainsAny(id, "/\\?#") || strings.Contains(id, "..") {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s contains invalid path characters.", field)
	}
	return url.PathEscape(id), nil
}

func kandjiResult(action string, payload any) (any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Kandji response is not an object.")
	}
	pagination := map[string]any{"next": record["next"], "previous": record["previous"]}
	switch action {
	case "list_blueprints":
		return map[string]any{
			"count": record["count"], "pagination": pagination,
			"blueprints": kandjiNormalizeRecords(record["results"], "blueprint"),
		}, nil
	case "list_users":
		return map[string]any{
			"pagination": pagination, "users": kandjiNormalizeRecords(record["results"], "user"),
		}, nil
	case "get_blueprint":
		return map[string]any{"blueprint": kandjiNormalize(record, "blueprint")}, nil
	case "get_user":
		return map[string]any{"user": kandjiNormalize(record, "user")}, nil
	}
	return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
}

func kandjiNormalizeRecords(value any, kind string) []any {
	items, _ := value.([]any)
	out := make([]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			out = append(out, kandjiNormalize(record, kind))
		}
	}
	return out
}

func kandjiNormalize(record map[string]any, kind string) map[string]any {
	if kind == "blueprint" {
		return map[string]any{
			"id": record["id"], "name": record["name"], "type": record["type"],
			"description": record["description"], "computersCount": record["computers_count"], "raw": record,
		}
	}
	return map[string]any{
		"id": record["id"], "email": record["email"], "name": record["name"],
		"active": record["active"], "archived": record["archived"], "deviceCount": record["device_count"], "raw": record,
	}
}

func kandjiErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
		return ""
	}
	for _, key := range []string{"detail", "message", "error"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}
