package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const workizAPIBaseURL = "https://api.workiz.com/api/v1"

type workizExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWorkizExecutor() *workizExecutor {
	return &workizExecutor{client: http.DefaultClient, baseURL: workizAPIBaseURL}
}

func (e *workizExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Workiz", providers.APIKeyPath())
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	var resource, action string
	var query url.Values
	switch req.ActionID {
	case "workiz.list_team_members":
		resource, action = "team", "all"
	case "workiz.list_jobs", "workiz.list_leads":
		if req.ActionID == "workiz.list_jobs" {
			resource = "job"
		} else {
			resource = "lead"
		}
		action = "all"
		query = workizListQuery(input)
	case "workiz.get_job", "workiz.get_lead":
		uuid, err := providers.ProviderInputString(input, "uuid")
		if err != nil {
			return nil, err
		}
		if req.ActionID == "workiz.get_job" {
			resource = "job"
		} else {
			resource = "lead"
		}
		action = "get/" + providers.JSEncode(uuid)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	path := "/" + providers.JSEncode(auth.PathValue) + "/" + resource + "/" + action + "/"
	payload, err := providers.ProviderCallJSON(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     providers.ProviderURL(e.baseURL, path, query),
		Headers: providers.ProviderRequestHeaders(providers.APIKeyAuth{}, nil),
	}, "Workiz", secret)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	items := workizRecords(payload)
	switch req.ActionID {
	case "workiz.list_team_members":
		return map[string]any{"teamMembers": items}, nil
	case "workiz.list_jobs", "workiz.list_leads":
		if req.ActionID == "workiz.list_jobs" {
			jobs := make([]any, 0, len(items))
			for _, item := range items {
				jobs = append(jobs, workizUnwrapData(item))
			}
			return map[string]any{"jobs": jobs}, nil
		}
		return map[string]any{"leads": items}, nil
	case "workiz.get_job", "workiz.get_lead":
		if len(items) == 0 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Workiz did not return the requested record.")
		}
		key := "lead"
		if req.ActionID == "workiz.get_job" {
			key = "job"
		}
		return map[string]any{key: workizUnwrapData(items[0])}, nil
	}
	return map[string]any{"raw": payload}, nil
}

func workizListQuery(input map[string]any) url.Values {
	query := url.Values{}
	if startDate := providers.ProviderOptionalString(input, "startDate"); startDate != "" {
		query.Set("start_date", startDate)
	}
	if offset, ok, err := providers.ProviderOptionalInt(input, "offset"); err == nil && ok {
		query.Set("offset", providers.ProviderStringValue(float64(offset)))
	}
	if records, ok, err := providers.ProviderOptionalInt(input, "records"); err == nil && ok {
		query.Set("records", providers.ProviderStringValue(float64(records)))
	}
	if onlyOpen, ok, err := providers.ProviderOptionalBool(input, "onlyOpen"); err == nil && ok {
		query.Set("only_open", strings.ToLower(strings.TrimSpace(providers.ProviderStringValue(onlyOpen))))
	}
	if statuses, ok, err := providers.ProviderOptionalStrings(input, "statuses"); err == nil && ok {
		for _, status := range statuses {
			query.Add("status", status)
		}
	}
	return query
}

func workizRecords(payload any) []any {
	if payload == nil {
		return nil
	}
	if items, ok := payload.([]any); ok {
		return items
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil
	}
	if data, exists := object["data"]; exists {
		if items, ok := data.([]any); ok {
			return items
		}
		return nil
	}
	return nil
}

func workizUnwrapData(value any) any {
	if object, ok := value.(map[string]any); ok {
		if data, exists := object["data"]; exists {
			return data
		}
	}
	return value
}
