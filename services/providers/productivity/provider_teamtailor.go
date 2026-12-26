package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	teamtailorEUBaseURL  = "https://api.teamtailor.com"
	teamtailorNABaseURL  = "https://api.na.teamtailor.com"
	teamtailorAPIVersion = "20240904"
)

type teamtailorExecutor struct {
	client          *http.Client
	baseURL         string
	overrideBaseURL bool
}

func NewTeamtailorExecutor() *teamtailorExecutor {
	return &teamtailorExecutor{client: http.DefaultClient, baseURL: teamtailorEUBaseURL}
}

var teamtailorListRoutes = map[string]string{
	"teamtailor.list_jobs":        "/v1/jobs",
	"teamtailor.list_departments": "/v1/departments",
	"teamtailor.list_locations":   "/v1/locations",
}

func (e *teamtailorExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if _, ok := teamtailorListRoutes[req.ActionID]; !ok && req.ActionID != "teamtailor.retrieve_job" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	injection := providers.APIKeyHeader("Authorization", "Token token=")
	spec := providers.RESTSpec{
		Label:   "Teamtailor",
		BaseURL: teamtailorEUBaseURL,
		Auth:    injection,
		Headers: map[string]string{"accept": "application/vnd.api+json", "x-api-version": teamtailorAPIVersion},
		Resolver: func(credentials string) (string, providers.APIKeyAuth, string, error) {
			auth, secret, err := providers.ResolveAPIKeySecret(credentials, "Teamtailor", injection)
			if err != nil {
				return "", providers.APIKeyAuth{}, "", err
			}
			var credential struct {
				Stack string `json:"stack"`
			}
			_ = json.Unmarshal([]byte(credentials), &credential)
			baseURL := teamtailorEUBaseURL
			if credential.Stack == "na" {
				baseURL = teamtailorNABaseURL
			}
			if e.overrideBaseURL {
				baseURL = e.baseURL
			}
			return baseURL, auth, secret, nil
		},
		StatusError: func(status int, message string) error {
			if status == http.StatusTooManyRequests {
				return providers.ProviderStatusError(status, message)
			}
			if status == http.StatusUnauthorized || status == http.StatusForbidden {
				return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
			}
			if status >= 400 && status < 500 {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return providers.ProviderStatusError(http.StatusBadGateway, message)
		},
		Message: func(payload any, status int) string {
			if record, ok := payload.(map[string]any); ok {
				if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
					if entry, ok := errors[0].(map[string]any); ok {
						if message := providers.ProviderOptionalString(entry, "detail"); message != "" {
							return message
						}
					}
				}
			}
			if message := providers.ProviderRESTPayloadMessage(payload); message != "" {
				return message
			}
			return "Teamtailor request failed with HTTP " + http.StatusText(status)
		},
		Validate: func(action string, input map[string]any) error {
			if action == "teamtailor.retrieve_job" {
				_, err := providers.ProviderInputString(input, "jobId")
				return err
			}
			if value, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err != nil {
				return err
			} else if ok && value < 1 {
				return contract.Errorf(contract.ErrInvalidInput, "pageSize must be a positive integer.")
			}
			return nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			query := map[string]string{}
			if value, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err == nil && ok {
				query["page[size]"] = providers.ProviderStringValue(value)
			}
			for inputKey, queryKey := range map[string]string{"pageAfter": "page[after]", "pageBefore": "page[before]"} {
				if value := providers.ProviderOptionalString(input, inputKey); value != "" {
					query[queryKey] = value
				}
			}
			if includes, ok, err := providers.ProviderStringList(input, "include"); err == nil && ok {
				query["include"] = strings.Join(includes, ",")
			}
			if action == "teamtailor.list_jobs" {
				for inputKey, queryKey := range map[string]string{
					"departmentId": "filter[department]", "locationId": "filter[location]", "status": "filter[status]", "sort": "sort",
				} {
					if value := providers.ProviderOptionalString(input, inputKey); value != "" {
						query[queryKey] = value
					}
				}
			} else if sort := providers.ProviderOptionalString(input, "sort"); sort != "" {
				query["sort"] = sort
			}
			return query
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Teamtailor response must be an object.")
			}
			data, exists := record["data"]
			if !exists {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Teamtailor response missing data.")
			}
			if action == "teamtailor.retrieve_job" {
				if _, ok := data.(map[string]any); !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Teamtailor job data must be an object.")
				}
			} else if _, ok := data.([]any); !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Teamtailor list data must be an array.")
			}
			out := map[string]any{"data": data, "raw": record}
			if included, ok := record["included"].([]any); ok {
				out["included"] = included
			} else {
				out["included"] = []any{}
			}
			if links, ok := record["links"].(map[string]any); ok {
				out["links"] = links
			} else {
				out["links"] = nil
			}
			if meta, ok := record["meta"].(map[string]any); ok {
				out["meta"] = meta
			} else {
				out["meta"] = nil
			}
			return out, nil
		},
		Routes: map[string]providers.RESTRoute{},
	}
	for id, path := range teamtailorListRoutes {
		spec.Routes[id] = providers.RESTRoute{Path: path}
	}
	spec.Routes["teamtailor.retrieve_job"] = providers.RESTRoute{
		Path: "/v1/jobs/{jobId}", PathParams: map[string]string{"jobId": "jobId"},
	}
	return providers.ExecuteREST(ctx, e.client, spec, req)
}
