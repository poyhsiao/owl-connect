package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const filloutDefaultBaseURL = "https://api.fillout.com"

type filloutExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFilloutExecutor() *filloutExecutor {
	return &filloutExecutor{client: http.DefaultClient, baseURL: filloutDefaultBaseURL}
}

func (e *filloutExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Fillout", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "fillout.list_forms":
		path = "/v1/api/forms"
	case "fillout.get_form_metadata":
		id, err := providers.ProviderInputString(req.Input, "formId")
		if err != nil {
			return nil, err
		}
		path = "/v1/api/forms/" + providers.JSEncode(id)
	case "fillout.list_submissions":
		id, err := providers.ProviderInputString(req.Input, "formId")
		if err != nil {
			return nil, err
		}
		path = "/v1/api/forms/" + providers.JSEncode(id) + "/submissions"
		for key, value := range req.Input {
			if key == "formId" || value == nil {
				continue
			}
			query.Set(key, filloutScalar(value))
		}
	case "fillout.get_submission":
		id, err := providers.ProviderInputString(req.Input, "formId")
		if err != nil {
			return nil, err
		}
		submissionID, err := providers.ProviderInputString(req.Input, "submissionId")
		if err != nil {
			return nil, err
		}
		path = "/v1/api/forms/" + providers.JSEncode(id) + "/submissions/" + providers.JSEncode(submissionID)
		if value, ok := req.Input["includeEditLink"]; ok && value != nil {
			flag, isBool := value.(bool)
			if !isBool {
				return nil, contract.Errorf(contract.ErrInvalidInput, "includeEditLink must be a boolean.")
			}
			query.Set("includeEditLink", strconv.FormatBool(flag))
		}
	case "fillout.create_submissions":
		id, err := providers.ProviderInputString(req.Input, "formId")
		if err != nil {
			return nil, err
		}
		submissions, ok := req.Input["submissions"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "submissions must be an array.")
		}
		method, path = http.MethodPost, "/v1/api/forms/"+providers.JSEncode(id)+"/submissions"
		body = map[string]any{"submissions": submissions}
	case "fillout.delete_submission":
		id, err := providers.ProviderInputString(req.Input, "formId")
		if err != nil {
			return nil, err
		}
		submissionID, err := providers.ProviderInputString(req.Input, "submissionId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/v1/api/forms/"+providers.JSEncode(id)+"/submissions/"+providers.JSEncode(submissionID)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue, "Content-Type": "application/json"},
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(filloutErrorMessage(value), secret))
	}
	record, isRecord := value.(map[string]any)
	if !isRecord {
		record = map[string]any{}
	}

	switch req.ActionID {
	case "fillout.list_forms":
		return map[string]any{"forms": filloutRecordArray(value, "forms")}, nil
	case "fillout.get_form_metadata":
		return map[string]any{"form": record}, nil
	case "fillout.list_submissions":
		return map[string]any{
			"submissions": filloutRecordArray(record, "responses", "submissions"),
			"pagination": map[string]any{
				"totalResponses": filloutNonNegative(record["totalResponses"]),
				"pageCount":      filloutNonNegative(record["pageCount"]),
			},
		}, nil
	case "fillout.get_submission":
		submission, ok := record["submission"].(map[string]any)
		if !ok {
			submission = record
		}
		return map[string]any{"submission": submission}, nil
	case "fillout.create_submissions":
		return map[string]any{"submissions": filloutRecordArray(record, "submissions", "responses"), "raw": record}, nil
	default:
		submissionID := record["submissionId"]
		if submissionID == nil {
			submissionID = record["id"]
		}
		if submissionID == nil {
			submissionID = providers.ProviderOptionalString(req.Input, "submissionId")
		}
		return map[string]any{"deleted": true, "submissionId": submissionID, "raw": value}, nil
	}
}

func filloutScalar(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int:
		return strconv.Itoa(v)
	default:
		return ""
	}
}

func filloutRecordArray(source any, keys ...string) []any {
	if items, ok := source.([]any); ok {
		return items
	}
	record, ok := source.(map[string]any)
	if !ok {
		return []any{}
	}
	for _, key := range keys {
		if items, ok := record[key].([]any); ok {
			return items
		}
	}

	return []any{}
}

func filloutNonNegative(value any) float64 {
	switch v := value.(type) {
	case float64:
		if v >= 0 {
			return v
		}
	case int:
		if v >= 0 {
			return float64(v)
		}
	}

	return 0
}

func filloutErrorMessage(value any) string {
	switch payload := value.(type) {
	case string:
		return strings.TrimSpace(payload)
	case map[string]any:
		for _, key := range []string{"message", "error"} {
			if message, ok := payload[key].(string); ok && strings.TrimSpace(message) != "" {
				return strings.TrimSpace(message)
			}
		}
		if nested, ok := payload["error"].(map[string]any); ok {
			if message, ok := nested["message"].(string); ok && strings.TrimSpace(message) != "" {
				return strings.TrimSpace(message)
			}
		}
	}

	return ""
}
