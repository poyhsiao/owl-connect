package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const gainsightNxtBaseURL = "https://api.gainsight.com"

type gainsightNxtCredential struct {
	APIKey  string `json:"apiKey"`
	BaseURL string `json:"baseUrl"`
}

type gainsightNxtExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGainsightNxtExecutor() *gainsightNxtExecutor {
	return &gainsightNxtExecutor{client: http.DefaultClient, baseURL: gainsightNxtBaseURL}
}

func (e *gainsightNxtExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := gainsightNxtResolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	apiOrigin := e.baseURL
	if apiOrigin == gainsightNxtBaseURL && credential.BaseURL != "" {
		apiOrigin = credential.BaseURL
	}
	headers := map[string]string{
		"accept":       "application/json",
		"content-type": "application/json",
		"Accesskey":    credential.APIKey,
	}

	var method, path string
	var query url.Values
	var body any
	switch req.ActionID {
	case "gainsight_nxt.insert_companies":
		records, ok := req.Input["records"].([]any)
		if !ok || len(records) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "records must be a non-empty array.")
		}
		method, path = http.MethodPost, "/v1/data/objects/Company"
		body = gainsightNxtCompact(map[string]any{"records": records, "lookups": req.Input["lookups"]})
	case "gainsight_nxt.update_companies":
		keys, err := gainsightNxtStringArray(req.Input, "keys")
		if err != nil {
			return nil, err
		}
		records, ok := req.Input["records"].([]any)
		if !ok || len(records) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "records must be a non-empty array.")
		}
		method, path = http.MethodPut, "/v1/data/objects/Company"
		query = url.Values{"keys": {strings.Join(keys, ",")}}
		body = gainsightNxtCompact(map[string]any{"records": records, "lookups": req.Input["lookups"]})
	case "gainsight_nxt.query_companies":
		selectFields, err := gainsightNxtStringArray(req.Input, "select")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/v1/data/objects/query/Company"
		body = gainsightNxtCompact(map[string]any{
			"select":  selectFields,
			"where":   gainsightNxtNormalizeWhere(req.Input["where"]),
			"orderBy": req.Input["orderBy"],
			"limit":   req.Input["limit"],
			"offset":  req.Input["offset"],
		})
	case "gainsight_nxt.delete_company":
		gsid, err := providers.ProviderInputString(req.Input, "gsid")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/v1/data/objects/Company/"+providers.JSEncode(gsid)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %q is not supported by gainsight_nxt.", req.ActionID)
	}

	requestURL := apiOrigin + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     requestURL,
		Headers: headers,
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	payload, err := providers.ProviderJSONObject(raw, "Gainsight NXT")
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	if status < 200 || status >= 300 || payload["result"] == false {
		return nil, providers.ProviderRedactError(gainsightNxtError(status, payload), credential.APIKey)
	}

	resultID := gainsightNxtNullableString(payload["requestId"])
	result := map[string]any{"result": payload["result"] == true, "requestId": resultID, "rawResponse": payload}
	switch req.ActionID {
	case "gainsight_nxt.insert_companies", "gainsight_nxt.update_companies":
		data, _ := payload["data"].(map[string]any)
		var records []any
		if data != nil {
			if data["records"] != nil {
				var ok bool
				records, ok = data["records"].([]any)
				if !ok {
					return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Gainsight NXT records must be an array."), credential.APIKey)
				}
				for _, record := range records {
					if _, ok := record.(map[string]any); !ok {
						return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Gainsight NXT record must be an object."), credential.APIKey)
					}
				}
			}
			if data["errors"] != nil {
				if _, ok := data["errors"].([]any); !ok {
					return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Gainsight NXT errors must be an array."), credential.APIKey)
				}
			}
		}
		count, _ := data["count"].(float64)
		result["data"] = map[string]any{"count": count, "records": records, "errors": gainsightNxtNullable(data["errors"])}
	case "gainsight_nxt.query_companies":
		records, ok := payload["data"].([]any)
		if payload["data"] != nil && !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Gainsight NXT records must be an array."), credential.APIKey)
		}
		for _, record := range records {
			if _, ok := record.(map[string]any); !ok {
				return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Gainsight NXT record must be an object."), credential.APIKey)
			}
		}
		if records == nil {
			records = []any{}
		}
		result["records"] = records
	case "gainsight_nxt.delete_company":
		result["data"] = gainsightNxtNullableString(payload["data"])
	}

	return result, nil
}

func gainsightNxtResolveCredential(raw string) (gainsightNxtCredential, error) {
	var credential gainsightNxtCredential
	if strings.TrimSpace(raw) == "" || json.Unmarshal([]byte(raw), &credential) != nil || strings.TrimSpace(credential.APIKey) == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The gainsight_nxt Connection credential must be JSON with an apiKey.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	base := strings.TrimSpace(credential.BaseURL)
	if base == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The gainsight_nxt Connection credential needs an https baseUrl.")
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.Fragment != "" || strings.Trim(parsed.Path, "/") != "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The gainsight_nxt Connection credential needs a clean https baseUrl.")
	}
	credential.BaseURL = parsed.Scheme + "://" + parsed.Host
	return credential, nil
}

func gainsightNxtCompact(fields map[string]any) map[string]any {
	out := make(map[string]any, len(fields))
	for key, value := range fields {
		if value == nil || value == "" {
			continue
		}
		out[key] = value
	}
	return out
}

func gainsightNxtStringArray(input map[string]any, field string) ([]string, error) {
	items, ok := input[field].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", field)
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s entries must be non-empty strings.", field)
		}
		values = append(values, strings.TrimSpace(text))
	}
	return values, nil
}

func gainsightNxtNormalizeWhere(value any) any {
	where, ok := value.(map[string]any)
	if !ok {
		return value
	}
	result := make(map[string]any, len(where))
	for key, item := range where {
		result[key] = item
	}
	if conditions, ok := where["conditions"].([]any); ok {
		normalized := make([]any, 0, len(conditions))
		for _, item := range conditions {
			condition, ok := item.(map[string]any)
			if !ok {
				normalized = append(normalized, item)
				continue
			}
			copy := make(map[string]any, len(condition))
			for key, field := range condition {
				copy[key] = field
			}
			for _, field := range []string{"name", "alias", "operator"} {
				text, err := providers.ProviderInputString(copy, field)
				if err != nil {
					return value
				}
				copy[field] = strings.TrimSpace(text)
			}
			normalized = append(normalized, copy)
		}
		result["conditions"] = normalized
	}
	if expression, ok := where["expression"]; ok {
		text, err := providers.ProviderInputString(map[string]any{"expression": expression}, "expression")
		if err != nil {
			return value
		}
		result["expression"] = strings.TrimSpace(text)
	}
	return result
}

func gainsightNxtNullable(value any) any {
	if value == nil {
		return nil
	}
	return value
}

func gainsightNxtNullableString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}
	return nil
}

func gainsightNxtErrorMessage(payload map[string]any) string {
	for _, key := range []string{"errorDesc", "error", "message", "errorMessage"} {
		if text, ok := payload[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	return ""
}

func gainsightNxtError(status int, payload map[string]any) error {
	message := gainsightNxtErrorMessage(payload)
	if status == http.StatusTooManyRequests {
		if message == "" {
			message = "gainsight_nxt rate limited"
		}
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status >= 400 {
		return providers.ProviderStatusError(status, message)
	}
	if message == "" {
		message = "gainsight_nxt request failed"
	}
	return providers.ProviderStatusError(http.StatusBadGateway, message)
}
