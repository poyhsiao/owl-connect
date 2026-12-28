package security

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const veremarkAPIBaseURL = "https://api.veremark.com/external/v1"

type veremarkExecutor struct {
	client  *http.Client
	baseURL string
}

func NewVeremarkExecutor() *veremarkExecutor {
	return &veremarkExecutor{client: http.DefaultClient, baseURL: veremarkAPIBaseURL}
}

func (e *veremarkExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Veremark", providers.APIKeyHeader("Authorization", "Token "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	method := http.MethodGet
	var path string
	query := url.Values{}
	var body map[string]any
	switch strings.TrimPrefix(req.ActionID, "veremark.") {
	case "list_criteria":
		path = "/criteria/"
	case "list_requests":
		path = "/request/"
		if text := providers.ProviderOptionalString(input, "statusChangeDateFrom"); text != "" {
			query.Set("status_change_date_from", text)
		}
	case "get_request":
		guid, err := providers.ProviderInputString(input, "guid")
		if err != nil {
			return nil, err
		}
		path = "/request/" + providers.JSEncode(guid)
	case "create_request":
		payload, err := veremarkCreateBody(input)
		if err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/request/", payload
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	payload, err := providers.DoJSONAPIRequest(ctx, e.client, auth, secret, "Veremark", providers.JSONAPIRequest{
		Method:  method,
		BaseURL: e.baseURL,
		Path:    path,
		Query:   query,
		Body:    body,
	})
	if err != nil {
		return nil, err
	}
	switch strings.TrimPrefix(req.ActionID, "veremark.") {
	case "list_criteria":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Veremark criteria response must be an array.")
		}
		criteria := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Veremark criterion must be an object.")
			}
			criteria = append(criteria, map[string]any{
				"guid": record["guid"], "name": record["name"], "country": record["country"],
				"checks": veremarkArray(record["checks"]), "raw": record,
			})
		}
		return map[string]any{"criteria": criteria}, nil
	case "list_requests":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Veremark requests response must be an array.")
		}
		requests := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Veremark request must be an object.")
			}
			requests = append(requests, veremarkNormalizeRequest(record))
		}
		return map[string]any{"requests": requests}, nil
	default:
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Veremark request response must be an object.")
		}
		return map[string]any{"request": veremarkNormalizeRequest(record)}, nil
	}
}

func veremarkCreateBody(input map[string]any) (map[string]any, error) {
	criteriaGuid, err := providers.ProviderInputString(input, "criteriaGuid")
	if err != nil {
		return nil, err
	}
	candidate, _, err := providers.ProviderOptionalObject(input, "candidate")
	if err != nil {
		return nil, err
	}
	if candidate == nil {
		candidate = map[string]any{}
	}
	job, _, err := providers.ProviderOptionalObject(input, "job")
	if err != nil {
		return nil, err
	}
	if job == nil {
		job = map[string]any{}
	}
	candidateBody := providers.ProviderCompactMap(map[string]any{
		"first_name":   providers.ProviderOptionalString(candidate, "firstName"),
		"last_name":    providers.ProviderOptionalString(candidate, "lastName"),
		"email":        providers.ProviderOptionalString(candidate, "email"),
		"country_code": providers.ProviderOptionalString(candidate, "countryCode"),
		"phone_number": providers.ProviderOptionalString(candidate, "phoneNumber"),
	})
	for _, key := range []string{"first_name", "last_name", "email"} {
		if text, _ := candidateBody[key].(string); strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "candidate.%s is required.", key)
		}
	}
	jobBody := providers.ProviderCompactMap(map[string]any{
		"role":                   providers.ProviderOptionalString(job, "role"),
		"external_id":            providers.ProviderOptionalString(job, "externalId"),
		"client":                 providers.ProviderOptionalString(job, "client"),
		"additional_information": providers.ProviderOptionalString(job, "additionalInformation"),
	})
	if text, _ := jobBody["role"].(string); strings.TrimSpace(text) == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "job.role is required.")
	}
	body := map[string]any{
		"criteria_guid": criteriaGuid,
		"candidate":     candidateBody,
		"job":           jobBody,
	}
	if webhook, ok, err := providers.ProviderOptionalObject(input, "webhook"); err != nil {
		return nil, err
	} else if ok {
		urlText, err := providers.ProviderInputString(webhook, "url")
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "webhook.url is required.")
		}
		methodText, err := providers.ProviderInputString(webhook, "method")
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "webhook.method is required.")
		}
		body["webhook"] = providers.ProviderCompactMap(map[string]any{
			"url":                 urlText,
			"method":              methodText,
			"authentication_type": providers.ProviderOptionalString(webhook, "authenticationType"),
			"credentials":         providers.ProviderOptionalString(webhook, "credentials"),
		})
	}
	if value, exists := input["sendInitialCandidateEmail"]; exists {
		body["send_initial_candidate_email"] = value
	}
	if text := providers.ProviderOptionalString(input, "assignedUserGuid"); text != "" {
		body["assigned_user_guid"] = text
	}
	return body, nil
}

func veremarkNormalizeRequest(record map[string]any) map[string]any {
	return map[string]any{
		"guid":          record["guid"],
		"status":        record["status"],
		"requestUrl":    record["request_url"],
		"externalId":    record["external_id"],
		"candidateGuid": record["candidate_guid"],
		"checks":        veremarkArray(record["checks"]),
		"raw":           record,
	}
}

func veremarkArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	return items
}
