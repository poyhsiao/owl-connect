package productivity

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const freshteamDefaultBaseURL = "https://acme.freshteam.com"

type freshteamExecutor struct {
	client          *http.Client
	baseURL         string
	overrideBaseURL bool
}

func NewFreshteamExecutor() *freshteamExecutor {
	return &freshteamExecutor{client: http.DefaultClient, baseURL: freshteamDefaultBaseURL}
}

func (e *freshteamExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		Domain string `json:"domain"`
	}
	spec := providers.RESTSpec{
		Label: "Freshteam",
		Auth:  providers.APIKeyHeader("Authorization", "Bearer "),
		Resolver: func(credentials string) (string, providers.APIKeyAuth, string, error) {
			auth, secret, err := providers.ResolveAPIKeySecret(credentials, "Freshteam", providers.APIKeyHeader("Authorization", "Bearer "))
			if err != nil {
				return "", providers.APIKeyAuth{}, "", err
			}
			credential.Domain = ""
			if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
				return "", providers.APIKeyAuth{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The Freshteam Connection credential must be JSON with an apiKey.")
			}
			domain, err := freshteamDomain(credential.Domain)
			if err != nil {
				return "", providers.APIKeyAuth{}, "", err
			}
			baseURL := "https://" + domain + ".freshteam.com"
			if e.overrideBaseURL {
				baseURL = e.baseURL
			}
			return baseURL, auth, secret, nil
		},
		Routes: map[string]providers.RESTRoute{
			"freshteam.list_employees":                   {Path: "/api/employees"},
			"freshteam.get_employee":                     {Path: "/api/employees/{employeeId}", PathParams: map[string]string{"employeeId": "employeeId"}, NotFoundAsInvalidInput: true},
			"freshteam.list_employee_fields":             {Path: "/api/employee_fields"},
			"freshteam.list_job_postings":                {Path: "/api/job_postings"},
			"freshteam.get_job_posting":                  {Path: "/api/job_postings/{jobPostingId}", PathParams: map[string]string{"jobPostingId": "jobPostingId"}, NotFoundAsInvalidInput: true},
			"freshteam.list_job_posting_fields":          {Path: "/api/job_posting_fields"},
			"freshteam.list_applicant_fields":            {Path: "/api/job_postings/{jobPostingId}/applicant_fields", PathParams: map[string]string{"jobPostingId": "jobPostingId"}, NotFoundAsInvalidInput: true},
			"freshteam.list_candidate_sources":           {Path: "/api/candidate_sources"},
			"freshteam.list_candidate_source_categories": {Path: "/api/candidate_source_categories"},
		},
		Validate: func(action string, input map[string]any) error {
			if action == "freshteam.get_employee" {
				return freshteamPositiveInt(input, "employeeId")
			}
			if action == "freshteam.get_job_posting" || action == "freshteam.list_applicant_fields" {
				return freshteamPositiveInt(input, "jobPostingId")
			}
			return nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			page, ok, _ := providers.ProviderOptionalInt(input, "page")
			if !ok || page <= 0 {
				page = 1
			}
			query := map[string]string{"page": fmt.Sprintf("%d", page)}
			switch action {
			case "freshteam.list_employees":
				for key, source := range map[string]string{
					"status": "status", "first_name": "firstName", "last_name": "lastName",
					"personal_email": "personalEmail", "official_email": "officialEmail",
					"employee_type": "employeeType", "department": "departmentId",
					"business_unit": "businessUnitId", "reporting_manager": "reportingManagerId",
					"updated_since": "updatedSince", "sort": "sort", "sort_type": "sortType",
					"draft": "draft", "terminated": "terminated", "deleted": "deleted",
				} {
					freshteamQuery(query, key, input[source])
				}
				if list, ok := input["locationIds"].([]any); ok {
					parts := make([]string, 0, len(list))
					for _, item := range list {
						parts = append(parts, providers.ProviderStringValue(item))
					}
					if len(parts) > 0 {
						query["location"] = strings.Join(parts, ",")
					}
				}
			case "freshteam.get_employee":
				freshteamQuery(query, "include", freshteamStringList(input["include"]))
			case "freshteam.list_job_postings":
				for key, source := range map[string]string{
					"status": "status", "title": "title", "type": "type",
					"department": "departmentId", "location": "locationId", "remote": "remote",
					"location_city": "locationCity", "location_country": "locationCountry",
				} {
					freshteamQuery(query, key, input[source])
				}
			}
			return query
		},
		Message:     freshteamErrorMessage,
		StatusError: freshteamStatusError,
		Transform: func(action string, payload any, headers http.Header, input map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Freshteam response must be an object.")
			}
			page, _, _ := providers.ProviderOptionalInt(input, "page")
			if page <= 0 {
				page = 1
			}
			pagination := freshteamPagination(headers, page)
			switch action {
			case "freshteam.list_employees":
				return map[string]any{"employees": freshteamArray(record, "employees"), "pagination": pagination}, nil
			case "freshteam.get_employee":
				return map[string]any{"employee": freshteamObject(record, "employee")}, nil
			case "freshteam.list_employee_fields":
				return map[string]any{"employeeFields": freshteamArray(record, "employee_fields"), "pagination": pagination}, nil
			case "freshteam.list_job_postings":
				return map[string]any{"jobPostings": freshteamArray(record, "job_postings"), "pagination": pagination}, nil
			case "freshteam.get_job_posting":
				return map[string]any{"jobPosting": freshteamObject(record, "job_posting")}, nil
			case "freshteam.list_job_posting_fields":
				return map[string]any{"jobPostingFields": freshteamArray(record, "job_posting_fields"), "pagination": pagination}, nil
			case "freshteam.list_applicant_fields":
				return map[string]any{"applicantFields": freshteamArray(record, "applicant_fields"), "pagination": pagination}, nil
			case "freshteam.list_candidate_sources":
				return map[string]any{"candidateSources": freshteamArray(record, "candidate_sources"), "pagination": pagination}, nil
			case "freshteam.list_candidate_source_categories":
				return map[string]any{"candidateSourceCategories": freshteamArray(record, "candidate_source_categories"), "pagination": pagination}, nil
			default:
				return record, nil
			}
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func freshteamDomain(raw string) (string, error) {
	domain := strings.TrimSpace(raw)
	domain = strings.TrimPrefix(strings.TrimPrefix(domain, "https://"), "http://")
	domain = strings.TrimRight(domain, "/")
	domain = strings.TrimSuffix(strings.ToLower(domain), ".freshteam.com")
	if domain == "" || strings.HasPrefix(domain, "-") || strings.HasSuffix(domain, "-") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "Freshteam requires a valid domain in the Connection credential.")
	}
	for _, char := range domain {
		if !(char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '-') {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "Freshteam requires a valid domain in the Connection credential.")
		}
	}
	return domain, nil
}

func freshteamPositiveInt(input map[string]any, key string) error {
	value, ok, err := providers.ProviderOptionalInt(input, key)
	if err != nil || !ok || value < 1 {
		return contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", key)
	}
	return nil
}

func freshteamQuery(query map[string]string, key string, value any) {
	if text := providers.ProviderStringValue(value); text != "" {
		query[key] = text
	}
}

func freshteamStringList(value any) string {
	items, ok := value.([]any)
	if !ok {
		return ""
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		if text := providers.ProviderStringValue(item); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, ",")
}

func freshteamArray(value any, key string) []any {
	if items, ok := value.([]any); ok {
		return items
	}
	if record, ok := value.(map[string]any); ok {
		if items, ok := record[key].([]any); ok {
			return items
		}
	}
	return nil
}

func freshteamObject(value any, key string) map[string]any {
	if record, ok := value.(map[string]any); ok {
		if nested, ok := record[key].(map[string]any); ok {
			return nested
		}
		return record
	}
	return nil
}

func freshteamPagination(headers http.Header, page int) map[string]any {
	totalPages := any(nil)
	if value, err := strconv.Atoi(strings.TrimSpace(headers.Get("total-pages"))); err == nil && value > 0 {
		totalPages = value
	}
	totalObjects := any(nil)
	if value, err := strconv.Atoi(strings.TrimSpace(headers.Get("total-objects"))); err == nil && value >= 0 {
		totalObjects = value
	}
	var link any
	if value := headers.Get("link"); value != "" {
		link = value
	}
	hasMore := false
	if totalPages != nil {
		hasMore = page < totalPages.(int)
	} else {
		hasMore = strings.Contains(headers.Get("link"), `rel="next"`)
	}
	nextPage := any(nil)
	if hasMore {
		nextPage = page + 1
	}
	return map[string]any{
		"page": page, "hasMore": hasMore, "nextPage": nextPage,
		"totalPages": totalPages, "totalObjects": totalObjects, "link": link,
	}
}

func freshteamErrorMessage(payload any, status int) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "description", "error"} {
		if value, ok := record[key].(string); ok && value != "" {
			return value
		}
	}
	if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
		if first, ok := errors[0].(map[string]any); ok {
			for _, key := range []string{"message", "description"} {
				if value, ok := first[key].(string); ok && value != "" {
					return value
				}
			}
		}
	}
	return fmt.Sprintf("Freshteam request failed with HTTP %d", status)
}

func freshteamStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity || status == http.StatusNotFound {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(http.StatusBadGateway, message)
}
