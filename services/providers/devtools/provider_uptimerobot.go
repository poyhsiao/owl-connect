package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const uptimerobotAPIBaseURL = "https://api.uptimerobot.com/v2"

type uptimerobotExecutor struct {
	client  *http.Client
	baseURL string
}

func NewUptimerobotExecutor() *uptimerobotExecutor {
	return &uptimerobotExecutor{client: http.DefaultClient, baseURL: uptimerobotAPIBaseURL}
}

func (e *uptimerobotExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ProviderAPIKey(req.Credentials, "UptimeRobot", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	var endpoint string
	form := url.Values{}
	switch strings.TrimPrefix(req.ActionID, "uptimerobot.") {
	case "get_account_details":
		endpoint = "getAccountDetails"
	case "list_alert_contacts":
		endpoint = "getAlertContacts"
	case "list_monitors":
		endpoint = "getMonitors"
		if err := uptimerobotListMonitorsBody(form, input); err != nil {
			return nil, err
		}
	case "get_monitor":
		endpoint = "getMonitors"
		id, err := uptimerobotPositiveInt(input, "monitor_id")
		if err != nil {
			return nil, err
		}
		form.Set("monitors", strconv.Itoa(id))
		uptimerobotBoolQuery(form, input, "logs", "alert_contacts")
	case "create_monitor", "update_monitor":
		if req.ActionID == "uptimerobot.create_monitor" {
			endpoint = "newMonitor"
		} else {
			endpoint = "editMonitor"
			id, err := uptimerobotPositiveInt(input, "monitor_id")
			if err != nil {
				return nil, err
			}
			form.Set("id", strconv.Itoa(id))
		}
		if err := uptimerobotMonitorMutationBody(form, input); err != nil {
			return nil, err
		}
	case "delete_monitor":
		endpoint = "deleteMonitor"
		id, err := uptimerobotPositiveInt(input, "monitor_id")
		if err != nil {
			return nil, err
		}
		form.Set("id", strconv.Itoa(id))
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	form.Set("api_key", secret)
	form.Set("format", "json")

	payload, err := providers.ProviderCallJSON(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    strings.TrimRight(e.baseURL, "/") + "/" + endpoint,
		Form:   form,
	}, "UptimeRobot", secret)
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "UptimeRobot returned an invalid response payload.")
	}
	if record["stat"] != "ok" {
		return nil, uptimerobotStatError(record, secret)
	}
	switch endpoint {
	case "getAccountDetails":
		account, ok := record["account"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "UptimeRobot account details response is invalid.")
		}
		return map[string]any{"account": account}, nil
	case "getAlertContacts":
		items, ok := record["alert_contacts"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "UptimeRobot alert contacts response is invalid.")
		}
		return map[string]any{"alert_contacts": items, "pagination": uptimerobotPagination(record)}, nil
	case "getMonitors":
		items, ok := record["monitors"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "UptimeRobot monitors response is invalid.")
		}
		if req.ActionID == "uptimerobot.get_monitor" {
			if len(items) == 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "monitor %s was not found", form.Get("monitors"))
			}
			return map[string]any{"monitor": items[0]}, nil
		}
		return map[string]any{"monitors": items, "pagination": uptimerobotPagination(record)}, nil
	case "deleteMonitor":
		if _, ok := record["monitor"].(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "UptimeRobot delete monitor response is invalid.")
		}
		return map[string]any{"deleted": true}, nil
	default:
		monitor, ok := record["monitor"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "UptimeRobot monitor response is invalid.")
		}
		return map[string]any{"monitor": monitor}, nil
	}
}

func uptimerobotStatError(record map[string]any, secret string) error {
	errObject, _ := record["error"].(map[string]any)
	message := providers.ProviderStringOrEmpty(errObject["message"])
	if message == "" {
		message = "UptimeRobot request failed"
	}
	errType := providers.ProviderStringOrEmpty(errObject["type"])
	switch {
	case errType == "rate_limit" || strings.Contains(errType, "rate_limit"):
		return providers.ProviderRedactError(providers.ProviderStatusError(http.StatusTooManyRequests, message), secret)
	case errType == "invalid_api_key":
		return providers.ProviderRedactError(providers.ProviderStatusError(http.StatusUnauthorized, message), secret)
	case errType == "invalid_parameter":
		return providers.ProviderRedactError(contract.Errorf(contract.ErrInvalidInput, "%s", message), secret)
	default:
		return providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, message), secret)
	}
}

func uptimerobotPagination(record map[string]any) any {
	result := map[string]any{}
	changed := false
	for _, key := range []string{"limit", "offset", "total"} {
		if value, ok := providers.ProviderInteger(record[key]); ok {
			result[key] = value
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return result
}

func uptimerobotListMonitorsBody(form url.Values, input map[string]any) error {
	if value, ok, err := providers.ProviderOptionalInt(input, "offset"); err != nil {
		return err
	} else if ok {
		if value < 0 {
			return contract.Errorf(contract.ErrInvalidInput, "offset must be a non-negative integer.")
		}
		form.Set("offset", strconv.Itoa(value))
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return err
	} else if ok {
		if value <= 0 {
			return contract.Errorf(contract.ErrInvalidInput, "limit must be a positive integer.")
		}
		form.Set("limit", strconv.Itoa(value))
	}
	for _, key := range []string{"search", "sort"} {
		if text := providers.ProviderOptionalString(input, key); text != "" {
			form.Set(key, text)
		}
	}
	if err := uptimerobotHyphenInts(form, "monitors", input["monitor_ids"], true); err != nil {
		return err
	}
	if err := uptimerobotHyphenInts(form, "types", input["types"], true); err != nil {
		return err
	}
	if err := uptimerobotHyphenInts(form, "statuses", input["statuses"], false); err != nil {
		return err
	}
	uptimerobotBoolQuery(form, input, "logs", "alert_contacts")
	return nil
}

func uptimerobotMonitorMutationBody(form url.Values, input map[string]any) error {
	for _, key := range []string{"friendly_name", "url", "keyword_value", "http_username", "http_password"} {
		if text := providers.ProviderOptionalString(input, key); text != "" {
			form.Set(key, text)
		}
	}
	for _, key := range []string{"type", "sub_type", "port", "interval", "timeout", "keyword_type"} {
		if value, ok, err := providers.ProviderOptionalInt(input, key); err != nil {
			return err
		} else if ok {
			if value <= 0 {
				return contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", key)
			}
			form.Set(key, strconv.Itoa(value))
		}
	}
	uptimerobotBoolQuery(form, input, "ssl")
	if value, exists := input["alert_contacts"]; exists && value != nil {
		encoded, err := uptimerobotAlertContacts(value)
		if err != nil {
			return err
		}
		form.Set("alert_contacts", encoded)
	}
	return nil
}

func uptimerobotAlertContacts(value any) (string, error) {
	if text, ok := value.(string); ok && text != "" {
		return text, nil
	}
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "alert_contacts must be a non-empty string or array.")
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		if number, ok := providers.ProviderInteger(item); ok {
			if number <= 0 {
				return "", contract.Errorf(contract.ErrInvalidInput, "alert_contacts contains an invalid entry.")
			}
			parts = append(parts, strconv.Itoa(number)+"_0_0")
			continue
		}
		record, ok := item.(map[string]any)
		if !ok {
			return "", contract.Errorf(contract.ErrInvalidInput, "alert_contacts contains an invalid entry.")
		}
		id, err := uptimerobotPositiveInt(record, "alert_contacts.id")
		if err != nil {
			return "", err
		}
		threshold, _, _ := providers.ProviderOptionalInt(record, "threshold")
		recurrence, _, _ := providers.ProviderOptionalInt(record, "recurrence")
		parts = append(parts, strconv.Itoa(id)+"_"+strconv.Itoa(threshold)+"_"+strconv.Itoa(recurrence))
	}
	return strings.Join(parts, "-"), nil
}

func uptimerobotHyphenInts(form url.Values, key string, value any, positive bool) error {
	if value == nil {
		return nil
	}
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty integer array.", key)
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		number, ok := providers.ProviderInteger(item)
		if !ok || number < 0 || (positive && number == 0) {
			return contract.Errorf(contract.ErrInvalidInput, "%s[] must be an integer.", key)
		}
		parts = append(parts, strconv.Itoa(number))
	}
	form.Set(key, strings.Join(parts, "-"))
	return nil
}

func uptimerobotBoolQuery(form url.Values, input map[string]any, keys ...string) {
	for _, key := range keys {
		if flag, ok, err := providers.ProviderOptionalBool(input, key); err == nil && ok {
			if flag {
				form.Set(key, "1")
			} else {
				form.Set(key, "0")
			}
		}
	}
}

func uptimerobotPositiveInt(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil || !ok || value <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}
	return value, nil
}
