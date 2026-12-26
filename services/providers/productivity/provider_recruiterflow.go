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

const recruiterflowAPIBaseURL = "https://api.recruiterflow.com"

type recruiterflowExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRecruiterflowExecutor() *recruiterflowExecutor {
	return &recruiterflowExecutor{client: http.DefaultClient, baseURL: recruiterflowAPIBaseURL}
}

func (e *recruiterflowExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "Recruiterflow")
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path, query, resultKey, err := recruiterflowRequestSpec(req.ActionID, input)
	if err != nil {
		return nil, err
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"RF-Api-Key": secret},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "Recruiterflow"), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Recruiterflow returned an invalid payload.")
	}
	result := map[string]any{"raw": record}
	switch resultKey {
	case "jobs", "candidates", "users":
		items, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Recruiterflow %s response is missing data.", resultKey)
		}
		result[resultKey] = items
		result["totalItems"] = recruiterflowTotalItems(record)
		if resultKey == "candidates" {
			result["rank"] = providers.ProviderNullableObject(record["rank"])
		}
	case "job", "user":
		result[resultKey] = record
	default:
		data, ok := record["data"].(map[string]any)
		if !ok {
			data = record
		}
		result[resultKey] = data
	}

	return result, nil
}

func recruiterflowRequestSpec(action string, input map[string]any) (string, url.Values, string, error) {
	query := url.Values{}
	switch action {
	case "recruiterflow.list_jobs":
		recruiterflowSetQuery(query, input, map[string]string{"itemsPerPage": "items_per_page", "currentPage": "current_page", "includeCount": "include_count", "includeNotes": "include_notes", "includeDescription": "include_description"})
		recruiterflowSetBoolFlag(query, input, "onlyOpen", "only_open")
		return "/api/external/job/list", query, "jobs", nil
	case "recruiterflow.get_job":
		id, err := providers.ProviderInputString(input, "jobId")
		if err != nil {
			return "", nil, "", err
		}
		query.Set("job_id", strings.TrimSpace(id))
		recruiterflowSetBoolFlag(query, input, "includeStages", "include_stages")
		return "/api/external/job", query, "job", nil
	case "recruiterflow.list_candidates":
		recruiterflowSetQuery(query, input, map[string]string{"itemsPerPage": "items_per_page", "currentPage": "current_page", "includeCount": "include_count"})
		recruiterflowSetBoolFlag(query, input, "includeFiles", "include_files")
		recruiterflowSetBoolFlag(query, input, "includeNotes", "include_notes")
		return "/api/external/candidate/list", query, "candidates", nil
	case "recruiterflow.get_candidate":
		id, err := providers.ProviderInputString(input, "candidateId")
		if err != nil {
			return "", nil, "", err
		}
		query.Set("id", strings.TrimSpace(id))
		return "/api/external/candidate/get", query, "candidate", nil
	case "recruiterflow.list_users":
		recruiterflowSetQuery(query, input, map[string]string{"includeCount": "include_count"})
		return "/api/external/user/list", query, "users", nil
	case "recruiterflow.get_user":
		userID, ok, err := providers.ProviderOptionalInt(input, "userId")
		if err != nil {
			return "", nil, "", err
		}
		email := providers.ProviderOptionalString(input, "email")
		if !ok && email == "" {
			return "", nil, "", contract.Errorf(contract.ErrInvalidInput, "userId or email is required.")
		}
		if ok {
			query.Set("id", strconv.Itoa(userID))
		}
		if email != "" {
			query.Set("email", email)
		}
		return "/api/external/user/get", query, "user", nil
	default:
		return "", nil, "", contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func recruiterflowSetQuery(query url.Values, input map[string]any, mapping map[string]string) {
	for inputKey, queryKey := range mapping {
		if value, ok := input[inputKey]; ok && value != nil {
			query.Set(queryKey, providers.ProviderStringValue(value))
		}
	}
}

func recruiterflowSetBoolFlag(query url.Values, input map[string]any, inputKey, queryKey string) {
	value, ok := input[inputKey].(bool)
	if ok {
		if value {
			query.Set(queryKey, "1")
		} else {
			query.Set(queryKey, "0")
		}
	}
}

func recruiterflowTotalItems(record map[string]any) any {
	if value, ok := providers.ProviderInteger(record["total_items"]); ok {
		return value
	}
	if value, ok := providers.ProviderInteger(record["totalItems"]); ok {
		return value
	}

	return nil
}
