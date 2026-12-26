package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const pingdomDefaultBaseURL = "https://api.pingdom.com/api/3.1"

type pingdomExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPingdomExecutor() *pingdomExecutor {
	return &pingdomExecutor{client: http.DefaultClient, baseURL: pingdomDefaultBaseURL}
}

func (e *pingdomExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ProviderAPIKey(req.Credentials, "Pingdom", true)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Pingdom Connection credential needs an apiKey.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var path string
	query := url.Values{}
	switch req.ActionID {
	case "pingdom.list_checks", "pingdom.list_probes":
		path = "/checks"
		if req.ActionID == "pingdom.list_probes" {
			path = "/probes"
		}
		pingdomAddQuery(query, input)
	case "pingdom.get_check":
		id, ok, err := providers.ProviderOptionalNumber(input, "check_id")
		if err != nil || !ok || id != float64(int(id)) || id < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "check_id must be a positive integer.")
		}
		path = "/checks/" + providers.ProviderStringValue(id)
		if _, exists := input["include_teams"]; exists {
			pingdomAddQueryKey(query, input, "include_teams")
		}
	case "pingdom.get_credits":
		path = "/credits"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     providers.ProviderURL(strings.TrimRight(e.baseURL, "/"), "/"+strings.TrimPrefix(path, "/"), query),
		Headers: map[string]string{"accept": "application/json", "authorization": "Bearer " + secret},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "errormessage", "statusdesc", "message", "error")
		if message == "" {
			message = providers.ProviderExtractErrorMessage(raw)
		}
		if message == "" {
			message = "Pingdom request failed"
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Invalid Pingdom JSON response.")
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Pingdom response must be a JSON object.")
	}
	switch req.ActionID {
	case "pingdom.list_checks":
		checks, ok := record["checks"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Invalid pingdom checks list response checks.")
		}
		return map[string]any{"checks": checks, "counts": providers.ProviderNullableObject(record["counts"])}, nil
	case "pingdom.list_probes":
		probes, ok := record["probes"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Invalid pingdom probes response probes.")
		}
		return map[string]any{"probes": probes}, nil
	case "pingdom.get_check":
		check, ok := record["check"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Pingdom check must be an object.")
		}
		return map[string]any{"check": check}, nil
	default:
		credits, ok := record["credits"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Pingdom credits must be an object.")
		}
		return map[string]any{"credits": credits}, nil
	}
}

func pingdomAddQuery(query url.Values, input map[string]any) {
	for key := range input {
		pingdomAddQueryKey(query, input, key)
	}
}

func pingdomAddQueryKey(query url.Values, input map[string]any, key string) {
	value := input[key]
	switch typed := value.(type) {
	case string:
		if typed != "" {
			query.Set(key, typed)
		}
	case float64:
		query.Set(key, providers.ProviderStringValue(typed))
	case bool:
		query.Set(key, providers.ProviderStringValue(typed))
	}
}
