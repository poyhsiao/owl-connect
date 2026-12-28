package comms

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const textmagicBaseURL = "https://rest.textmagic.com/api/v2"

type textmagicExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTextmagicExecutor() *textmagicExecutor {
	return &textmagicExecutor{client: http.DefaultClient, baseURL: textmagicBaseURL}
}

func (e *textmagicExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Textmagic",
		BaseURL: e.baseURL,
		Headers: map[string]string{"accept": "application/json", "content-type": "application/json"},
		Message: func(payload any, _ int) string { return providers.ProviderRESTPayloadMessage(payload) },
		Resolver: func(credentials string) (string, providers.APIKeyAuth, string, error) {
			var credential struct {
				APIKey   string `json:"apiKey"`
				Username string `json:"username"`
			}
			if err := json.Unmarshal([]byte(credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" || strings.TrimSpace(credential.Username) == "" {
				return "", providers.APIKeyAuth{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The Textmagic Connection credential must be JSON with an apiKey and username.")
			}
			secret := strings.TrimSpace(credential.APIKey)
			username := strings.TrimSpace(credential.Username)
			auth := providers.APIKeyAuth{
				HeaderName:  "Authorization",
				HeaderValue: "Basic " + base64.StdEncoding.EncodeToString([]byte(username+":"+secret)),
			}
			return e.baseURL, auth, secret, nil
		},
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "textmagic.send_message":
				phones, _, err := providers.ProviderOptionalStrings(input, "phones")
				if err != nil || len(phones) == 0 {
					return contract.Errorf(contract.ErrInvalidInput, "phones must be a non-empty array of strings.")
				}
			case "textmagic.get_contact":
				id, ok, err := providers.ProviderOptionalInt(input, "id")
				if err != nil || !ok || id <= 0 {
					return contract.Errorf(contract.ErrInvalidInput, "id must be a positive integer.")
				}
			case "textmagic.create_list":
				_, err := providers.ProviderInputString(input, "name")
				return err
			}
			return nil
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			merged := make(map[string]any, len(input)+8)
			for key, value := range input {
				merged[key] = value
			}
			if action == "textmagic.send_message" {
				phones, _, _ := providers.ProviderOptionalStrings(input, "phones")
				for key, value := range providers.ProviderPickMap(input, "text", "from", "referenceId", "cutExtra", "partsCount", "local", "localCountry") {
					merged[key] = value
				}
				merged["phones"] = strings.Join(phones, ",")
			}
			if action == "textmagic.create_list" {
				merged = providers.ProviderPickMap(merged, "name", "shared", "favorited", "isDefault")
			}
			return merged, nil
		},
		ResolvePath: func(_, path string, input map[string]any) (string, error) {
			if !strings.Contains(path, "__ID__") {
				return path, nil
			}
			id, ok, err := providers.ProviderOptionalInt(input, "id")
			if err != nil || !ok || id <= 0 {
				return "", contract.Errorf(contract.ErrInvalidInput, "id must be a positive integer.")
			}
			return strings.ReplaceAll(path, "__ID__", strconv.Itoa(id)), nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			query := map[string]string{}
			keySets := map[string][]string{
				"textmagic.list_contacts":  {"page", "limit", "shared", "orderBy", "direction"},
				"textmagic.list_lists":     {"page", "limit", "orderBy", "direction", "favoriteOnly", "onlyMine"},
				"textmagic.list_templates": {"page", "limit"},
			}
			for _, key := range keySets[action] {
				if value, ok := input[key]; ok && value != nil {
					switch value.(type) {
					case string, bool, float64, int:
						query[key] = providers.ProviderQueryString(value)
					}
				}
			}
			return query
		},
		Routes: map[string]providers.RESTRoute{
			"textmagic.get_current_user": {Path: "/user"},
			"textmagic.send_message":     {Method: http.MethodPost, Path: "/messages", ForwardInput: true},
			"textmagic.list_contacts":    {Path: "/contacts"},
			"textmagic.get_contact":      {Path: "/contacts/__ID__"},
			"textmagic.list_lists":       {Path: "/lists"},
			"textmagic.create_list":      {Method: http.MethodPost, Path: "/lists", ForwardInput: true},
			"textmagic.list_templates":   {Path: "/templates"},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}
