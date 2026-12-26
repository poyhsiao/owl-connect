package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const octaveDefaultBaseURL = "https://app.octavehq.com"

type octaveExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOctaveExecutor() *octaveExecutor {
	return &octaveExecutor{client: http.DefaultClient}
}

var octaveAgentTypes = map[string]bool{
	"PROSPECTOR": true, "CONTENT": true, "EMAIL": true, "ENRICH_PERSON": true,
	"ENRICH_COMPANY": true, "QUALIFY_PERSON": true, "QUALIFY_COMPANY": true,
	"CALL_PREP": true, "CONTEXT": true,
}

var octaveOrderFields = map[string]bool{"createdAt": true, "updatedAt": true}

var octaveOrderDirections = map[string]bool{"ASC": true, "DESC": true}

var octaveRunPaths = map[string]string{
	"octave.run_enrich_company_agent":  "/api/v2/agents/enrich-company/run",
	"octave.run_enrich_person_agent":   "/api/v2/agents/enrich-person/run",
	"octave.run_qualify_company_agent": "/api/v2/agents/qualify-company/run",
	"octave.run_qualify_person_agent":  "/api/v2/agents/qualify-person/run",
	"octave.run_call_prep_agent":       "/api/v2/agents/call-prep/run",
	"octave.run_context_agent":         "/api/v2/agents/context/run",
}

func (e *octaveExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Octave", providers.APIKeyHeader("api_key", ""))
	if err != nil {
		return nil, err
	}
	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = octaveDefaultBaseURL
	}
	input := req.Input
	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body any

	switch req.ActionID {
	case "octave.validate_api_key":
		path = "/api/v2/api-key/validate"
	case "octave.list_agent_types":
		path = "/api/v2/agents/types"
	case "octave.list_languages":
		path = "/api/v2/agents/languages"
	case "octave.list_agents":
		path = "/api/v2/agents/list"
		if err := octaveListAgentsQuery(input, query); err != nil {
			return nil, err
		}
	case "octave.get_agent":
		path = "/api/v2/agents/get"
		oID, err := providers.ProviderInputString(input, "oId")
		if err != nil {
			return nil, err
		}
		query.Set("oId", oID)
	default:
		runPath, ok := octaveRunPaths[req.ActionID]
		if !ok {
			return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
		}
		if _, err := providers.ProviderInputString(input, "agentOId"); err != nil {
			return nil, err
		}
		method, path = http.MethodPost, runPath
		body = octaveCompact(input)
	}

	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"api_key": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	object, err := providers.ProviderJSONObject(raw, "Octave")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		message := octaveErrorMessage(object)
		if message == "" {
			message = "Octave API request failed."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	metadata := map[string]any{}
	if nested, ok := object["_metadata"].(map[string]any); ok {
		metadata = nested
	}
	switch req.ActionID {
	case "octave.validate_api_key":
		return map[string]any{
			"metadata":           metadata,
			"status":             object["status"],
			"valid":              object["valid"] == true,
			"workspaceOId":       providers.ProviderNullableString(object["workspaceOId"]),
			"workspaceName":      providers.ProviderNullableString(object["workspaceName"]),
			"workspaceDomain":    providers.ProviderNullableString(object["workspaceDomain"]),
			"organizationOId":    providers.ProviderNullableString(object["organizationOId"]),
			"organizationName":   providers.ProviderNullableString(object["organizationName"]),
			"organizationDomain": providers.ProviderNullableString(object["organizationDomain"]),
			"organizationSlug":   providers.ProviderNullableString(object["organizationSlug"]),
			"mcpUrl":             providers.ProviderNullableString(object["mcpUrl"]),
			"credits":            providers.ProviderNullableObject(object["credits"]),
			"raw":                object,
		}, nil
	case "octave.list_agents":
		items, _ := object["data"].([]any)
		if items == nil {
			items = []any{}
		}
		return map[string]any{
			"metadata": metadata,
			"hasNext":  object["hasNext"] == true,
			"total":    octaveNumberOrZero(object["total"]),
			"agents":   items,
			"raw":      object,
		}, nil
	case "octave.get_agent":
		return map[string]any{
			"metadata": metadata,
			"agent":    providers.ProviderNullableObject(object["data"]),
			"raw":      object,
		}, nil
	case "octave.list_agent_types":
		items, _ := object["data"].([]any)
		if items == nil {
			items = []any{}
		}
		return map[string]any{"metadata": metadata, "total": octaveNumberOrZero(object["total"]), "agentTypes": items, "raw": object}, nil
	case "octave.list_languages":
		items, _ := object["data"].([]any)
		if items == nil {
			items = []any{}
		}
		return map[string]any{"metadata": metadata, "languages": items, "raw": object}, nil
	default:
		return map[string]any{
			"metadata": metadata,
			"found":    object["found"] == true,
			"message":  providers.ProviderNullableString(object["message"]),
			"data":     object["data"],
			"raw":      object,
		}, nil
	}
}

func octaveListAgentsQuery(input map[string]any, query url.Values) error {
	for _, pair := range [][2]string{{"type", "type"}, {"query", "query"}, {"orderField", "orderField"}, {"orderDirection", "orderDirection"}} {
		if value := providers.ProviderOptionalString(input, pair[0]); value != "" {
			switch pair[0] {
			case "type":
				if !octaveAgentTypes[value] {
					return contract.Errorf(contract.ErrInvalidInput, "type is not a supported agent type.")
				}
			case "orderField":
				if !octaveOrderFields[value] {
					return contract.Errorf(contract.ErrInvalidInput, "orderField must be createdAt or updatedAt.")
				}
			case "orderDirection":
				if !octaveOrderDirections[value] {
					return contract.Errorf(contract.ErrInvalidInput, "orderDirection must be ASC or DESC.")
				}
			}
			query.Set(pair[1], value)
		}
	}
	for _, key := range []string{"offset", "limit"} {
		value, ok, err := providers.ProviderOptionalInt(input, key)
		if err != nil {
			return contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", key)
		}
		if !ok {
			continue
		}
		if key == "limit" && value < 1 {
			return contract.Errorf(contract.ErrInvalidInput, "limit must be at least 1.")
		}
		if key == "offset" && value < 0 {
			return contract.Errorf(contract.ErrInvalidInput, "offset must be non-negative.")
		}
		query.Set(key, strconv.Itoa(value))
	}
	if value, ok := input["includeExperiments"].(bool); ok {
		query.Set("includeExperiments", strconv.FormatBool(value))
	}
	return nil
}

func octaveCompact(input map[string]any) map[string]any {
	body := make(map[string]any, len(input))
	for key, value := range input {
		if value != nil {
			body[key] = value
		}
	}
	return body
}

func octaveErrorMessage(object map[string]any) string {
	if text := providers.ProviderOptionalString(object, "message"); text != "" {
		return text
	}
	if metadata, ok := object["_metadata"].(map[string]any); ok {
		if text := providers.ProviderOptionalString(metadata, "message"); text != "" {
			return text
		}
	}
	return ""
}

func octaveNumberOrZero(value any) float64 {
	number, _ := value.(float64)
	return number
}
