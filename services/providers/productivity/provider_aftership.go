package productivity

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

const aftershipBaseURL = "https://api.aftership.com/tracking/2026-01"

type aftershipExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAftershipExecutor() *aftershipExecutor {
	return &aftershipExecutor{client: http.DefaultClient, baseURL: aftershipBaseURL}
}

func (e *aftershipExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "AfterShip", providers.APIKeyHeader("as-api-key", ""))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body map[string]any
	switch req.ActionID {
	case "aftership.create_tracking":
		method, path, body = http.MethodPost, "/trackings", aftershipCompact(req.Input)
	case "aftership.get_tracking":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path, query = "/trackings/"+url.PathEscape(id), aftershipSearch(req.Input, "id")
	case "aftership.update_tracking":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		method, path, body = http.MethodPut, "/trackings/"+url.PathEscape(id), aftershipCompact(req.Input, "id")
	case "aftership.delete_tracking":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/trackings/"+url.PathEscape(id)
	case "aftership.list_trackings":
		path, query = "/trackings", aftershipSearch(req.Input)
	case "aftership.retrack_tracking":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/trackings/"+url.PathEscape(id)+"/retrack"
	case "aftership.mark_tracking_completed":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/trackings/"+url.PathEscape(id)+"/mark-as-completed", aftershipCompact(req.Input, "id")
	case "aftership.list_couriers":
		path, query = "/couriers", aftershipSearch(req.Input)
	case "aftership.detect_couriers":
		if _, err := providers.ProviderInputString(req.Input, "tracking_number"); err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/couriers/detect", aftershipCompact(req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	payload, err := e.request(ctx, auth, secret, method, path, query, body, false)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "aftership.create_tracking", "aftership.get_tracking", "aftership.update_tracking", "aftership.delete_tracking", "aftership.retrack_tracking", "aftership.mark_tracking_completed":
		return aftershipTrackingResponse(payload)
	case "aftership.list_trackings":
		return aftershipTrackingsResponse(payload)
	default:
		return aftershipCouriersResponse(payload)
	}
}

// QueryIdentity lists active couriers to prove the API key works. AfterShip
// exposes no account identity there.
func (e *aftershipExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(credential, "AfterShip", providers.APIKeyHeader("as-api-key", ""))
	if err != nil {
		return "", err
	}
	payload, err := e.request(ctx, auth, secret, http.MethodGet, "/couriers", url.Values{"active": {"true"}}, nil, true)
	if err != nil {
		return "", err
	}
	if _, err := aftershipCouriersResponse(payload); err != nil {
		return "", err
	}

	return "", nil
}

func (e *aftershipExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, method, path string, query url.Values, body map[string]any, validate bool) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var bodyValue any
	if body != nil {
		bodyValue = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    bodyValue,
		Headers: map[string]string{"accept": "application/json", auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	var payload any = map[string]any{}
	if text := strings.TrimSpace(string(raw)); text != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			if status >= 200 && status < 300 {
				return nil, contract.Errorf(contract.ErrProviderRequest, "AfterShip returned a non-JSON response (%d).", status)
			}
			payload = text
		}
	}
	if status < 200 || status >= 300 {
		message := aftershipErrorMessage(payload)
		if message == "" {
			message = "AfterShip request failed with HTTP " + strconv.Itoa(status)
		}
		message = providers.ProviderRedactKey(message, secret)
		switch {
		case validate && (status == http.StatusUnauthorized || status == http.StatusForbidden):
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		case status == http.StatusBadRequest, status == http.StatusNotFound, status == http.StatusUnprocessableEntity:
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		default:
			return nil, providers.ProviderStatusError(status, message)
		}
	}

	return payload, nil
}

func aftershipErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	meta, _ := record["meta"].(map[string]any)
	if message, ok := meta["message"].(string); ok && message != "" {
		return message
	}
	if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
		if first, ok := errors[0].(map[string]any); ok {
			for _, field := range []string{"info", "message"} {
				if message, ok := first[field].(string); ok && message != "" {
					return message
				}
			}
		}
	}
	for _, value := range []any{meta["type"], record["message"], record["error"]} {
		if message, ok := value.(string); ok && message != "" {
			return message
		}
	}

	return ""
}

func aftershipSearch(input map[string]any, omitted ...string) url.Values {
	skip := make(map[string]bool, len(omitted))
	for _, key := range omitted {
		skip[key] = true
	}
	query := url.Values{}
	for key, value := range input {
		if skip[key] || value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			if typed == "" {
				continue
			}
			query.Set(key, typed)
		case bool:
			query.Set(key, strconv.FormatBool(typed))
		case float64:
			query.Set(key, strconv.FormatFloat(typed, 'f', -1, 64))
		case int:
			query.Set(key, strconv.Itoa(typed))
		case []any:
			items := make([]string, 0, len(typed))
			for _, item := range typed {
				items = append(items, aftershipSearchValue(item))
			}
			query.Set(key, strings.Join(items, ","))
		default:
			query.Set(key, aftershipSearchValue(typed))
		}
	}

	return query
}

func aftershipSearchValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	default:
		return fmt.Sprint(value)
	}
}

func aftershipCompact(input map[string]any, omitted ...string) map[string]any {
	skip := make(map[string]bool, len(omitted))
	for _, key := range omitted {
		skip[key] = true
	}
	output := make(map[string]any, len(input))
	for key, value := range input {
		if skip[key] || value == nil {
			continue
		}
		output[key] = value
	}

	return output
}

func aftershipTrackingResponse(payload any) (any, error) {
	raw, err := aftershipRecord(payload, "tracking response")
	if err != nil {
		return nil, err
	}
	tracking, err := aftershipRecord(raw["data"], "data")
	if err != nil {
		return nil, err
	}
	meta, err := aftershipRecord(raw["meta"], "meta")
	if err != nil {
		return nil, err
	}

	return map[string]any{"tracking": tracking, "meta": meta, "raw": raw}, nil
}

func aftershipTrackingsResponse(payload any) (any, error) {
	raw, err := aftershipRecord(payload, "trackings response")
	if err != nil {
		return nil, err
	}
	data, err := aftershipRecord(raw["data"], "data")
	if err != nil {
		return nil, err
	}
	trackings, err := aftershipArray(data["trackings"], "trackings")
	if err != nil {
		return nil, err
	}
	pagination := map[string]any{}
	if value, present := data["pagination"]; present {
		pagination, err = aftershipRecord(value, "pagination")
		if err != nil {
			return nil, err
		}
	}
	meta, err := aftershipRecord(raw["meta"], "meta")
	if err != nil {
		return nil, err
	}

	return map[string]any{"trackings": trackings, "pagination": pagination, "meta": meta, "raw": raw}, nil
}

func aftershipCouriersResponse(payload any) (any, error) {
	raw, err := aftershipRecord(payload, "couriers response")
	if err != nil {
		return nil, err
	}
	data, err := aftershipRecord(raw["data"], "data")
	if err != nil {
		return nil, err
	}
	couriers, err := aftershipArray(data["couriers"], "couriers")
	if err != nil {
		return nil, err
	}
	total := len(couriers)
	if value, ok := data["total"].(float64); ok {
		total = int(value)
	}
	meta, err := aftershipRecord(raw["meta"], "meta")
	if err != nil {
		return nil, err
	}

	return map[string]any{"couriers": couriers, "total": total, "meta": meta, "raw": raw}, nil
}

func aftershipRecord(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AfterShip response field %s is not an object.", label)
	}

	return record, nil
}

func aftershipArray(value any, label string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AfterShip response field %s is not an array.", label)
	}
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "AfterShip response field %s is not an array of objects.", label)
		}
	}

	return items, nil
}
