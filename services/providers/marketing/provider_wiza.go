package marketing

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const wizaDefaultBaseURL = "https://wiza.co"

type wizaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWizaExecutor() *wizaExecutor {
	return &wizaExecutor{client: http.DefaultClient, baseURL: wizaDefaultBaseURL}
}

func (e *wizaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	return providers.ExecuteREST(ctx, e.client, providers.RESTSpec{
		Label:   "Wiza",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Prepare: wizaPrepare,
		Routes: map[string]providers.RESTRoute{
			"wiza.get_credits": {
				Method: http.MethodGet,
				Path:   "/api/meta/credits",
			},
			"wiza.get_individual_reveal": {
				Method:     http.MethodGet,
				Path:       "/api/individual_reveals/{id}",
				PathParams: map[string]string{"id": "id"},
				Required:   []string{"id"},
			},
			"wiza.get_list": {
				Method:     http.MethodGet,
				Path:       "/api/lists/{id}",
				PathParams: map[string]string{"id": "id"},
				Required:   []string{"id"},
			},
			"wiza.prospect_search": {
				Method:       http.MethodPost,
				Path:         "/api/prospects/search",
				ForwardInput: true,
				Required:     []string{"filters"},
			},
			"wiza.start_individual_reveal": {
				Method:       http.MethodPost,
				Path:         "/api/individual_reveals",
				ForwardInput: true,
				Required:     []string{"individual_reveal", "enrichment_level"},
			},
		},
		Message: func(payload any, _ int) string {
			record, ok := payload.(map[string]any)
			if !ok {
				return ""
			}
			for _, key := range []string{"message", "error", "detail"} {
				if message := providers.ProviderOptionalString(record, key); message != "" {
					return message
				}
			}
			if nested, ok := record["error"].(map[string]any); ok {
				if message := providers.ProviderOptionalString(nested, "message"); message != "" {
					return message
				}
			}
			if nested, ok := record["status"].(map[string]any); ok {
				return providers.ProviderOptionalString(nested, "message")
			}
			return ""
		},
	}, req)
}

func wizaPrepare(action string, input map[string]any) (map[string]any, error) {
	if action != "wiza.start_individual_reveal" {
		return input, nil
	}
	out := make(map[string]any, len(input))
	for key, value := range input {
		out[key] = value
	}
	reveal, ok := input["individual_reveal"].(map[string]any)
	if !ok {
		return out, nil
	}
	normalized := make(map[string]any, len(reveal))
	for key, value := range reveal {
		normalized[key] = value
	}
	if url, ok := normalized["profile_url"]; !ok || url == nil {
		if linkedIn, ok := reveal["linkedin_profile_url"]; ok && linkedIn != nil {
			normalized["profile_url"] = linkedIn
		}
	}
	delete(normalized, "linkedin_profile_url")
	if len(normalized) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "individual_reveal must not be empty.")
	}
	out["individual_reveal"] = normalized
	return out, nil
}
