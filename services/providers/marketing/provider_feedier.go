package marketing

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

const feedierDefaultBaseURL = "https://api.bx.feedier.com"

type feedierExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFeedierExecutor() *feedierExecutor {
	return &feedierExecutor{client: http.DefaultClient, baseURL: feedierDefaultBaseURL}
}

func (e *feedierExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Feedier", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	path := ""
	query := url.Values{}
	form := url.Values{}
	var body map[string]any
	wrapper := ""

	switch req.ActionID {
	case "feedier.list_reports":
		path = "/v3/reports"
		if value, ok, err := providers.ProviderOptionalNumber(req.Input, "page"); err != nil {
			return nil, err
		} else if ok {
			if value < 1 || value != float64(int64(value)) {
				return nil, contract.Errorf(contract.ErrInvalidInput, "page must be a positive integer.")
			}
			query.Set("page", strconv.FormatInt(int64(value), 10))
		}
		if value := providers.ProviderOptionalString(req.Input, "name"); value != "" {
			query.Set("filter[name]", value)
		}
		if value := providers.ProviderOptionalString(req.Input, "sort"); value != "" {
			query.Set("sort", value)
		}
		for _, key := range []string{"user_id", "team_id"} {
			if value, ok, err := providers.ProviderOptionalNumber(req.Input, key); err != nil {
				return nil, err
			} else if ok {
				if value < 1 || value != float64(int64(value)) {
					return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", key)
				}
				query.Set("filter["+key+"]", strconv.FormatInt(int64(value), 10))
			}
		}
	case "feedier.create_report", "feedier.update_report":
		path, method, wrapper = "/v3/reports", http.MethodPost, "report"
		if req.ActionID == "feedier.update_report" {
			id, ok, err := feedierReportID(req.Input)
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "report_id is required.")
			}
			method = http.MethodPut
			path += "/" + strconv.FormatInt(id, 10)
		}
		for _, key := range []string{"user_id", "name", "fql", "type"} {
			feedierFormField(form, req.Input, key)
		}
		if req.ActionID == "feedier.create_report" {
			for _, key := range []string{"team_id", "master_id", "format"} {
				feedierFormField(form, req.Input, key)
			}
		}
	case "feedier.get_report", "feedier.delete_report":
		id, ok, err := feedierReportID(req.Input)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "report_id is required.")
		}
		path = "/v3/reports/" + strconv.FormatInt(id, 10)
		wrapper = "report"
		if req.ActionID == "feedier.delete_report" {
			method = http.MethodDelete
		}
	case "feedier.create_report_share_link":
		id, ok, err := feedierReportID(req.Input)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "report_id is required.")
		}
		path, method, wrapper = "/v3/reports/"+strconv.FormatInt(id, 10)+"/share", http.MethodPost, "share_link"
		if expiration := providers.ProviderOptionalString(req.Input, "expiration"); expiration != "" {
			body = map[string]any{"expiration": expiration}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	}
	if len(form) > 0 {
		call.Form = form
	}
	if body != nil {
		call.Body = body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(feedierErrorMessage(value), secret))
	}

	if req.ActionID == "feedier.delete_report" {
		return map[string]any{"deleted": true}, nil
	}
	if req.ActionID == "feedier.list_reports" {
		record, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Feedier returned a non-object report list.")
		}
		data, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Feedier report list data is not an array.")
		}
		links, _ := record["links"].(map[string]any)
		meta, _ := record["meta"].(map[string]any)
		if links == nil {
			links = map[string]any{}
		}
		if meta == nil {
			meta = map[string]any{}
		}
		return map[string]any{"reports": data, "links": links, "meta": meta}, nil
	}
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Feedier returned a non-object JSON response.")
	}

	return map[string]any{wrapper: record}, nil
}

func feedierReportID(input map[string]any) (int64, bool, error) {
	switch value := input["report_id"].(type) {
	case nil:
		return 0, false, nil
	case float64:
		if value < 1 || value != float64(int64(value)) {
			return 0, false, contract.Errorf(contract.ErrInvalidInput, "report_id must be a positive integer.")
		}
		return int64(value), true, nil
	case int:
		if value < 1 {
			return 0, false, contract.Errorf(contract.ErrInvalidInput, "report_id must be a positive integer.")
		}
		return int64(value), true, nil
	default:
		return 0, false, contract.Errorf(contract.ErrInvalidInput, "report_id must be a positive integer.")
	}
}

func feedierFormField(form url.Values, input map[string]any, key string) {
	value, present := input[key]
	if !present || value == nil {
		return
	}
	if text, ok := value.(string); ok {
		form.Set(key, text)
		return
	}
	encoded, err := json.Marshal(value)
	if err == nil {
		form.Set(key, string(encoded))
	}
}

func feedierErrorMessage(value any) string {
	record, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error"} {
		if message, ok := record[key].(string); ok && message != "" {
			return message
		}
	}

	return ""
}
