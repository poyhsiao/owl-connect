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

const juniperMistDefaultBaseURL = "https://api.mist.com/api/v1"

var juniperMistAllowedOrigins = map[string]bool{
	"https://api.mist.com": true, "https://api.gc1.mist.com": true,
	"https://api.ac2.mist.com": true, "https://api.gc2.mist.com": true,
	"https://api.gc4.mist.com": true, "https://api.eu.mist.com": true,
	"https://api.gc3.mist.com": true, "https://api.ac6.mist.com": true,
	"https://api.gc6.mist.com": true, "https://api.ac5.mist.com": true,
	"https://api.gc5.mist.com": true, "https://api.gc7.mist.com": true,
}

// JuniperMistExecutor implements the Juniper Mist API actions.
type JuniperMistExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewJuniperMistExecutor() *JuniperMistExecutor {
	return &JuniperMistExecutor{Client: http.DefaultClient, BaseURL: juniperMistDefaultBaseURL}
}

func (e *JuniperMistExecutor) baseURL() string {
	if strings.TrimSpace(e.BaseURL) == "" {
		return juniperMistDefaultBaseURL
	}
	return strings.TrimRight(e.BaseURL, "/")
}

func (e *JuniperMistExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Juniper Mist", providers.APIKeyHeader("Authorization", "Token "))
	if err != nil {
		return nil, err
	}
	var credential struct {
		APIBaseURL string `json:"apiBaseUrl"`
	}
	_ = json.Unmarshal([]byte(req.Credentials), &credential)
	if _, err := juniperMistResolveBaseURL(credential.APIBaseURL); err != nil {
		return nil, err
	}

	action := strings.TrimPrefix(req.ActionID, "juniper_mist.")
	path, query, err := juniperMistRequest(action, req.Input)
	if err != nil {
		return nil, err
	}
	target := e.baseURL() + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	client := e.Client
	if client == nil {
		client = http.DefaultClient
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
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, juniperMistErrorMessage(payload)), apiKey)
	}
	switch action {
	case "get_self":
		return map[string]any{"self": juniperMistNormalizeSelf(payload)}, nil
	case "list_org_sites":
		items, err := juniperMistArray(payload, "sites")
		if err != nil {
			return nil, err
		}
		out := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Juniper Mist sites response item is not an object.")
			}
			out = append(out, map[string]any{
				"id": record["id"], "name": record["name"], "orgId": record["org_id"],
				"timezone": record["timezone"], "countryCode": record["country_code"],
				"address": record["address"], "latlng": record["latlng"], "raw": record,
			})
		}
		return map[string]any{"sites": out}, nil
	case "list_site_devices":
		items, err := juniperMistArray(payload, "devices")
		if err != nil {
			return nil, err
		}
		out := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Juniper Mist devices response item is not an object.")
			}
			out = append(out, map[string]any{
				"id": record["id"], "name": record["name"], "mac": record["mac"],
				"serial": record["serial"], "model": record["model"], "type": record["type"],
				"siteId": record["site_id"], "orgId": record["org_id"], "status": record["status"], "raw": record,
			})
		}
		return map[string]any{"devices": out}, nil
	}
	return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
}

func juniperMistResolveBaseURL(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return juniperMistDefaultBaseURL, nil
	}
	parsed, err := url.Parse(value)
	if err != nil || !juniperMistAllowedOrigins[parsed.Scheme+"://"+parsed.Host] ||
		(parsed.Path != "" && parsed.Path != "/api/v1" && parsed.Path != "/api/v1/") ||
		parsed.RawQuery != "" || parsed.Fragment != "" || parsed.User != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "Unsupported Juniper Mist API base URL: %s", value)
	}
	return strings.TrimRight(parsed.Scheme+"://"+parsed.Host, "/") + "/api/v1", nil
}

func juniperMistRequest(action string, input map[string]any) (string, url.Values, error) {
	switch action {
	case "get_self":
		return "/self", nil, nil
	case "list_org_sites":
		orgID, err := juniperMistID(input, "orgId")
		if err != nil {
			return "", nil, err
		}
		return "/orgs/" + orgID + "/sites", juniperMistQuery(input, "limit", "page"), nil
	case "list_site_devices":
		siteID, err := juniperMistID(input, "siteId")
		if err != nil {
			return "", nil, err
		}
		return "/sites/" + siteID + "/devices", juniperMistQuery(input, "type", "name", "limit", "page"), nil
	}
	return "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
}

func juniperMistID(input map[string]any, field string) (string, error) {
	id, err := providers.ProviderInputString(input, field)
	if err != nil {
		return "", err
	}
	if strings.ContainsAny(id, "/\\?#") || strings.Contains(id, "..") {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s contains invalid path characters.", field)
	}
	return url.PathEscape(id), nil
}

func juniperMistQuery(input map[string]any, keys ...string) url.Values {
	query := url.Values{}
	for _, key := range keys {
		switch value := input[key].(type) {
		case string:
			if value != "" {
				query.Set(key, value)
			}
		case int:
			query.Set(key, strconv.Itoa(value))
		case float64:
			query.Set(key, strconv.FormatFloat(value, 'f', -1, 64))
		}
	}
	return query
}

func juniperMistArray(payload any, field string) ([]any, error) {
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Juniper Mist %s response must be an array.", field)
	}
	return items, nil
}

func juniperMistNormalizeSelf(payload any) map[string]any {
	record, ok := payload.(map[string]any)
	if !ok {
		return map[string]any{"raw": payload}
	}
	privileges := []map[string]any{}
	if items, ok := record["privileges"].([]any); ok {
		for _, item := range items {
			if privilege, ok := item.(map[string]any); ok {
				privileges = append(privileges, privilege)
			}
		}
	}
	organizations := []any{}
	sites := []any{}
	for _, privilege := range privileges {
		if org, ok := privilege["org"].(map[string]any); ok {
			organizations = append(organizations, map[string]any{
				"id": org["id"], "name": juniperMistFirstString(org["name"], privilege["org_name"]),
			})
		}
		if site, ok := privilege["site"].(map[string]any); ok {
			sites = append(sites, map[string]any{
				"id": site["id"], "name": juniperMistFirstString(site["name"], privilege["site_name"]),
			})
		}
	}
	firstName := juniperMistNullableString(record["first_name"])
	lastName := juniperMistNullableString(record["last_name"])
	name := juniperMistNullableString(record["name"])
	if name == nil {
		parts := []string{}
		if firstName != nil {
			parts = append(parts, firstName.(string))
		}
		if lastName != nil {
			parts = append(parts, lastName.(string))
		}
		if len(parts) > 0 {
			name = strings.Join(parts, " ")
		}
	}
	id := juniperMistNullableString(record["admin_id"])
	if id == nil {
		id = juniperMistNullableString(record["id"])
	}
	return map[string]any{
		"id": id, "email": juniperMistNullableString(record["email"]),
		"firstName": firstName, "lastName": lastName, "name": name,
		"privileges": privileges, "organizations": organizations, "sites": sites, "raw": record,
	}
}

func juniperMistNullableString(value any) any {
	if text, ok := value.(string); ok && text != "" {
		return text
	}
	return nil
}

func juniperMistFirstString(values ...any) any {
	for _, value := range values {
		if text, ok := value.(string); ok && text != "" {
			return text
		}
	}
	return nil
}

func juniperMistErrorMessage(payload any) string {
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
