package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const aktaBaseURL = "https://api.akta.pro/api"

type aktaRoute struct {
	method  string
	path    string
	timeout time.Duration
}

var aktaRoutes = map[string]aktaRoute{
	"search_news":           {method: http.MethodGet, path: "/v1/news/"},
	"search_companies":      {method: http.MethodGet, path: "/v1/company/search/"},
	"enrich_company":        {method: http.MethodGet, path: "/v1/company/enrichment/"},
	"get_product_reviews":   {method: http.MethodGet, path: "/v1/company/product-reviews/"},
	"get_employee_reviews":  {method: http.MethodGet, path: "/v1/company/employee-reviews/"},
	"search_industries":     {method: http.MethodGet, path: "/v1/industry/search/"},
	"get_headcount_trends":  {method: http.MethodGet, path: "/v1/company/headcount-trends/", timeout: 150 * time.Second},
	"get_job_posts":         {method: http.MethodGet, path: "/v1/company/jobs/", timeout: 180 * time.Second},
	"get_social_posts":      {method: http.MethodGet, path: "/v1/company/posts/", timeout: 150 * time.Second},
	"get_website_traffic":   {method: http.MethodGet, path: "/v1/company/website-traffic/", timeout: 60 * time.Second},
	"add_company":           {method: http.MethodPost, path: "/v1/company/addition-requests/"},
	"get_request_status":    {method: http.MethodGet, path: "/v1/status/{request_id}/"},
	"generate_company_list": {method: http.MethodPost, path: "/v1/list/generate/companies/", timeout: 90 * time.Second},
	"build_filters":         {method: http.MethodPost, path: "/v1/list/filter-builder/"},
}

// AktaExecutor implements the Akta company intelligence actions, including the
// asynchronous company-addition handle.
type AktaExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewAktaExecutor() *AktaExecutor {
	return &AktaExecutor{}
}

func (e *AktaExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return aktaBaseURL
}

func (e *AktaExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *AktaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Akta", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	name := strings.TrimPrefix(req.ActionID, "akta.")
	var body map[string]any
	if name == "get_addition_result" {
		handle, ok := req.Input["handle"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "handle must be an object.")
		}
		if company, ok := handle["company"].(map[string]any); ok {
			return map[string]any{"status": "completed", "company": company}, nil
		}
		requestID, ok := handle["request_id"].(string)
		if !ok || strings.TrimSpace(requestID) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "handle.request_id must be a non-empty string.")
		}
		body, err = e.request(ctx, auth.HeaderValue, "get_request_status", map[string]any{"request_id": requestID})
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}

		return aktaNormalizeStatus(body)
	}

	if _, ok := aktaRoutes[name]; !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	body, err = e.request(ctx, auth.HeaderValue, name, req.Input)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	switch name {
	case "get_request_status":
		return aktaNormalizeStatus(body)
	case "add_company":
		return aktaAdditionHandle(body)
	}

	return body, nil
}

func (e *AktaExecutor) request(ctx context.Context, apiKey, name string, input map[string]any) (map[string]any, error) {
	route := aktaRoutes[name]
	path := route.path
	if strings.Contains(path, "{request_id}") {
		requestID := providers.ProviderStringValue(input["request_id"])
		path = strings.ReplaceAll(path, "{request_id}", url.PathEscape(requestID))
	}
	target := e.baseURL() + path

	call := providers.ProviderCall{
		Method:  route.method,
		Timeout: route.timeout,
		Headers: map[string]string{"x-api-key": apiKey, "content-type": "application/json"},
	}
	if route.method == http.MethodGet {
		query := url.Values{}
		for key, value := range input {
			if key == "request_id" || value == nil {
				continue
			}
			if items, ok := value.([]any); ok {
				for _, item := range items {
					query.Add(key, aktaValueString(item))
				}
				continue
			}
			query.Set(key, aktaValueString(value))
		}
		if encoded := query.Encode(); encoded != "" {
			target += "?" + encoded
		}
	} else {
		call.Body = input
	}
	call.URL = target

	raw, status, err := providers.DoProviderCall(ctx, e.client(), call)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNoContent && (name == "search_news" || name == "search_companies" || name == "search_industries") {
		return map[string]any{"data": []any{}}, nil
	}

	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		payload = nil
	}
	if status < 200 || status >= 300 {
		return nil, aktaStatusError(status, payload)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Akta response must be an object.")
	}

	return record, nil
}

func aktaValueString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case int:
		return strconv.Itoa(typed)
	default:
		return providers.ProviderStringValue(value)
	}
}

func aktaStatusError(status int, payload any) error {
	record, _ := payload.(map[string]any)
	nested, _ := record["error"].(map[string]any)
	message := ""
	for _, candidate := range []any{record["detail"], record["message"], nested["message"], record["error"]} {
		if text, ok := candidate.(string); ok && strings.TrimSpace(text) != "" {
			message = strings.TrimSpace(text)
			break
		}
	}
	code := ""
	for _, candidate := range []any{record["code"], nested["code"]} {
		if text, ok := candidate.(string); ok && strings.TrimSpace(text) != "" {
			code = strings.TrimSpace(text)
			break
		}
	}
	detail := message
	if code != "" {
		detail = code
		if message != "" {
			detail += ": " + message
		}
	}
	text := "Akta request failed (" + strconv.Itoa(status) + ")"
	if detail != "" {
		text += ": " + detail
	}

	return providers.ProviderStatusError(status, text)
}

func aktaNormalizeStatus(body map[string]any) (map[string]any, error) {
	data, ok := body["data"].(map[string]any)
	if !ok {
		data = body
	}
	detail, _ := data["detail"].(map[string]any)
	status := ""
	for _, candidate := range []any{detail["status"], data["status"]} {
		if text, ok := candidate.(string); ok && strings.TrimSpace(text) != "" {
			status = text
			break
		}
	}
	if status == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Akta response is missing request status.")
	}
	out := map[string]any{}
	for key, value := range body {
		out[key] = value
	}
	for key, value := range data {
		out[key] = value
	}
	out["status"] = status

	return out, nil
}

func aktaAdditionHandle(body map[string]any) (map[string]any, error) {
	result, ok := body["data"].(map[string]any)
	if !ok {
		result = body
	}
	company, _ := result["company"].(map[string]any)
	requestID, _ := result["request_id"].(string)
	out := map[string]any{}
	for key, value := range body {
		out[key] = value
	}
	for key, value := range result {
		out[key] = value
	}
	if alreadyExists, _ := result["already_exists"].(bool); alreadyExists && company != nil {
		out["handle"] = map[string]any{"company": company}

		return out, nil
	}
	if alreadyExists, _ := result["already_exists"].(bool); !alreadyExists && requestID != "" {
		out["handle"] = map[string]any{"request_id": requestID}

		return out, nil
	}

	return nil, contract.Errorf(contract.ErrProviderRequest, "Akta addition response is missing a request ID or existing company.")
}
