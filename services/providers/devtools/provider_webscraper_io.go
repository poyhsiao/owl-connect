package devtools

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

const webscraperIoDefaultBaseURL = "https://api.webscraper.io/api/v1"

type webscraperIoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWebscraperIoExecutor() *webscraperIoExecutor {
	return &webscraperIoExecutor{client: http.DefaultClient, baseURL: webscraperIoDefaultBaseURL}
}

func (e *webscraperIoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Web Scraper Cloud", providers.APIKeyQuery("api_token"))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var method, path string
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "webscraper_io.get_account_info":
		method, path = http.MethodGet, "/account"
	case "webscraper_io.create_sitemap":
		if _, err := wsioRequiredString(input["_id"], "_id"); err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "_id is required.")
		}
		if list, ok := input["startUrl"].([]any); !ok || len(list) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "startUrl is required.")
		}
		if list, ok := input["selectors"].([]any); !ok || len(list) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "selectors is required.")
		}
		method, path = http.MethodPost, "/sitemap"
		body = input
	case "webscraper_io.get_sitemap":
		id, err := wsioPositiveInt(input, "sitemap_id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/sitemap/"+strconv.Itoa(id)
	case "webscraper_io.list_sitemaps":
		method, path = http.MethodGet, "/sitemaps"
		wsioSetQuery(query, input, "page", "tag")
	case "webscraper_io.update_sitemap":
		id, err := wsioPositiveInt(input, "sitemap_id")
		if err != nil {
			return nil, err
		}
		if _, err := wsioRequiredString(input["_id"], "_id"); err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "_id is required.")
		}
		method, path = http.MethodPut, "/sitemap/"+strconv.Itoa(id)
		body = wsioWithoutKeys(input, "sitemap_id")
	case "webscraper_io.delete_sitemap":
		id, err := wsioPositiveInt(input, "sitemap_id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/sitemap/"+strconv.Itoa(id)
	case "webscraper_io.create_scraping_job":
		if _, err := wsioPositiveInt(input, "sitemap_id"); err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/scraping-job"
		body = input
	case "webscraper_io.get_scraping_job":
		id, err := wsioPositiveInt(input, "scraping_job_id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/scraping-job/"+strconv.Itoa(id)
	case "webscraper_io.list_scraping_jobs":
		method, path = http.MethodGet, "/scraping-jobs"
		wsioSetQuery(query, input, "page", "sitemap_id", "tag")
	case "webscraper_io.delete_scraping_job":
		id, err := wsioPositiveInt(input, "scraping_job_id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/scraping-job/"+strconv.Itoa(id)
	case "webscraper_io.download_scraping_job_json":
		id, err := wsioPositiveInt(input, "scraping_job_id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/scraping-job/"+strconv.Itoa(id)+"/json"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, err := e.request(ctx, req.ActionID, method, path, query, body, auth, secret)
	if err != nil {
		return nil, err
	}
	return wsioTransform(req.ActionID, raw)
}

func (e *webscraperIoExecutor) request(
	ctx context.Context, action, method, path string, query url.Values, body any, auth providers.APIKeyAuth, secret string,
) ([]byte, error) {
	query.Set(auth.QueryName, auth.QueryValue)
	target := strings.TrimRight(e.baseURL, "/") + "/" + strings.TrimLeft(path, "/") + "?" + query.Encode()
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, wsioError(status, raw, secret)
	}
	if action != "webscraper_io.download_scraping_job_json" {
		var record map[string]any
		if json.Unmarshal(raw, &record) == nil && record["success"] == false {
			return nil, wsioError(http.StatusBadGateway, raw, secret)
		}
	}
	return raw, nil
}

func wsioError(status int, raw []byte, secret string) error {
	message := providers.ProviderRESTMessage(raw)
	if message == "" {
		message = "Web Scraper Cloud request failed with HTTP " + strconv.Itoa(status)
	}
	message = providers.ProviderRedactKey(message, secret)
	return providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
}

func wsioJSONBytes(raw []byte) any {
	value, _ := providers.ProviderJSONValue(raw)
	return value
}

func wsioSetQuery(query url.Values, input map[string]any, keys ...string) {
	for _, key := range keys {
		if number, ok, err := providers.ProviderOptionalInt(input, key); err == nil && ok {
			if number > 0 {
				query.Set(key, strconv.Itoa(number))
			}
			continue
		}
		if text := providers.ProviderOptionalString(input, key); text != "" {
			if number, err := strconv.Atoi(text); err == nil && number > 0 {
				query.Set(key, strconv.Itoa(number))
			} else if key == "tag" {
				query.Set(key, text)
			}
		}
	}
}

func wsioPositiveInt(input map[string]any, key string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, key)
	if err != nil {
		return 0, err
	}
	if !ok || value <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", key)
	}
	return value, nil
}

func wsioWithoutKeys(input map[string]any, omit ...string) map[string]any {
	excluded := map[string]bool{}
	for _, key := range omit {
		excluded[key] = true
	}
	result := map[string]any{}
	for key, value := range input {
		if !excluded[key] {
			result[key] = value
		}
	}
	return result
}

func wsioRecord(value any) map[string]any {
	record, _ := value.(map[string]any)
	return record
}

func wsioDataObject(raw []byte, label string) (map[string]any, error) {
	record := wsioRecord(wsioJSONBytes(raw))
	if record == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Web Scraper Cloud returned an invalid payload.")
	}
	if record["success"] == false {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s failed.", label)
	}
	data := wsioRecord(record["data"])
	if data == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s is missing an object data payload.", label)
	}
	return data, nil
}

func wsioNullableString(value any) any {
	if value == nil {
		return nil
	}
	if text, ok := value.(string); ok {
		return text
	}
	return nil
}

func wsioNullableInt(value any) any {
	switch typed := value.(type) {
	case float64:
		if typed == float64(int(typed)) {
			return int(typed)
		}
	case int:
		return typed
	case string:
		if number, err := strconv.Atoi(strings.TrimSpace(typed)); err == nil {
			return number
		}
	}
	return nil
}

func wsioRequiredPositiveInt(value any, label string) (int, error) {
	number, ok := wsioNullableInt(value).(int)
	if !ok || number <= 0 {
		return 0, contract.Errorf(contract.ErrProviderRequest, "%s must be a positive integer.", label)
	}
	return number, nil
}

func wsioRequiredNonNegativeInt(value any, label string) (int, error) {
	number, ok := wsioNullableInt(value).(int)
	if !ok || number < 0 {
		return 0, contract.Errorf(contract.ErrProviderRequest, "%s must be a non-negative integer.", label)
	}
	return number, nil
}

func wsioRequiredString(value any, label string) (string, error) {
	text, ok := value.(string)
	if !ok || text == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "%s is missing from provider response.", label)
	}
	return text, nil
}

func wsioPagination(record map[string]any) (map[string]any, error) {
	currentPage, err := wsioRequiredPositiveInt(record["current_page"], "current_page")
	if err != nil {
		return nil, err
	}
	lastPage, err := wsioRequiredPositiveInt(record["last_page"], "last_page")
	if err != nil {
		return nil, err
	}
	total, err := wsioRequiredNonNegativeInt(record["total"], "total")
	if err != nil {
		return nil, err
	}
	perPage, err := wsioRequiredNonNegativeInt(record["per_page"], "per_page")
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"current_page": currentPage, "last_page": lastPage, "total": total, "per_page": perPage,
	}, nil
}

func wsioScrapingJob(record map[string]any) (map[string]any, error) {
	id, err := wsioRequiredPositiveInt(record["id"], "scraping job id")
	if err != nil {
		return nil, err
	}
	out := map[string]any{"id": id, "raw": record}
	for _, key := range []string{
		"custom_id", "sitemap_name", "status", "driver",
	} {
		out[key] = wsioNullableString(record[key])
	}
	for _, key := range []string{
		"sitemap_id", "test_run", "jobs_scheduled", "jobs_executed", "jobs_failed",
		"jobs_empty", "jobs_no_value", "stored_record_count", "request_interval",
		"page_load_delay", "scheduled", "time_created", "scraping_duration",
	} {
		out[key] = wsioNullableInt(record[key])
	}
	return out, nil
}

func wsioTransform(action string, raw []byte) (any, error) {
	if action == "webscraper_io.download_scraping_job_json" {
		rows := []any{}
		for index, line := range strings.Split(string(raw), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			entry := wsioRecord(wsioJSONBytes([]byte(line)))
			if entry == nil {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Web Scraper Cloud returned invalid JSON Lines row at index %d.", index)
			}
			rows = append(rows, entry)
		}
		return map[string]any{"rows": rows, "row_count": len(rows)}, nil
	}
	record := wsioRecord(wsioJSONBytes(raw))
	if record == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Web Scraper Cloud returned an invalid payload.")
	}
	switch action {
	case "webscraper_io.get_account_info":
		data, err := wsioDataObject(raw, "Web Scraper Cloud account")
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"email":        wsioNullableString(data["email"]),
			"firstname":    wsioNullableString(data["firstname"]),
			"lastname":     wsioNullableString(data["lastname"]),
			"page_credits": wsioNullableInt(data["page_credits"]),
			"raw":          data,
		}, nil
	case "webscraper_io.create_sitemap":
		data, err := wsioDataObject(raw, "Web Scraper Cloud sitemap creation response")
		if err != nil {
			return nil, err
		}
		id, err := wsioRequiredPositiveInt(data["id"], "sitemap id")
		if err != nil {
			return nil, err
		}
		return map[string]any{"id": id}, nil
	case "webscraper_io.get_sitemap":
		data, err := wsioDataObject(raw, "Web Scraper Cloud sitemap")
		if err != nil {
			return nil, err
		}
		id, err := wsioRequiredPositiveInt(data["id"], "sitemap id")
		if err != nil {
			return nil, err
		}
		name, err := wsioRequiredString(data["name"], "sitemap name")
		if err != nil {
			return nil, err
		}
		sitemapJSON, err := wsioRequiredString(data["sitemap"], "sitemap")
		if err != nil {
			return nil, err
		}
		sitemap := wsioRecord(wsioJSONBytes([]byte(sitemapJSON)))
		if sitemap == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Web Scraper Cloud returned invalid sitemap JSON.")
		}
		return map[string]any{"id": id, "name": name, "sitemap": sitemap, "sitemap_json": sitemapJSON}, nil
	case "webscraper_io.list_sitemaps":
		items, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Web Scraper Cloud sitemap list is missing an array data payload.")
		}
		pagination, err := wsioPagination(record)
		if err != nil {
			return nil, err
		}
		result := []any{}
		for _, item := range items {
			entry := wsioRecord(item)
			if entry == nil {
				return nil, contract.Errorf(contract.ErrProviderRequest, "sitemap summary must be an object.")
			}
			id, err := wsioRequiredPositiveInt(entry["id"], "sitemap id")
			if err != nil {
				return nil, err
			}
			name, err := wsioRequiredString(entry["name"], "sitemap name")
			if err != nil {
				return nil, err
			}
			result = append(result, map[string]any{"id": id, "name": name})
		}
		out := map[string]any{"items": result}
		for key, value := range pagination {
			out[key] = value
		}
		return out, nil
	case "webscraper_io.update_sitemap", "webscraper_io.delete_sitemap", "webscraper_io.delete_scraping_job":
		if text, ok := record["data"].(string); ok && strings.EqualFold(strings.TrimSpace(text), "ok") {
			return map[string]any{"ok": true}, nil
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "Web Scraper Cloud did not acknowledge the operation.")
	case "webscraper_io.create_scraping_job":
		data, err := wsioDataObject(raw, "Web Scraper Cloud scraping job creation response")
		if err != nil {
			return nil, err
		}
		id, err := wsioRequiredPositiveInt(data["id"], "scraping job id")
		if err != nil {
			return nil, err
		}
		return map[string]any{"id": id, "custom_id": wsioNullableString(data["custom_id"])}, nil
	case "webscraper_io.get_scraping_job":
		data, err := wsioDataObject(raw, "Web Scraper Cloud scraping job")
		if err != nil {
			return nil, err
		}
		return wsioScrapingJob(data)
	case "webscraper_io.list_scraping_jobs":
		items, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Web Scraper Cloud scraping job list is missing an array data payload.")
		}
		pagination, err := wsioPagination(record)
		if err != nil {
			return nil, err
		}
		result := []any{}
		for _, item := range items {
			entry := wsioRecord(item)
			if entry == nil {
				return nil, contract.Errorf(contract.ErrProviderRequest, "scraping job must be an object.")
			}
			job, err := wsioScrapingJob(entry)
			if err != nil {
				return nil, err
			}
			result = append(result, job)
		}
		out := map[string]any{"items": result}
		for key, value := range pagination {
			out[key] = value
		}
		return out, nil
	}
	return nil, contract.Errorf(contract.ErrProviderRequest, "Unsupported Web Scraper Cloud action.")
}
