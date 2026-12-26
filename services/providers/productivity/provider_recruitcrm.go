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

const recruitcrmAPIBaseURL = "https://api.recruitcrm.io/v1"

type recruitcrmExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRecruitcrmExecutor() *recruitcrmExecutor {
	return &recruitcrmExecutor{client: http.DefaultClient, baseURL: recruitcrmAPIBaseURL}
}

type recruitcrmSpec struct {
	path     string
	key      string
	inputKey string
}

var recruitcrmSpecs = map[string]recruitcrmSpec{
	"list_candidates": {path: "/candidates", key: "candidates"},
	"get_candidate":   {path: "/candidates", key: "candidate", inputKey: "candidate"},
	"list_contacts":   {path: "/contacts", key: "contacts"},
	"get_contact":     {path: "/contacts", key: "contact", inputKey: "contact"},
	"list_companies":  {path: "/companies", key: "companies"},
	"get_company":     {path: "/companies", key: "company", inputKey: "company"},
	"list_jobs":       {path: "/jobs", key: "jobs"},
	"get_job":         {path: "/jobs", key: "job", inputKey: "job"},
}

func (e *recruitcrmExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := recruitcrmSpecs[strings.TrimPrefix(req.ActionID, "recruitcrm.")]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Recruit CRM", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := spec.path
	query := url.Values{}
	if spec.inputKey != "" {
		id, err := providers.ProviderInputString(input, spec.inputKey)
		if err != nil {
			return nil, err
		}
		path += "/" + providers.JSEncode(strings.TrimSpace(id))
	} else {
		for _, key := range []string{"page", "limit"} {
			if value, ok, err := providers.ProviderOptionalInt(input, key); err != nil {
				return nil, err
			} else if ok {
				query.Set(key, strconv.Itoa(value))
			}
		}
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "Recruit CRM"), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Recruit CRM returned an invalid payload.")
	}
	if spec.inputKey == "" {
		items, ok := record[spec.key].([]any)
		if !ok {
			items, ok = record["data"].([]any)
		}
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Recruit CRM %s response is missing items.", spec.key)
		}
		pagination, _ := record["pagination"].(map[string]any)
		if pagination == nil {
			pagination = map[string]any{}
		}
		return map[string]any{spec.key: items, "pagination": pagination, "raw": record}, nil
	}
	object, ok := record[spec.key].(map[string]any)
	if !ok {
		object, ok = record["data"].(map[string]any)
	}
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Recruit CRM %s response is missing data.", spec.key)
	}

	return map[string]any{spec.key: object, "raw": record}, nil
}
