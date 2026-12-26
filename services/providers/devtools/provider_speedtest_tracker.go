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

type speedtestTrackerExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSpeedtestTrackerExecutor() *speedtestTrackerExecutor {
	return &speedtestTrackerExecutor{client: http.DefaultClient}
}

func (e *speedtestTrackerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		APIKey  string `json:"apiKey"`
		BaseURL string `json:"baseUrl"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Speedtest Tracker Connection credential must be JSON with an apiKey.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	baseURL := e.baseURL
	if baseURL == "" {
		normalized, err := speedtestTrackerNormalizeBaseURL(credential.BaseURL)
		if err != nil {
			return nil, err
		}
		baseURL = normalized
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	path := ""
	query := url.Values{}
	switch req.ActionID {
	case "speedtest_tracker.list_results":
		path = "v1/results"
		filters, err := speedtestTrackerResultFilters(input)
		if err != nil {
			return nil, err
		}
		for key, value := range filters {
			query.Set(key, value)
		}
		if value := providers.ProviderOptionalString(input, "sort"); value != "" {
			query.Set("sort", value)
		}
		if value, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
			return nil, err
		} else if ok {
			query.Set("page[number]", strconv.Itoa(value))
		}
		if value, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err != nil {
			return nil, err
		} else if ok {
			query.Set("page[size]", strconv.Itoa(value))
		}
	case "speedtest_tracker.get_result":
		id, err := providers.ProviderRequiredInt(input, "id")
		if err != nil {
			return nil, err
		}
		path = "v1/results/" + strconv.Itoa(id)
	case "speedtest_tracker.get_latest_result":
		path = "v1/results/latest"
		filters, err := speedtestTrackerResultFilters(input)
		if err != nil {
			return nil, err
		}
		for key, value := range filters {
			query.Set(key, value)
		}
	case "speedtest_tracker.run_speedtest":
		method, path = http.MethodPost, "v1/speedtests/run"
		if value, ok, err := providers.ProviderOptionalInt(input, "serverId"); err != nil {
			return nil, err
		} else if ok {
			query.Set("server_id", strconv.Itoa(value))
		}
	case "speedtest_tracker.get_stats":
		path = "v1/stats"
		for key, value := range speedtestTrackerDateRange(input) {
			query.Set(key, value)
		}
	case "speedtest_tracker.list_servers":
		path = "v1/ookla/list-servers"
	case "speedtest_tracker.check_health":
		path = "healthcheck"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(baseURL, "/") + "/api/" + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"authorization": "Bearer " + secret},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status >= 400 {
		if req.ActionID == "speedtest_tracker.get_latest_result" && status == http.StatusNotFound &&
			strings.HasPrefix(speedtestTrackerMessage(raw), "No query results for model") ||
			req.ActionID == "speedtest_tracker.get_latest_result" && status == http.StatusNotFound &&
				strings.HasPrefix(speedtestTrackerMessage(raw), "No result found") {
			return map[string]any{"result": nil}, nil
		}
		return nil, providers.ProviderRedactError(speedtestTrackerStatusError(raw, status), secret)
	}
	payload, err := providers.ProviderJSONObject(raw, "Speedtest Tracker response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	switch req.ActionID {
	case "speedtest_tracker.list_results":
		data, _ := payload["data"].([]any)
		meta, ok := payload["meta"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Speedtest Tracker results response is missing meta.")
		}
		currentPage := speedtestTrackerInt(meta["current_page"])
		lastPage := speedtestTrackerInt(meta["last_page"])
		perPage := speedtestTrackerInt(meta["per_page"])
		if perPage == 0 {
			perPage = speedtestTrackerInt(meta["per.page"])
		}
		nextPage := any(nil)
		if currentPage < lastPage {
			nextPage = currentPage + 1
		}
		return map[string]any{
			"results": data,
			"pagination": map[string]any{
				"currentPage": currentPage,
				"lastPage":    lastPage,
				"perPage":     perPage,
				"total":       speedtestTrackerInt(meta["total"]),
				"from":        providers.ProviderNullableNumber(meta["from"]),
				"to":          providers.ProviderNullableNumber(meta["to"]),
				"nextPage":    nextPage,
			},
		}, nil
	case "speedtest_tracker.get_result", "speedtest_tracker.get_latest_result":
		return map[string]any{"result": speedtestTrackerResultEnvelope(payload)}, nil
	case "speedtest_tracker.run_speedtest":
		message := providers.ProviderOptionalString(payload, "message")
		if message == "" {
			message = "Speedtest added to the queue."
		}
		return map[string]any{"result": speedtestTrackerResultEnvelope(payload), "message": message}, nil
	case "speedtest_tracker.get_stats":
		data, ok := payload["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Speedtest Tracker stats response is missing data.")
		}
		return map[string]any{"stats": data}, nil
	case "speedtest_tracker.list_servers":
		items, _ := payload["data"].([]any)
		servers := make([]any, 0, len(items))
		for _, item := range items {
			server, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Speedtest Tracker server entry must be an object.")
			}
			server["id"] = speedtestTrackerNormalizeServerID(server["id"])
			servers = append(servers, server)
		}
		return map[string]any{"servers": servers}, nil
	case "speedtest_tracker.check_health":
		message := providers.ProviderOptionalString(payload, "message")
		if message == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Speedtest Tracker healthcheck response is missing message.")
		}
		return map[string]any{"message": message}, nil
	}
	return payload, nil
}

func speedtestTrackerNormalizeBaseURL(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" || !strings.HasPrefix(value, "https://") || strings.Contains(value, "@") {
		return "", contract.Errorf(contract.ErrInvalidInput, "The Speedtest Tracker baseUrl must be an HTTPS URL without credentials.")
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "The Speedtest Tracker baseUrl is invalid.")
	}
	path := strings.TrimRight(parsed.Path, "/")
	lower := strings.ToLower(path)
	for _, suffix := range []string{"/api/v1", "/api"} {
		if strings.HasSuffix(lower, suffix) {
			path = strings.TrimRight(path[:len(path)-len(suffix)], "/")
			break
		}
	}
	if path == "/" {
		path = ""
	}
	return parsed.Scheme + "://" + parsed.Host + path, nil
}

func speedtestTrackerResultFilters(input map[string]any) (map[string]string, error) {
	query := map[string]string{}
	for _, field := range []string{"ping", "download", "upload"} {
		if value, ok := input[field]; ok && value != nil {
			text, err := speedtestTrackerComparison(value, field)
			if err != nil {
				return nil, err
			}
			if text != "" {
				query["filter["+field+"]"] = text
			}
		}
	}
	if value, ok := input["healthy"].(bool); ok {
		query["filter[healthy]"] = strconv.FormatBool(value)
	}
	if value := providers.ProviderOptionalString(input, "status"); value != "" {
		query["filter[status]"] = value
	}
	if value, ok := input["scheduled"].(bool); ok {
		query["filter[scheduled]"] = strconv.FormatBool(value)
	}
	for key, value := range speedtestTrackerDateRange(input) {
		query[key] = value
	}
	return query, nil
}

func speedtestTrackerDateRange(input map[string]any) map[string]string {
	query := map[string]string{}
	if value := providers.ProviderOptionalString(input, "startAt"); value != "" {
		query["filter[start_at]"] = value
	}
	if value := providers.ProviderOptionalString(input, "endAt"); value != "" {
		query["filter[end_at]"] = value
	}
	return query
}

func speedtestTrackerComparison(value any, field string) (string, error) {
	switch typed := value.(type) {
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), nil
	case int:
		return strconv.Itoa(typed), nil
	case string:
		text := strings.TrimSpace(typed)
		operator := ""
		for _, candidate := range []string{"<=", ">=", "<>", "<", ">", "="} {
			if strings.HasPrefix(text, candidate) {
				operator = candidate
				break
			}
		}
		number := strings.TrimSpace(strings.TrimPrefix(text, operator))
		if number != "" {
			if _, err := strconv.ParseFloat(number, 64); err == nil {
				return operator + number, nil
			}
		}
	}
	return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a number optionally prefixed with <, <=, >, >=, or <>.", field)
}

func speedtestTrackerInt(value any) int {
	number, _ := providers.ProviderInteger(value)
	return number
}

func speedtestTrackerResultEnvelope(payload map[string]any) map[string]any {
	if data, ok := payload["data"].(map[string]any); ok && data["id"] != nil {
		return data
	}
	if payload["id"] != nil {
		return payload
	}
	return map[string]any{}
}

func speedtestTrackerNormalizeServerID(value any) any {
	if number, ok := providers.ProviderInteger(value); ok {
		return number
	}
	text := providers.ProviderStringOrEmpty(value)
	if number, err := strconv.Atoi(strings.TrimSpace(text)); err == nil {
		return number
	}
	return text
}

func speedtestTrackerMessage(raw []byte) string {
	record, _ := providers.ProviderJSONObject(raw, "Speedtest Tracker error")
	if record == nil {
		return ""
	}
	return providers.ProviderOptionalString(record, "message")
}

func speedtestTrackerStatusError(raw []byte, status int) error {
	message := speedtestTrackerMessage(raw)
	if message == "" {
		message = fmt.Sprintf("Speedtest Tracker request failed with HTTP %d.", status)
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusUnprocessableEntity || status == http.StatusBadRequest {
		return contract.Errorf(contract.ErrInvalidInput, "%s.", message)
	}
	return providers.ProviderStatusError(status, message)
}
