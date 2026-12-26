package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const hrPartnerDefaultBaseURL = "https://api.hrpartner.io"

type hrPartnerExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHrPartnerExecutor() *hrPartnerExecutor {
	return &hrPartnerExecutor{client: http.DefaultClient, baseURL: hrPartnerDefaultBaseURL}
}

func (e *hrPartnerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "HR Partner", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	action := strings.TrimPrefix(req.ActionID, "hr_partner.")
	path, key, isArray := "", "", false
	query := url.Values{}
	switch action {
	case "get_company":
		path, key = "/company", "company"
		for _, field := range []string{"custom_fields", "active_modules"} {
			providers.SetQueryString(query, field, providers.ProviderOptionalString(req.Input, field))
		}
	case "list_employees":
		path, key, isArray = "/employees", "employees", true
		hrPartnerQuery(query, req.Input)
	case "get_employee":
		code, err := providers.ProviderInputString(req.Input, "employee_code")
		if err != nil {
			return nil, err
		}
		path, key = "/employee/"+providers.JSEncode(code), "employee"
	case "list_lookups":
		name, err := providers.ProviderInputString(req.Input, "lookup_name")
		if err != nil {
			return nil, err
		}
		path, key, isArray = "/lookups/"+providers.JSEncode(name), "lookups", true
	case "list_job_listings":
		path, key, isArray = "/jobs", "jobs", true
		hrPartnerQuery(query, req.Input)
	case "get_job_listing":
		id, err := providers.ProviderInputString(req.Input, "job_id")
		if err != nil {
			return nil, err
		}
		path, key = "/job/"+providers.JSEncode(id), "job"
	case "list_applicants":
		path, key, isArray = "/applicants", "applicants", true
		hrPartnerQuery(query, req.Input)
	case "get_applicant":
		id, err := providers.ProviderInputString(req.Input, "applicant_id")
		if err != nil {
			return nil, err
		}
		path, key = "/applicant/"+providers.JSEncode(id), "applicant"
	case "list_applications":
		id, err := providers.ProviderInputString(req.Input, "job_id")
		if err != nil {
			return nil, err
		}
		path, key, isArray = "/applications/"+providers.JSEncode(id), "applications", true
		for _, field := range []string{"source", "stage", "submitted_at_from", "submitted_at_to"} {
			providers.SetQueryString(query, field, providers.ProviderOptionalString(req.Input, field))
		}
		for _, field := range []string{"is_flagged", "is_archived", "is_hired", "is_read"} {
			if value, ok, err := providers.OptionalBool(req.Input, field); err != nil {
				return nil, err
			} else if ok {
				query.Set(field, strconv.FormatBool(value))
			}
		}
	case "get_application":
		id, ok, err := providers.ProviderOptionalInt(req.Input, "application_id")
		if err != nil || !ok || id <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "application_id must be a positive integer.")
		}
		path, key = "/application/"+strconv.Itoa(id), "application"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	payload, err := providers.APIKeyCall(ctx, e.client, "HR Partner", auth, secret, providers.ProviderCall{
		Method: http.MethodGet, URL: target,
	})
	if err != nil {
		return nil, err
	}
	if isArray {
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "HR Partner returned an invalid %s response.", key)
		}
		return map[string]any{key: items}, nil
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "HR Partner returned an invalid %s response.", key)
	}

	return map[string]any{key: object}, nil
}

func hrPartnerQuery(query url.Values, input map[string]any) {
	for name, value := range input {
		switch typed := value.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				query.Set(name, strings.TrimSpace(typed))
			}
		case int:
			query.Set(name, strconv.Itoa(typed))
		case float64:
			query.Set(name, providers.ProviderStringValue(typed))
		case bool:
			query.Set(name, strconv.FormatBool(typed))
		}
	}
}
