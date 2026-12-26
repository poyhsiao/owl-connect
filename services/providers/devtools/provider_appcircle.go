package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	appcircleAPIBaseURL   = "https://api.appcircle.io"
	appcircleAuthTokenURL = "https://auth.appcircle.io/auth/v1/api-key/token"
)

type appcircleCredential struct {
	APIKey         string `json:"apiKey"`
	APIKeyName     string `json:"apiKeyName"`
	OrganizationID string `json:"organizationId"`
}

// appcircleExecutor implements the Appcircle organization and profile list
// actions. Appcircle API keys are exchanged for a short-lived access token.
type appcircleExecutor struct {
	client  *http.Client
	baseURL string
	authURL string
}

func NewAppcircleExecutor() *appcircleExecutor {
	return &appcircleExecutor{client: http.DefaultClient, baseURL: appcircleAPIBaseURL, authURL: appcircleAuthTokenURL}
}

func (e *appcircleExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var path string
	query := url.Values{}
	switch req.ActionID {
	case "appcircle.list_organizations":
		path = "/identity/v1/organizations"
		appcircleSetPositiveInt(query, "page", req.Input, "page")
		appcircleSetPositiveInt(query, "perPage", req.Input, "perPage")
		if search := providers.ProviderOptionalString(req.Input, "search"); search != "" {
			query.Set("search", search)
		}
	case "appcircle.list_build_profiles":
		path = "/build/v2/profiles"
		appcircleProfileQuery(query, req.Input)
	case "appcircle.list_distribution_profiles":
		path = "/distribution/v2/profiles"
		appcircleProfileQuery(query, req.Input)
	case "appcircle.list_enterprise_store_profiles":
		path = "/store/v2/profiles"
		appcircleProfileQuery(query, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	credential, err := appcircleReadCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	token, err := e.exchangeToken(ctx, credential)
	if err != nil {
		return nil, err
	}
	payload, err := e.get(ctx, token, path, query)
	if err != nil {
		return nil, err
	}

	if req.ActionID == "appcircle.list_organizations" {
		return appcircleOrganizationList(payload)
	}

	return appcircleProfileList(payload)
}

func appcircleProfileQuery(query url.Values, input map[string]any) {
	appcircleSetPositiveInt(query, "Page", input, "page")
	appcircleSetPositiveInt(query, "Size", input, "size")
	if search := providers.ProviderOptionalString(input, "search"); search != "" {
		query.Set("search", search)
	}
}

func appcircleSetPositiveInt(query url.Values, name string, input map[string]any, field string) {
	number, ok, err := providers.ProviderOptionalInt(input, field)
	if err == nil && ok && number > 0 {
		query.Set(name, strconv.Itoa(number))
	}
}

func (e *appcircleExecutor) exchangeToken(ctx context.Context, credential appcircleCredential) (string, error) {
	form := url.Values{}
	form.Set("name", credential.APIKeyName)
	form.Set("secret", credential.APIKey)
	if credential.OrganizationID != "" {
		form.Set("organizationId", credential.OrganizationID)
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.authURL,
		Form:   form,
		Headers: map[string]string{
			"accept": "application/json",
		},
	})
	if err != nil {
		return "", providers.ProviderRedactError(err, credential.APIKey)
	}
	payload, err := providers.ProviderJSONObject(raw, "Appcircle token")
	if err != nil {
		return "", err
	}
	if status < 200 || status >= 300 {
		return "", appcircleStatusError(status, payload, credential.APIKey)
	}
	token, _ := payload["access_token"].(string)
	token = strings.TrimSpace(token)
	if token == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Appcircle token response is missing access_token.")
	}

	return token, nil
}

func (e *appcircleExecutor) get(ctx context.Context, token, path string, query url.Values) (any, error) {
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": "Bearer " + token},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, token)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, appcircleStatusError(status, payload, token)
	}

	return payload, nil
}

func appcircleReadCredential(credentials string) (appcircleCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return appcircleCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Appcircle Connection has no api_key credential.")
	}
	var credential appcircleCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return appcircleCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Appcircle Connection credential must be JSON with an apiKey.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.APIKeyName = strings.TrimSpace(credential.APIKeyName)
	credential.OrganizationID = strings.TrimSpace(credential.OrganizationID)
	if credential.APIKey == "" {
		return appcircleCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Appcircle Connection credential needs an apiKey.")
	}
	if credential.APIKeyName == "" {
		return appcircleCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Appcircle Connection credential needs an apiKeyName.")
	}

	return credential, nil
}

func appcircleStatusError(status int, payload any, secret string) error {
	message := providers.ProviderRedactKey(appcircleErrorMessage(payload), secret)
	if message == "" {
		message = fmt.Sprintf("Appcircle request failed with status %d.", status)
	}
	switch {
	case status == http.StatusBadRequest:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func appcircleErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error_description", "error", "detail"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return ""
}

func appcircleOrganizationList(payload any) (any, error) {
	root, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Appcircle organization response must be an object.")
	}
	organizations, err := appcircleObjectArray(root["data"], "Appcircle organization response is missing data.")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"organizations": organizations,
		"page":          appcircleNullableInt(root["page"]),
		"perPage":       appcircleNullableInt(root["perPage"]),
		"total":         appcircleNullableInt(root["total"]),
	}, nil
}

func appcircleProfileList(payload any) (any, error) {
	if items, ok := payload.([]any); ok {
		profiles, err := appcircleObjectArray(items, "Appcircle profile response contains invalid data.")
		if err != nil {
			return nil, err
		}
		return map[string]any{"profiles": profiles, "page": nil, "size": nil, "totalCount": nil}, nil
	}
	root, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Appcircle profile response must be an object or array.")
	}
	nested, _ := root["data"].(map[string]any)
	var profilesValue any
	for _, candidate := range []any{
		root["profiles"], root["data"], root["items"], nested["profiles"], nested["data"],
	} {
		if items, ok := candidate.([]any); ok {
			profilesValue = items
			break
		}
	}
	profiles, err := appcircleObjectArray(profilesValue, "Appcircle profile response is missing a profile array.")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"profiles":   profiles,
		"page":       appcircleNullableInt(appcircleFirst(root["page"], nested["page"])),
		"size":       appcircleNullableInt(appcircleFirst(root["size"], root["perPage"], nested["size"])),
		"totalCount": appcircleNullableInt(appcircleFirst(root["totalCount"], root["total"], nested["totalCount"], nested["total"])),
	}, nil
}

func appcircleFirst(values ...any) any {
	for _, value := range values {
		if value != nil {
			return value
		}
	}

	return nil
}

func appcircleObjectArray(value any, message string) ([]map[string]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}
	result := make([]map[string]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
		}
		result = append(result, record)
	}

	return result, nil
}

func appcircleNullableInt(value any) any {
	switch typed := value.(type) {
	case float64:
		if typed == float64(int64(typed)) {
			return int64(typed)
		}
	case int:
		return int64(typed)
	}

	return nil
}
