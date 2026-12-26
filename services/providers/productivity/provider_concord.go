package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const concordAPIBaseURL = "https://api.concordnow.com/api/rest/1"

// ConcordExecutor implements Concord user, organization, folder and agreement actions.
type ConcordExecutor struct {
	client  *http.Client
	baseURL string
}

func NewConcordExecutor() *ConcordExecutor {
	return &ConcordExecutor{client: http.DefaultClient, baseURL: concordAPIBaseURL}
}

func (e *ConcordExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var path string
	var query url.Values
	switch req.ActionID {
	case "concord.get_current_user":
		path = "/user/me"
	case "concord.list_organizations":
		path = "/user/me/organizations"
	case "concord.get_organization":
		id, err := concordPositiveInt(req.Input, "organizationId")
		if err != nil {
			return nil, err
		}
		path = "/organizations/" + strconv.Itoa(id)
	case "concord.list_folders":
		id, err := concordPositiveInt(req.Input, "organizationId")
		if err != nil {
			return nil, err
		}
		path = "/user/me/organizations/" + strconv.Itoa(id) + "/folders"
	case "concord.list_agreements":
		id, err := concordPositiveInt(req.Input, "organizationId")
		if err != nil {
			return nil, err
		}
		statuses, ok := req.Input["statuses"].([]any)
		if !ok || len(statuses) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "statuses must be a non-empty array of strings.")
		}
		query = url.Values{}
		for _, status := range statuses {
			text, ok := status.(string)
			if !ok || text == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "statuses must be a non-empty array of strings.")
			}
			query.Add("statuses", text)
		}
		for _, name := range []string{"page", "numberOfItemsByPage"} {
			if value := providers.ProviderStringValue(req.Input[name]); value != "" {
				query.Set(name, value)
			}
		}
		for _, name := range []string{"search", "sortByColumn"} {
			if value := providers.ProviderOptionalString(req.Input, name); value != "" {
				query.Set(name, value)
			}
		}
		for _, name := range []string{"isInboxed", "isBookmarked", "sortByAsc"} {
			if value, ok := req.Input[name].(bool); ok {
				query.Set(name, strconv.FormatBool(value))
			}
		}
		if tagIDs, ok := req.Input["tagIds"].([]any); ok {
			for _, tag := range tagIDs {
				value, present, err := providers.ProviderOptionalInt(map[string]any{"tag": tag}, "tag")
				if err != nil || !present || value < 1 {
					return nil, contract.Errorf(contract.ErrInvalidInput, "tagIds must contain positive integers.")
				}
				query.Add("tagIds", strconv.Itoa(value))
			}
		}
		path = "/user/me/organizations/" + strconv.Itoa(id) + "/agreements"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Concord", providers.APIKeyHeader("X-API-KEY", ""))
	if err != nil {
		return nil, err
	}
	payload, err := providers.DoJSONAPIRequest(ctx, e.client, auth, secret, "Concord", providers.JSONAPIRequest{
		Method:             http.MethodGet,
		BaseURL:            e.baseURL,
		Path:               path,
		Query:              query,
		ErrorMessageFields: []string{"message", "restCode"},
	})
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Concord returned a non-object JSON response.")
	}
	if req.ActionID == "concord.list_organizations" {
		return map[string]any{"organizations": providers.ProviderNullableArray(record["organizations"])}, nil
	}

	return record, nil
}

func concordPositiveInt(input map[string]any, name string) (int, error) {
	value, present, err := providers.ProviderOptionalInt(input, name)
	if err != nil || !present || value < 1 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return value, nil
}
