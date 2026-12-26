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

const (
	shortIOBaseURL       = "https://api.short.io"
	shortIOStatisticsURL = "https://statistics.short.io"
)

type shortIOExecutor struct {
	client            *http.Client
	baseURL           string
	statisticsBaseURL string
}

func NewShortIOExecutor() *shortIOExecutor {
	return &shortIOExecutor{
		client: http.DefaultClient, baseURL: shortIOBaseURL, statisticsBaseURL: shortIOStatisticsURL,
	}
}

func (e *shortIOExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Short.io", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body any
	statistics := false

	switch req.ActionID {
	case "short_io.list_domains":
		path = "/api/domains"
	case "short_io.get_domain":
		id, err := shortIOPositiveInt(input, "domainId")
		if err != nil {
			return nil, err
		}
		path = "/domains/" + strconv.Itoa(id)
	case "short_io.list_links":
		id, err := shortIOPositiveInt(input, "domainId")
		if err != nil {
			return nil, err
		}
		path = "/api/links"
		query.Set("domain_id", strconv.Itoa(id))
		if limit, err := shortIOOptionalPositiveInt(input, "limit"); err != nil {
			return nil, err
		} else if limit > 0 {
			query.Set("limit", strconv.Itoa(limit))
		}
		for key, param := range map[string]string{"pageToken": "pageToken", "dateSortOrder": "dateSortOrder"} {
			if value := providers.ProviderOptionalString(input, key); value != "" {
				query.Set(param, value)
			}
		}
	case "short_io.get_link", "short_io.update_link", "short_io.delete_link":
		linkID, err := providers.ProviderInputString(input, "linkId")
		if err != nil {
			return nil, err
		}
		path = "/links/" + providers.JSEncode(linkID)
		switch req.ActionID {
		case "short_io.update_link":
			payload := providers.ProviderCompactMap(map[string]any{
				"originalURL": input["originalURL"], "path": input["path"], "title": input["title"],
				"tags": input["tags"], "archived": input["archived"], "cloaking": input["cloaking"],
				"expiresAt": input["expiresAt"], "redirectType": input["redirectType"],
			})
			if len(payload) == 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "at least one link field is required to update a link.")
			}
			if _, present := payload["redirectType"]; present {
				if err := shortIOValidateRedirectType(payload["redirectType"]); err != nil {
					return nil, err
				}
			}
			if _, present := payload["expiresAt"]; present {
				if err := shortIOValidateExpiresAt(payload["expiresAt"]); err != nil {
					return nil, err
				}
			}
			method = http.MethodPost
			body = payload
		case "short_io.delete_link":
			method = http.MethodDelete
		}
	case "short_io.create_link":
		domain, err := providers.ProviderInputString(input, "domain")
		if err != nil {
			return nil, err
		}
		originalURL, err := providers.ProviderInputString(input, "originalURL")
		if err != nil {
			return nil, err
		}
		method = http.MethodPost
		path = "/links"
		body = providers.ProviderCompactMap(map[string]any{
			"domain": domain, "originalURL": originalURL, "path": input["path"],
			"title": input["title"], "allowDuplicates": input["allowDuplicates"],
		})
	case "short_io.get_link_statistics":
		linkID, err := providers.ProviderInputString(input, "linkId")
		if err != nil {
			return nil, err
		}
		period := providers.ProviderOptionalString(input, "period")
		if period == "custom" {
			if providers.ProviderOptionalString(input, "startDate") == "" || providers.ProviderOptionalString(input, "endDate") == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "startDate and endDate are required when period is custom.")
			}
		}
		statistics = true
		path = "/statistics/link/" + providers.JSEncode(linkID)
		for key, param := range map[string]string{
			"period": "period", "tz": "tz", "clicksChartInterval": "clicksChartInterval",
			"skipTops": "skipTops", "startDate": "startDate", "endDate": "endDate",
		} {
			if value, present := input[key]; present && value != nil {
				query.Set(param, providers.ProviderStringValue(value))
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	base := e.baseURL
	if statistics {
		base = e.statisticsBaseURL
	}
	target := strings.TrimRight(base, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"Authorization": auth.HeaderValue, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(shortIOStatusError(status, payload), secret)
	}
	if req.ActionID == "short_io.list_domains" {
		switch domains := payload.(type) {
		case []any:
			return map[string]any{"domains": domains}, nil
		case map[string]any:
			if list, ok := domains["domains"].([]any); ok {
				return map[string]any{"domains": list}, nil
			}
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "Short.io returned an invalid domains payload.")
	}
	return payload, nil
}

func shortIOPositiveInt(input map[string]any, name string) (int, error) {
	if value, present := input[name]; !present || value == nil || value == "" {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	n, ok := providers.ProviderInteger(input[name])
	if !ok || n <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}
	return n, nil
}

func shortIOOptionalPositiveInt(input map[string]any, name string) (int, error) {
	if value, present := input[name]; !present || value == nil || value == "" {
		return 0, nil
	}
	return shortIOPositiveInt(input, name)
}

func shortIOValidateRedirectType(value any) error {
	n, ok := providers.ProviderInteger(value)
	if !ok || (n != 301 && n != 302 && n != 307 && n != 308) {
		return contract.Errorf(contract.ErrInvalidInput, "redirectType must be one of 301, 302, 307, or 308.")
	}
	return nil
}

func shortIOValidateExpiresAt(value any) error {
	text, ok := value.(string)
	if !ok || text == "" {
		return contract.Errorf(contract.ErrInvalidInput, "expiresAt must be an ISO 8601 timestamp or positive millisecond timestamp string.")
	}
	if n, err := strconv.ParseInt(text, 10, 64); err == nil {
		if n > 0 {
			return nil
		}
		return contract.Errorf(contract.ErrInvalidInput, "expiresAt must be an ISO 8601 timestamp or positive millisecond timestamp string.")
	}
	if _, err := time.Parse(time.RFC3339, text); err != nil {
		return contract.Errorf(contract.ErrInvalidInput, "expiresAt must be an ISO 8601 timestamp or positive millisecond timestamp string.")
	}
	return nil
}

func shortIOStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
