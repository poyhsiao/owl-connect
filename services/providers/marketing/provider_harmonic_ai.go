package marketing

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const harmonicAIAPIBaseURL = "https://api.harmonic.ai"

type harmonicAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHarmonicAIExecutor() *harmonicAIExecutor {
	return &harmonicAIExecutor{client: http.DefaultClient, baseURL: harmonicAIAPIBaseURL}
}

func (e *harmonicAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Harmonic.ai", providers.APIKeyHeader("apikey", ""))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	query := url.Values{}
	switch req.ActionID {
	case "harmonic_ai.enrich_company", "harmonic_ai.enrich_person":
		if req.ActionID == "harmonic_ai.enrich_company" {
			path = "/companies"
		} else {
			path = "/persons"
		}
		method = http.MethodPost
		for key, value := range req.Input {
			if text := harmonicAIScalar(value); text != "" {
				query.Set(key, text)
			}
		}
	case "harmonic_ai.get_enrichment_status":
		path = "/enrichment_status"
		harmonicAIAppendList(query, "ids", req.Input["ids"])
		harmonicAIAppendList(query, "urns", req.Input["urns"])
	case "harmonic_ai.get_company", "harmonic_ai.get_person":
		id, err := providers.ProviderInputString(req.Input, "id_or_urn")
		if err != nil {
			return nil, err
		}
		prefix := "/companies"
		if req.ActionID == "harmonic_ai.get_person" {
			prefix = "/persons"
		}
		path = prefix + "/" + providers.JSEncode(id)
		harmonicAIAppendList(query, "include_fields", req.Input["include_fields"])
	case "harmonic_ai.get_company_employees":
		id, err := providers.ProviderInputString(req.Input, "id_or_urn")
		if err != nil {
			return nil, err
		}
		path = "/companies/" + providers.JSEncode(id) + "/employees"
		for inputKey, queryKey := range map[string]string{
			"employee_group_type": "employee_group_type", "size": "size", "page": "page",
			"user_connection_status": "user_connection_status", "employee_status": "employee_status",
		} {
			if text := harmonicAIScalar(req.Input[inputKey]); text != "" {
				query.Set(queryKey, text)
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	responseHeaders := http.Header{}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target,
		Headers:        map[string]string{"apikey": secret, "accept": "application/json"},
		ResponseHeader: &responseHeaders,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, harmonicAIStatusError(status, providers.ProviderRedactKey(harmonicAIErrorMessage(payload, status), secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}

	switch req.ActionID {
	case "harmonic_ai.enrich_company", "harmonic_ai.enrich_person":
		record, _ := payload.(map[string]any)
		if record == nil {
			record = map[string]any{}
		}
		rawRecord := map[string]any{}
		for key, value := range record {
			rawRecord[key] = value
		}
		rawRecord["status"] = status
		if _, ok := record["entity_urn"].(string); ok {
			return map[string]any{"status": status, "entity": rawRecord, "raw": rawRecord}, nil
		}
		if _, ok := record["id"].(float64); ok {
			return map[string]any{"status": status, "entity": rawRecord, "raw": rawRecord}, nil
		}
		if _, ok := rawRecord["message"]; !ok {
			rawRecord["message"] = "Harmonic enrichment triggered"
		}
		enrichment := map[string]any{}
		for key, value := range rawRecord {
			enrichment[key] = value
		}
		return map[string]any{"status": status, "enrichment": enrichment, "raw": rawRecord}, nil
	case "harmonic_ai.get_enrichment_status":
		statuses, _ := payload.([]any)
		if statuses == nil {
			statuses = []any{}
		}
		return map[string]any{"statuses": statuses}, nil
	default:
		return payload, nil
	}
}

func harmonicAIAppendList(query url.Values, key string, value any) {
	items, ok := value.([]any)
	if !ok {
		return
	}
	for _, item := range items {
		if text := harmonicAIScalar(item); text != "" {
			query.Add(key, text)
		}
	}
}

func harmonicAIScalar(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case int:
		return fmt.Sprint(typed)
	case float64:
		return fmt.Sprint(int64(typed))
	case bool:
		return fmt.Sprint(typed)
	default:
		return providers.ProviderStringValue(value)
	}
}

func harmonicAIStatusError(status int, message string) error {
	switch status {
	case http.StatusTooManyRequests:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case http.StatusPaymentRequired:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func harmonicAIErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error", "detail", "note"} {
			if text, ok := record[key].(string); ok && text != "" {
				return text
			}
		}
	}

	return fmt.Sprintf("Harmonic.ai request failed with status %d", status)
}
