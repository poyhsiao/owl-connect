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

const kintoneDefaultBaseURL = "https://%s.kintone.com"

type kintoneCredential struct {
	APIKey    string         `json:"apiKey"`
	Subdomain string         `json:"subdomain"`
	Values    map[string]any `json:"values"`
	Metadata  map[string]any `json:"metadata"`
}

// kintoneExecutor implements the Kintone User API directory actions.
type kintoneExecutor struct {
	client  *http.Client
	baseURL string
}

func NewKintoneExecutor() *kintoneExecutor {
	return &kintoneExecutor{client: http.DefaultClient}
}

func (e *kintoneExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := kintoneParseCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = "https://" + credential.Subdomain + ".kintone.com"
	}

	var path string
	query := url.Values{}
	switch req.ActionID {
	case "kintone.list_users", "kintone.list_departments", "kintone.list_groups":
		if err := kintoneDirectoryQuery(req.Input, query); err != nil {
			return nil, err
		}
		switch req.ActionID {
		case "kintone.list_users":
			path = "/v1/users.json"
		case "kintone.list_departments":
			path = "/v1/organizations.json"
		default:
			path = "/v1/groups.json"
		}
	case "kintone.get_user_departments":
		code, err := providers.ProviderInputString(req.Input, "code")
		if err != nil {
			return nil, err
		}
		path = "/v1/user/organizations.json"
		query.Set("code", code)
	case "kintone.get_user_groups":
		code, err := providers.ProviderInputString(req.Input, "code")
		if err != nil {
			return nil, err
		}
		path = "/v1/user/groups.json"
		query.Set("code", code)
	case "kintone.get_user_services":
		path = "/v1/users/services.json"
		if codes, ok := req.Input["codes"].([]any); ok {
			for index, item := range codes {
				code, ok := item.(string)
				if !ok || code == "" {
					return nil, contract.Errorf(contract.ErrInvalidInput, "codes must contain non-empty strings.")
				}
				query.Set("codes["+strconv.Itoa(index)+"]", code)
			}
		} else if req.Input["codes"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "codes must be an array.")
		}
		if err := kintoneOffsetSize(req.Input, query); err != nil {
			return nil, err
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": "Bearer " + credential.APIKey, "Accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	if status < 200 || status >= 300 {
		return nil, kintoneStatusError(raw, status, credential.APIKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Kintone returned an invalid payload.")
	}

	switch req.ActionID {
	case "kintone.list_users":
		items, err := kintoneObjectArray(object, "users")
		if err != nil {
			return nil, err
		}
		users := make([]any, 0, len(items))
		for _, item := range items {
			users = append(users, kintoneNormalizeUser(item))
		}
		return map[string]any{"users": users}, nil
	case "kintone.list_departments":
		items, err := kintoneObjectArray(object, "organizations")
		if err != nil {
			return nil, err
		}
		departments := make([]any, 0, len(items))
		for _, item := range items {
			departments = append(departments, kintoneNormalizeDirectory(item))
		}
		return map[string]any{"departments": departments}, nil
	case "kintone.list_groups":
		items, err := kintoneObjectArray(object, "groups")
		if err != nil {
			return nil, err
		}
		groups := make([]any, 0, len(items))
		for _, item := range items {
			groups = append(groups, kintoneNormalizeDirectory(item))
		}
		return map[string]any{"groups": groups}, nil
	case "kintone.get_user_departments":
		items, err := kintoneObjectArray(object, "organizationTitles")
		if err != nil {
			return nil, err
		}
		titles := make([]any, 0, len(items))
		for _, item := range items {
			organization, ok := item["organization"].(map[string]any)
			if !ok {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, "Kintone organizationTitles item is missing organization.")
			}
			var title any
			if rawTitle := item["title"]; rawTitle != nil {
				record, ok := rawTitle.(map[string]any)
				if !ok {
					return nil, providers.ProviderStatusError(http.StatusBadGateway, "Kintone organizationTitles item has an invalid title.")
				}
				title = kintoneNormalizeDirectory(record)
			}
			titles = append(titles, map[string]any{
				"organization": kintoneNormalizeDirectory(organization),
				"title":        title,
				"raw":          item,
			})
		}
		return map[string]any{"organizationTitles": titles}, nil
	case "kintone.get_user_groups":
		items, err := kintoneObjectArray(object, "groups")
		if err != nil {
			return nil, err
		}
		groups := make([]any, 0, len(items))
		for _, item := range items {
			groups = append(groups, kintoneNormalizeDirectory(item))
		}
		return map[string]any{"groups": groups}, nil
	default:
		items, err := kintoneObjectArray(object, "users")
		if err != nil {
			return nil, err
		}
		users := make([]any, 0, len(items))
		for _, item := range items {
			services, ok := item["services"].([]any)
			if !ok {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, "Kintone response is missing services.")
			}
			for _, service := range services {
				if _, ok := service.(string); !ok {
					return nil, providers.ProviderStatusError(http.StatusBadGateway, "Kintone services item is invalid.")
				}
			}
			users = append(users, map[string]any{
				"code":     kintoneNullableString(item["code"]),
				"services": services,
				"raw":      item,
			})
		}
		return map[string]any{"users": users}, nil
	}
}

func kintoneParseCredential(credentials string) (kintoneCredential, error) {
	var credential kintoneCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The Kintone Connection credential must be JSON with an apiKey.")
	}
	if strings.TrimSpace(credential.APIKey) == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The Kintone Connection credential needs an apiKey.")
	}
	if credential.Subdomain == "" {
		credential.Subdomain, _ = credential.Values["subdomain"].(string)
	}
	if credential.Subdomain == "" {
		credential.Subdomain, _ = credential.Metadata["subdomain"].(string)
	}
	subdomain := strings.ToLower(strings.TrimSpace(credential.Subdomain))
	if !kintoneValidSubdomain(subdomain) {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "subdomain must be a valid Kintone subdomain.")
	}
	credential.Subdomain = subdomain

	return credential, nil
}

func kintoneValidSubdomain(value string) bool {
	if value == "" || len(value) > 63 || strings.HasPrefix(value, "-") || strings.HasSuffix(value, "-") {
		return false
	}
	for _, char := range value {
		if !((char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') || char == '-') {
			return false
		}
	}

	return true
}

func kintoneDirectoryQuery(input map[string]any, query url.Values) error {
	ids, hasIDs := input["ids"]
	codes, hasCodes := input["codes"]
	if hasIDs && hasCodes {
		return contract.Errorf(contract.ErrInvalidInput, "ids and codes cannot both be provided.")
	}
	if hasIDs {
		items, ok := ids.([]any)
		if !ok {
			return contract.Errorf(contract.ErrInvalidInput, "ids must be an array.")
		}
		for index, item := range items {
			value, ok, err := providers.ProviderOptionalInt(map[string]any{"v": item}, "v")
			if err != nil || !ok || value < 1 {
				return contract.Errorf(contract.ErrInvalidInput, "ids must contain positive integers.")
			}
			query.Set("ids["+strconv.Itoa(index)+"]", strconv.Itoa(value))
		}
	}
	if hasCodes {
		items, ok := codes.([]any)
		if !ok {
			return contract.Errorf(contract.ErrInvalidInput, "codes must be an array.")
		}
		for index, item := range items {
			text, ok := item.(string)
			if !ok || text == "" {
				return contract.Errorf(contract.ErrInvalidInput, "codes must contain non-empty strings.")
			}
			query.Set("codes["+strconv.Itoa(index)+"]", text)
		}
	}

	return kintoneOffsetSize(input, query)
}

func kintoneOffsetSize(input map[string]any, query url.Values) error {
	if offset, ok, err := providers.ProviderOptionalInt(input, "offset"); err != nil {
		return err
	} else if ok {
		if offset < 0 {
			return contract.Errorf(contract.ErrInvalidInput, "offset must be non-negative.")
		}
		query.Set("offset", strconv.Itoa(offset))
	}
	if size, ok, err := providers.ProviderOptionalInt(input, "size"); err != nil {
		return err
	} else if ok {
		if size < 1 || size > 100 {
			return contract.Errorf(contract.ErrInvalidInput, "size must be between 1 and 100.")
		}
		query.Set("size", strconv.Itoa(size))
	}

	return nil
}

func kintoneObjectArray(object map[string]any, field string) ([]map[string]any, error) {
	items, ok := object[field].([]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Kintone response is missing "+field+".")
	}
	result := make([]map[string]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Kintone "+field+" item is invalid.")
		}
		result = append(result, record)
	}

	return result, nil
}

func kintoneNullableString(value any) any {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return nil
	}
}

func kintoneNormalizeUser(item map[string]any) map[string]any {
	return map[string]any{
		"id":    kintoneNullableString(item["id"]),
		"code":  kintoneNullableString(item["code"]),
		"name":  kintoneNullableString(item["name"]),
		"email": kintoneNullableString(item["email"]),
		"valid": providers.ProviderNullableBool(item["valid"]),
		"raw":   item,
	}
}

func kintoneNormalizeDirectory(item map[string]any) map[string]any {
	return map[string]any{
		"id":          kintoneNullableString(item["id"]),
		"code":        kintoneNullableString(item["code"]),
		"name":        kintoneNullableString(item["name"]),
		"description": kintoneNullableString(item["description"]),
		"raw":         item,
	}
}

func kintoneStatusError(raw []byte, status int, secret string) error {
	message := ""
	if value, err := providers.ProviderJSONValue(raw); err == nil {
		if object, ok := value.(map[string]any); ok {
			for _, field := range []string{"message", "code"} {
				if text, _ := object[field].(string); text != "" {
					message = text
					break
				}
			}
		} else if text, ok := value.(string); ok {
			message = text
		}
	}
	if message == "" {
		message = "Kintone request failed with HTTP " + strconv.Itoa(status)
	}

	return providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
}
