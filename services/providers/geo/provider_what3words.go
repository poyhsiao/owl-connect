package geo

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const what3wordsDefaultBaseURL = "https://api.what3words.com/v3"

type what3wordsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWhat3wordsExecutor() *what3wordsExecutor {
	return &what3wordsExecutor{client: http.DefaultClient, baseURL: what3wordsDefaultBaseURL}
}

func (e *what3wordsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	return providers.ExecuteREST(ctx, e.client, providers.RESTSpec{
		Label:   "what3words",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyQuery("key"),
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			prepared := make(map[string]any, len(input)+2)
			for key, value := range input {
				prepared[key] = value
			}
			switch action {
			case "what3words.convert_to_3wa":
				prepared["coordinates"] = providers.ProviderStringValue(input["lat"]) + "," + providers.ProviderStringValue(input["lng"])
			case "what3words.autosuggest":
				_, hasLat := input["focusLat"]
				_, hasLng := input["focusLng"]
				if hasLat != hasLng {
					return nil, contract.Errorf(contract.ErrInvalidInput, "focusLat and focusLng must be provided together.")
				}
				if hasLat && hasLng {
					prepared["focus"] = providers.ProviderStringValue(input["focusLat"]) + "," + providers.ProviderStringValue(input["focusLng"])
				}
			case "what3words.grid_section":
				prepared["bounding-box"] = providers.ProviderStringValue(input["southwestLat"]) + "," +
					providers.ProviderStringValue(input["southwestLng"]) + "," +
					providers.ProviderStringValue(input["northeastLat"]) + "," +
					providers.ProviderStringValue(input["northeastLng"])
			}
			return prepared, nil
		},
		Routes: map[string]providers.RESTRoute{
			"what3words.convert_to_coordinates": {
				Method:   http.MethodGet,
				Path:     "/convert-to-coordinates",
				Required: []string{"words"},
				Query:    []string{"words", "format", "locale"},
			},
			"what3words.convert_to_3wa": {
				Method:   http.MethodGet,
				Path:     "/convert-to-3wa",
				Required: []string{"coordinates"},
				Query:    []string{"coordinates", "language", "format"},
			},
			"what3words.autosuggest": {
				Method:   http.MethodGet,
				Path:     "/autosuggest",
				Required: []string{"input"},
				Query: []string{
					"input", "language", "locale", "nResults", "nFocusResults", "clipToCountry",
					"clipToCircle", "clipToBoundingBox", "clipToPolygon", "inputType", "preferLand", "focus",
				},
			},
			"what3words.grid_section": {
				Method:   http.MethodGet,
				Path:     "/grid-section",
				Required: []string{"bounding-box"},
				Query:    []string{"bounding-box", "format"},
			},
			"what3words.available_languages": {
				Method: http.MethodGet,
				Path:   "/available-languages",
			},
		},
		Message: func(payload any, _ int) string {
			record, _ := payload.(map[string]any)
			if errorRecord, ok := record["error"].(map[string]any); ok {
				for _, key := range []string{"message", "code"} {
					if text, ok := errorRecord[key].(string); ok && text != "" {
						return text
					}
				}
			}
			return providers.ProviderRESTPayloadMessage(payload)
		},
	}, req)
}
