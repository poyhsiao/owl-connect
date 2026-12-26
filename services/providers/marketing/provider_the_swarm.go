package marketing

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const theSwarmBaseURL = "https://bee.theswarm.com"

type theSwarmExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTheSwarmExecutor() *theSwarmExecutor {
	return &theSwarmExecutor{client: http.DefaultClient, baseURL: theSwarmBaseURL}
}

func (e *theSwarmExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "The Swarm",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("x-api-key", ""),
		Headers: map[string]string{"accept": "application/json", "content-type": "application/json"},
		Message: func(payload any, _ int) string { return providers.ProviderRESTPayloadMessage(payload) },
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "the_swarm.search_profiles", "the_swarm.search_companies":
				if stable, ok, err := providers.OptionalBool(input, "stablePagination"); err != nil {
					return err
				} else if ok && stable {
					if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil || !ok || limit != 1000 {
						return contract.Errorf(contract.ErrInvalidInput, "limit must be 1000 when stablePagination is true.")
					}
				}
			case "the_swarm.fetch_profiles":
				return theSwarmIdentifier(input, []string{"ids", "linkedinNames", "linkedinIds", "linkedinEntityIds"}, "profile")
			case "the_swarm.fetch_companies":
				return theSwarmIdentifier(input, []string{"ids", "linkedinNames", "linkedinIds"}, "company")
			}
			return nil
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			switch action {
			case "the_swarm.search_profiles", "the_swarm.search_companies":
				body := providers.ProviderPickMap(input, "query", "limit", "paginationToken", "stablePagination")
				theSwarmRemap(body, "paginationToken", "pagination_token")
				theSwarmRemap(body, "stablePagination", "stable_pagination")
				if action == "the_swarm.search_profiles" {
					body["in_network_only"] = input["inNetworkOnly"]
				}
				return providers.ProviderCompactMap(body), nil
			case "the_swarm.fetch_profiles":
				body := providers.ProviderPickMap(input, "ids", "linkedinNames", "linkedinIds", "linkedinEntityIds", "fields")
				theSwarmRemap(body, "linkedinNames", "linkedin_names")
				theSwarmRemap(body, "linkedinIds", "linkedin_ids")
				theSwarmRemap(body, "linkedinEntityIds", "linkedin_entity_ids")
				return body, nil
			case "the_swarm.fetch_companies":
				body := providers.ProviderPickMap(input, "ids", "linkedinNames", "linkedinIds", "fields")
				theSwarmRemap(body, "linkedinNames", "linkedin_names")
				theSwarmRemap(body, "linkedinIds", "linkedin_ids")
				return body, nil
			}
			return input, nil
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "The Swarm returned an invalid payload.")
			}
			switch action {
			case "the_swarm.get_credit_usage":
				return map[string]any{"usage": record["usage"], "raw": record}, nil
			case "the_swarm.search_profiles", "the_swarm.search_companies":
				return map[string]any{
					"ids": record["ids"], "totalCount": record["total_count"],
					"paginationToken": record["pagination_token"], "raw": record,
				}, nil
			case "the_swarm.fetch_profiles", "the_swarm.fetch_companies":
				key := "companies"
				if action == "the_swarm.fetch_profiles" {
					key = "profiles"
				}
				results, _ := record["results"].([]any)
				notFound, _ := record["not_found"].([]any)
				if notFound == nil {
					notFound = []any{}
				}
				return map[string]any{key: results, "notFound": notFound, "raw": record}, nil
			}
			return record, nil
		},
		Routes: map[string]providers.RESTRoute{
			"the_swarm.get_credit_usage": {Path: "/credits/usage"},
			"the_swarm.search_profiles":  {Method: http.MethodPost, Path: "/v3/profiles/search", ForwardInput: true},
			"the_swarm.fetch_profiles":   {Method: http.MethodPost, Path: "/v3/profiles/fetch", ForwardInput: true},
			"the_swarm.search_companies": {Method: http.MethodPost, Path: "/v3/companies/search", ForwardInput: true},
			"the_swarm.fetch_companies":  {Method: http.MethodPost, Path: "/v3/companies/fetch", ForwardInput: true},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func theSwarmIdentifier(input map[string]any, keys []string, label string) error {
	for _, key := range keys {
		if items, ok := input[key].([]any); ok && len(items) > 0 {
			return nil
		}
	}
	return contract.Errorf(contract.ErrInvalidInput, "At least one %s identifier array is required.", label)
}

func theSwarmRemap(body map[string]any, from, to string) {
	if value, ok := body[from]; ok {
		delete(body, from)
		body[to] = value
	}
}
