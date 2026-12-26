package devtools

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	gtmetrixAPIBaseURL = "https://gtmetrix.com/api/2.0"
	gtmetrixMediaType  = "application/vnd.api+json"
)

type gtmetrixExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGtmetrixExecutor() *gtmetrixExecutor {
	return &gtmetrixExecutor{client: http.DefaultClient, baseURL: gtmetrixAPIBaseURL}
}

func (e *gtmetrixExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "GTmetrix", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "gtmetrix.get_account_status":
		path = "/status"
	case "gtmetrix.list_locations":
		path = "/locations"
	case "gtmetrix.get_location":
		id, err := gtmetrixRequiredInput(req.Input, "location_id")
		if err != nil {
			return nil, err
		}
		path = "/locations/" + providers.JSEncode(id)
	case "gtmetrix.list_browsers":
		path = "/browsers"
	case "gtmetrix.get_browser":
		id, err := gtmetrixRequiredInput(req.Input, "browser_id")
		if err != nil {
			return nil, err
		}
		path = "/browsers/" + providers.JSEncode(id)
	case "gtmetrix.list_simulated_devices":
		path = "/simulated-devices"
	case "gtmetrix.get_simulated_device":
		id, err := gtmetrixRequiredInput(req.Input, "simulated_device_id")
		if err != nil {
			return nil, err
		}
		path = "/simulated-devices/" + providers.JSEncode(id)
	case "gtmetrix.start_test":
		apiURL, err := gtmetrixRequiredInput(req.Input, "url")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/tests"
		attributes := map[string]any{"url": apiURL}
		for inputKey, attrKey := range map[string]string{
			"location_id": "location", "browser_id": "browser", "report": "report",
			"retention": "retention", "httpauth_username": "httpauth_username",
			"httpauth_password": "httpauth_password", "throttle": "throttle",
			"simulate_device_id": "simulate_device", "user_agent": "user_agent",
			"browser_width": "browser_width", "browser_height": "browser_height",
			"browser_dppx": "browser_dppx",
		} {
			if value, ok := req.Input[inputKey]; ok && value != nil {
				attributes[attrKey] = value
			}
		}
		for inputKey, attrKey := range map[string]string{
			"adblock": "adblock", "video": "video", "stop_onload": "stop_onload",
			"anonymize_user_agent": "anonymize_user_agent", "browser_rotate": "browser_rotate",
		} {
			if flag, ok := req.Input[inputKey].(bool); ok {
				if flag {
					attributes[attrKey] = 1
				} else {
					attributes[attrKey] = 0
				}
			}
		}
		for inputKey, attrKey := range map[string]string{
			"cookies": "cookies", "allow_url": "allow_url", "block_url": "block_url", "dns": "dns",
		} {
			if list := gtmetrixStringList(req.Input[inputKey]); len(list) > 0 {
				attributes[attrKey] = list
			}
		}
		body = map[string]any{"data": map[string]any{"type": "test", "attributes": attributes}}
	case "gtmetrix.list_tests":
		path = "/tests"
		gtmetrixListQuery(query, req.Input, map[string]string{
			"page_size": "page[size]", "page_number": "page[number]", "sort": "sort",
			"filter_bool": "filter[:bool]", "sources": "filter[source]", "states": "filter[state]",
			"location_ids": "filter[location]", "browser_ids": "filter[browser]",
		})
		for _, field := range []string{"created", "started", "finished"} {
			for _, op := range []string{"eq", "gt", "gte", "lt", "lte"} {
				if value, ok := req.Input[field+"_"+op]; ok && value != nil {
					query.Set("filter["+field+":"+op+"]", gtmetrixScalar(value))
				}
			}
		}
	case "gtmetrix.get_test":
		id, err := gtmetrixRequiredInput(req.Input, "test_id")
		if err != nil {
			return nil, err
		}
		path = "/tests/" + providers.JSEncode(id)
	case "gtmetrix.list_pages":
		path = "/pages"
		gtmetrixListQuery(query, req.Input, map[string]string{
			"page_size": "page[size]", "page_number": "page[number]", "sort": "sort",
			"filter_bool": "filter[:bool]", "location_ids": "filter[location]",
			"browser_ids": "filter[browser]", "monitored": "filter[monitored]", "urls": "filter[url]",
		})
		for _, field := range []string{"created", "latest_report_time"} {
			for _, op := range []string{"eq", "gt", "gte", "lt", "lte"} {
				if value, ok := req.Input[field+"_"+op]; ok && value != nil {
					query.Set("filter["+field+":"+op+"]", gtmetrixScalar(value))
				}
			}
		}
	case "gtmetrix.get_page":
		id, err := gtmetrixRequiredInput(req.Input, "page_id")
		if err != nil {
			return nil, err
		}
		path = "/pages/" + providers.JSEncode(id)
	case "gtmetrix.list_page_reports":
		id, err := gtmetrixRequiredInput(req.Input, "page_id")
		if err != nil {
			return nil, err
		}
		path = "/pages/" + providers.JSEncode(id) + "/reports"
		gtmetrixListQuery(query, req.Input, map[string]string{
			"page_size": "page[size]", "page_number": "page[number]", "sort": "sort",
		})
	case "gtmetrix.get_latest_page_report":
		id, err := gtmetrixRequiredInput(req.Input, "page_id")
		if err != nil {
			return nil, err
		}
		path = "/pages/" + providers.JSEncode(id) + "/latest-report"
	case "gtmetrix.get_report":
		slug, err := gtmetrixRequiredInput(req.Input, "report_slug")
		if err != nil {
			return nil, err
		}
		path = "/reports/" + providers.JSEncode(slug)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		auth.HeaderName: auth.HeaderValue,
		"accept":        gtmetrixMediaType,
	}
	if body != nil {
		headers["content-type"] = gtmetrixMediaType
	}
	client := e.client
	if req.ActionID == "gtmetrix.get_test" {
		copied := *e.client
		copied.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		client = &copied
	}
	responseHeaders := http.Header{}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers, ResponseHeader: &responseHeaders,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 && !(status == http.StatusSeeOther && req.ActionID == "gtmetrix.get_test") {
		return nil, gtmetrixStatusError(status, providers.ProviderRedactKey(gtmetrixErrorMessage(payload, status), secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "GTmetrix response must be an object.")
	}

	return gtmetrixShape(req.ActionID, record, responseHeaders.Get("Location"), responseHeaders.Get("Retry-After"))
}

func gtmetrixShape(actionID string, record map[string]any, location, retryAfter string) (any, error) {
	data, _ := record["data"]
	switch actionID {
	case "gtmetrix.get_account_status":
		resource, ok := data.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "GTmetrix status response is invalid.")
		}
		return map[string]any{"status": resource["attributes"]}, nil
	case "gtmetrix.list_locations":
		return map[string]any{"locations": data}, nil
	case "gtmetrix.get_location":
		return map[string]any{"location": data}, nil
	case "gtmetrix.list_browsers":
		return map[string]any{"browsers": data}, nil
	case "gtmetrix.get_browser":
		return map[string]any{"browser": data}, nil
	case "gtmetrix.list_simulated_devices":
		return map[string]any{"simulated_devices": data}, nil
	case "gtmetrix.get_simulated_device":
		return map[string]any{"simulated_device": data}, nil
	case "gtmetrix.start_test":
		return map[string]any{"test": data, "meta": record["meta"], "links": record["links"]}, nil
	case "gtmetrix.list_tests":
		return map[string]any{"tests": data, "links": record["links"], "meta": record["meta"]}, nil
	case "gtmetrix.get_test":
		complete := location != ""
		if test, ok := data.(map[string]any); ok {
			if attrs, ok := test["attributes"].(map[string]any); ok && attrs["state"] == "completed" {
				complete = true
			}
			if !complete {
				if links, ok := test["links"].(map[string]any); ok {
					if report, ok := links["report"].(string); ok {
						location = report
					}
				}
			}
		}
		result := map[string]any{"test": data, "is_complete": complete, "report_url": location}
		if !complete && retryAfter != "" {
			if seconds, err := strconv.Atoi(retryAfter); err == nil {
				result["retry_after_seconds"] = seconds
			}
		}
		return result, nil
	case "gtmetrix.list_pages":
		return map[string]any{"pages": data, "links": record["links"], "meta": record["meta"]}, nil
	case "gtmetrix.get_page":
		return map[string]any{"page": data}, nil
	case "gtmetrix.list_page_reports":
		return map[string]any{"reports": data, "links": record["links"], "meta": record["meta"]}, nil
	case "gtmetrix.get_latest_page_report":
		return map[string]any{"report": data}, nil
	case "gtmetrix.get_report":
		return map[string]any{"report": data}, nil
	default:
		return record, nil
	}
}

func gtmetrixRequiredInput(input map[string]any, key string) (string, error) {
	return providers.ProviderInputString(input, key)
}

func gtmetrixListQuery(query url.Values, input map[string]any, fields map[string]string) {
	for inputKey, queryKey := range fields {
		value, ok := input[inputKey]
		if !ok || value == nil {
			continue
		}
		if text := gtmetrixScalar(value); text != "" {
			query.Set(queryKey, text)
		}
	}
}

func gtmetrixStringList(value any) []string {
	items, _ := value.([]any)
	values := make([]string, 0, len(items))
	for _, item := range items {
		if text := gtmetrixScalar(item); text != "" {
			values = append(values, text)
		}
	}

	return values
}

func gtmetrixScalar(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case int:
		return strconv.Itoa(typed)
	case bool:
		return strconv.FormatBool(typed)
	case []any:
		return strings.Join(gtmetrixStringList(typed), ",")
	default:
		return providers.ProviderStringValue(value)
	}
}

func gtmetrixStatusError(status int, message string) error {
	switch {
	case status == http.StatusPaymentRequired || status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func gtmetrixErrorMessage(payload any, status int) string {
	record, _ := payload.(map[string]any)
	if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
		if first, ok := errors[0].(map[string]any); ok {
			for _, key := range []string{"detail", "title", "code"} {
				if text, ok := first[key].(string); ok && text != "" {
					return text
				}
			}
		}
	}

	return fmt.Sprintf("GTmetrix request failed with status %d", status)
}
