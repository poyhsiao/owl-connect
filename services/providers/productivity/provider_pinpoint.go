package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

type pinpointExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPinpointExecutor() *pinpointExecutor {
	return &pinpointExecutor{client: http.DefaultClient}
}

type pinpointCredential struct {
	APIKey    string `json:"apiKey"`
	Subdomain string `json:"subdomain"`
}

func (e *pinpointExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential pinpointCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil ||
		strings.TrimSpace(credential.APIKey) == "" || strings.TrimSpace(credential.Subdomain) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Pinpoint Connection credential needs an apiKey and subdomain.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	subdomain := strings.ToLower(strings.TrimSpace(credential.Subdomain))
	if !pinpointValidSubdomain(subdomain) {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "Pinpoint subdomain must be a single account subdomain.")
	}
	resource, err := pinpointResource(req.ActionID)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := "/" + resource
	if strings.HasPrefix(req.ActionID, "pinpoint.get_") {
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		path += "/" + url.PathEscape(id)
	}
	query := pinpointQuery(input, resource)
	base := e.baseURL
	if base == "" {
		base = "https://" + subdomain + ".pinpointhq.com/api/v1"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     providers.ProviderURL(strings.TrimRight(base, "/"), path, query),
		Headers: map[string]string{"accept": "application/vnd.api+json", "x-api-key": secret},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := pinpointErrorMessage(raw)
		if message == "" {
			message = "Pinpoint request failed"
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Pinpoint returned malformed JSON.")
	}
	document, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Pinpoint response did not include JSON:API data.")
	}
	if _, ok := document["data"]; !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Pinpoint response did not include JSON:API data.")
	}
	return document, nil
}

func pinpointValidSubdomain(value string) bool {
	if len(value) < 1 || len(value) > 63 || strings.HasPrefix(value, "-") || strings.HasSuffix(value, "-") {
		return false
	}
	for _, r := range value {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-') {
			return false
		}
	}
	return true
}

func pinpointResource(action string) (string, error) {
	switch {
	case strings.HasSuffix(action, "job"), strings.HasSuffix(action, "jobs"):
		return "jobs", nil
	case strings.HasSuffix(action, "candidate"), strings.HasSuffix(action, "candidates"):
		return "candidates", nil
	case strings.HasSuffix(action, "application"), strings.HasSuffix(action, "applications"):
		return "applications", nil
	default:
		return "", contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func pinpointQuery(input map[string]any, resource string) url.Values {
	query := url.Values{}
	for inputKey, queryKey := range map[string]string{"page": "page[number]", "pageSize": "page[size]"} {
		if value, ok, err := providers.ProviderOptionalNumber(input, inputKey); err == nil && ok {
			query.Set(queryKey, providers.ProviderStringValue(value))
		}
	}
	pinpointAppendList(query, "include", input["include"])
	pinpointAppendList(query, "fields["+resource+"]", input["fields"])
	pinpointAppendList(query, "extra_fields["+resource+"]", input["extraFields"])
	pinpointAppendList(query, "sort", input["sort"])
	if includeTotal, ok, _ := providers.ProviderOptionalBool(input, "includeTotal"); ok && includeTotal {
		query.Set("stats[total]", "count")
	}
	if filters, ok := input["filters"].(map[string]any); ok {
		for name, value := range filters {
			key := "filter[" + name + "]"
			switch typed := value.(type) {
			case string:
				query.Set(key, typed)
			case bool:
				query.Set(key, providers.ProviderStringValue(typed))
			case float64:
				query.Set(key, providers.ProviderStringValue(typed))
			default:
				pinpointAppendList(query, key, value)
			}
		}
	}
	return query
}

func pinpointAppendList(query url.Values, key string, value any) {
	items, ok := value.([]any)
	if !ok {
		return
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			values = append(values, text)
		}
	}
	if len(values) > 0 {
		query.Set(key, strings.Join(values, ","))
	}
}

func pinpointErrorMessage(raw []byte) string {
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return ""
	}
	if errors, ok := payload["errors"].([]any); ok && len(errors) > 0 {
		if entry, ok := errors[0].(map[string]any); ok {
			for _, key := range []string{"detail", "title"} {
				if text, ok := entry[key].(string); ok && text != "" {
					return text
				}
			}
		}
	}
	if text, ok := payload["message"].(string); ok {
		return text
	}
	return ""
}
