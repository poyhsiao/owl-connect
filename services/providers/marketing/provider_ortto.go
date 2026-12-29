package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	orttoDefaultAPIBaseURL = "https://api.ap3api.com"
	orttoAUAPIBaseURL      = "https://api.au.ap3api.com"
	orttoEUAPIBaseURL      = "https://api.eu.ap3api.com"
)

type orttoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOrttoExecutor() *orttoExecutor {
	return &orttoExecutor{client: http.DefaultClient, baseURL: orttoDefaultAPIBaseURL}
}

type orttoCredential struct {
	APIKey string `json:"apiKey"`
	Region string `json:"region"`
}

func (e *orttoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential orttoCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Ortto Connection credential must be JSON with an apiKey.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	baseURL := e.baseURL
	switch strings.ToLower(strings.TrimSpace(credential.Region)) {
	case "", "default", "global", "us":
		if e.baseURL == orttoDefaultAPIBaseURL {
			baseURL = orttoDefaultAPIBaseURL
		}
	case "au", "australia":
		baseURL = orttoAUAPIBaseURL
	case "eu", "europe":
		baseURL = orttoEUAPIBaseURL
	default:
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Ortto Connection region must be default, au, or eu.")
	}

	var path string
	switch req.ActionID {
	case "ortto.list_people":
		path = "/v1/person/get"
	case "ortto.get_people_by_ids":
		path = "/v1/person/get-by-ids"
	case "ortto.merge_people":
		path = "/v1/person/merge"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	body := make(map[string]any, len(req.Input))
	for key, value := range req.Input {
		if value != nil {
			body[key] = value
		}
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     strings.TrimRight(baseURL, "/") + path,
		Body:    body,
		Headers: map[string]string{"x-api-key": apiKey},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderError("Ortto", apiKey, status, payload), apiKey)
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, apiKey)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Ortto returned an invalid response.")
	}
	contacts := make([]any, 0)
	if rawContacts, ok := record["contacts"].([]any); ok {
		for _, item := range rawContacts {
			if contact, ok := item.(map[string]any); ok {
				contacts = append(contacts, contact)
			}
		}
	}
	if req.ActionID == "ortto.merge_people" {
		return map[string]any{"accepted": true, "contacts": contacts, "raw": record}, nil
	}
	return map[string]any{
		"contacts": contacts, "meta": record["meta"], "offset": record["offset"],
		"next_offset": record["next_offset"], "cursor_id": record["cursor_id"],
		"has_more": record["has_more"], "raw": record,
	}, nil
}
