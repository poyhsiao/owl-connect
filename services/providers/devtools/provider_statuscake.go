package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const statuscakeAPIBaseURL = "https://api.statuscake.com/v1"

type statuscakeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewStatuscakeExecutor() *statuscakeExecutor {
	return &statuscakeExecutor{client: http.DefaultClient, baseURL: statuscakeAPIBaseURL}
}

func (e *statuscakeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ProviderAPIKey(req.Credentials, "StatusCake", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method, path := http.MethodGet, ""
	query, form := url.Values{}, url.Values{}
	key := ""
	switch req.ActionID {
	case "statuscake.list_uptime_tests":
		path = "/uptime"
		statuscakeSetQuery(query, input)
	case "statuscake.get_uptime_test", "statuscake.update_uptime_test", "statuscake.delete_uptime_test",
		"statuscake.list_uptime_test_history", "statuscake.list_uptime_test_periods", "statuscake.list_uptime_test_alerts":
		testID, err := providers.ProviderInputString(input, "test_id")
		if err != nil {
			return nil, err
		}
		base := "/uptime/" + url.PathEscape(testID)
		switch req.ActionID {
		case "statuscake.get_uptime_test":
			path = base
		case "statuscake.update_uptime_test":
			method, path = http.MethodPut, base
			form = statuscakeUptimeForm(input, true)
		case "statuscake.delete_uptime_test":
			method, path = http.MethodDelete, base
		case "statuscake.list_uptime_test_history", "statuscake.list_uptime_test_periods", "statuscake.list_uptime_test_alerts":
			switch req.ActionID {
			case "statuscake.list_uptime_test_history":
				path, key = base+"/history", "history"
			case "statuscake.list_uptime_test_periods":
				path, key = base+"/periods", "periods"
			default:
				path, key = base+"/alerts", "alerts"
			}
			statuscakeSetQuery(query, input)
		}
	case "statuscake.create_uptime_test":
		method, path = http.MethodPost, "/uptime"
		form = statuscakeUptimeForm(input, false)
	case "statuscake.list_uptime_locations":
		path = "/uptime-locations"
		key = "locations"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	endpoint := e.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	headers := map[string]string{"authorization": "Bearer " + apiKey, "accept": "application/json"}
	var payload any
	if method == http.MethodPost || method == http.MethodPut {
		payload = form.Encode()
		headers["content-type"] = "application/x-www-form-urlencoded"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: endpoint, RawBody: statuscakeRawBody(payload), Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := statuscakeErrorMessage(raw)
		if message == "" {
			message = "StatusCake request failed with " + strconv.Itoa(status) + "."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	response, err := providers.ProviderJSONObject(raw, "StatusCake response")
	if err != nil {
		return nil, err
	}
	switch req.ActionID {
	case "statuscake.list_uptime_tests":
		items, _ := response["data"].([]any)
		if items == nil {
			items = []any{}
		}
		metadata := response["metadata"]
		if metadata == nil {
			metadata = map[string]any{}
		}
		return map[string]any{"tests": items, "pagination": metadata}, nil
	case "statuscake.get_uptime_test", "statuscake.create_uptime_test", "statuscake.update_uptime_test":
		data, ok := response["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "StatusCake response is missing test data.")
		}
		return map[string]any{"test": data}, nil
	case "statuscake.delete_uptime_test":
		return map[string]any{"deleted": true}, nil
	default:
		items, _ := response["data"].([]any)
		if items == nil {
			items = []any{}
		}
		links := response["links"]
		if links == nil {
			links = map[string]any{}
		}
		if key == "locations" {
			return map[string]any{"locations": items}, nil
		}
		return map[string]any{key: items, "links": links}, nil
	}
}

func statuscakeRawBody(payload any) string {
	text, _ := payload.(string)
	return text
}

func statuscakeSetQuery(query url.Values, input map[string]any) {
	for _, field := range []string{"tags"} {
		if value := providers.ProviderOptionalString(input, field); value != "" {
			query.Set(field, value)
		}
	}
	for _, field := range []string{"page", "limit", "before", "after"} {
		if value, ok, err := providers.ProviderOptionalInt(input, field); err == nil && ok {
			query.Set(field, strconv.Itoa(value))
		}
	}
	if value, ok, err := providers.ProviderOptionalBool(input, "uptime"); err == nil && ok {
		query.Set("uptime", strconv.FormatBool(value))
	}
}

func statuscakeUptimeForm(input map[string]any, skipTestID bool) url.Values {
	form := url.Values{}
	if !skipTestID {
		statuscakeSetForm(form, input, "test_id")
	}
	for _, field := range []string{
		"host", "name", "post_raw", "post_body", "test_type", "dns_server", "user_agent",
		"basic_password", "basic_username", "find_string", "website_url",
	} {
		statuscakeSetForm(form, input, field)
	}
	for _, field := range []string{
		"port", "timeout", "check_rate", "confirmation", "trigger_rate",
	} {
		if value, ok, err := providers.ProviderOptionalInt(input, field); err == nil && ok {
			form.Set(field, strconv.Itoa(value))
		}
	}
	for _, field := range []string{
		"paused", "use_jar", "do_not_find", "follow_redirects", "include_header",
	} {
		if value, ok, err := providers.ProviderOptionalBool(input, field); err == nil && ok {
			form.Set(field, strconv.FormatBool(value))
		}
	}
	for inputKey, formKey := range map[string]string{
		"tags": "tags[]", "dns_ips": "dns_ips[]", "regions": "regions[]",
		"contact_groups": "contact_groups[]", "status_codes": "status_codes[]",
	} {
		if items, ok, err := providers.ProviderOptionalList(input, inputKey); err == nil && ok {
			for _, item := range items {
				if text := providers.ProviderStringValue(item); text != "" {
					form.Add(formKey, text)
				}
			}
		}
	}
	if value := input["custom_header"]; value != nil {
		if text, ok := value.(string); ok && text != "" {
			form.Set("custom_header", text)
		} else if object, ok := value.(map[string]any); ok {
			if encoded, err := json.Marshal(object); err == nil {
				form.Set("custom_header", string(encoded))
			}
		}
	}
	return form
}

func statuscakeSetForm(form url.Values, input map[string]any, field string) {
	if value := providers.ProviderStringValue(input[field]); value != "" {
		form.Set(field, value)
	}
}

func statuscakeErrorMessage(raw []byte) string {
	record, err := providers.ProviderJSONObject(raw, "StatusCake error")
	if err != nil {
		return ""
	}
	if message := providers.ProviderJSONErrorMessage(raw, "message"); message != "" {
		return message
	}
	errors, ok := record["errors"].(map[string]any)
	if !ok {
		return ""
	}
	for field, value := range errors {
		switch typed := value.(type) {
		case string:
			return field + ": " + typed
		case []any:
			for _, item := range typed {
				if text, ok := item.(string); ok && text != "" {
					return field + ": " + text
				}
			}
		}
	}
	return ""
}
