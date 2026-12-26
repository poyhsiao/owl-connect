package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const peecBaseURL = "https://api.peec.ai/customer/v1"

type peecExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPeecExecutor() *peecExecutor {
	return &peecExecutor{client: http.DefaultClient, baseURL: peecBaseURL}
}

var peecReportPaths = map[string]string{
	"peec.get_brands_report":  "/reports/brands",
	"peec.get_domains_report": "/reports/domains",
	"peec.get_urls_report":    "/reports/urls",
}

var peecReportFields = map[string]string{
	"projectId":             "project_id",
	"limit":                 "limit",
	"offset":                "offset",
	"startDate":             "start_date",
	"endDate":               "end_date",
	"previousStartDate":     "previous_start_date",
	"previousEndDate":       "previous_end_date",
	"includePreviousPeriod": "include_previous_period",
	"dimensions":            "dimensions",
	"filters":               "filters",
	"having":                "having",
	"orderBy":               "order_by",
}

func (e *peecExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Peec AI", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	path := "/projects"
	query := url.Values{}
	var body map[string]any
	if reportPath, isReport := peecReportPaths[req.ActionID]; isReport {
		method, path = http.MethodPost, reportPath
		body = map[string]any{}
		for source, target := range peecReportFields {
			if value := input[source]; value != nil {
				body[target] = value
			}
		}
	} else if req.ActionID != "peec.list_projects" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	} else {
		for source, target := range map[string]string{
			"limit": "limit", "offset": "offset", "externalId": "external_id",
			"startDate": "start_date", "endDate": "end_date",
		} {
			if value := input[source]; value != nil {
				query.Set(target, providers.ProviderStringValue(value))
			}
		}
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"x-api-key": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(peecErrorMessage(payload, status), secret)
		if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	if path == "/projects" {
		record, _ := payload.(map[string]any)
		items, _ := record["data"].([]any)
		projects := make([]any, 0, len(items))
		for _, item := range items {
			project, ok := item.(map[string]any)
			if !ok {
				continue
			}
			copied := make(map[string]any, len(project)+4)
			for key, value := range project {
				copied[key] = value
			}
			for source, target := range map[string]string{
				"country_code": "countryCode", "language_code": "languageCode",
				"external_id": "externalId", "created_at": "createdAt",
			} {
				if value, ok := project[source]; ok {
					copied[target] = value
				}
			}
			projects = append(projects, copied)
		}
		return map[string]any{"projects": projects}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Peec AI report response did not include data.")
	}
	rows, ok := record["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Peec AI report response did not include data.")
	}
	return map[string]any{"rows": rows}, nil
}

func peecErrorMessage(payload any, status int) string {
	if message := providers.ProviderErrorMessage(payload); message != "" {
		return message
	}
	return "Peec AI request failed with HTTP " + strconv.Itoa(status) + "."
}
