package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const vitallyEUBaseURL = "https://rest.vitally-eu.io"

type vitallyExecutor struct {
	client          *http.Client
	baseURL         string
	overrideBaseURL bool
}

func NewVitallyExecutor() *vitallyExecutor {
	return &vitallyExecutor{client: http.DefaultClient, baseURL: vitallyEUBaseURL}
}

var vitallyRoutes = map[string]providers.RESTRoute{
	"vitally.list_accounts": {
		Path:  "/resources/accounts",
		Query: []string{"limit", "from", "status"},
	},
	"vitally.get_account": {
		Path:       "/resources/accounts/{id}",
		PathParams: map[string]string{"id": "id"},
	},
	"vitally.create_account": {
		Method:   http.MethodPost,
		Path:     "/resources/accounts",
		Required: []string{"externalId", "name"},
		Body:     []string{"externalId", "name", "organizationId", "traits"},
	},
	"vitally.update_account": {
		Method:     http.MethodPut,
		Path:       "/resources/accounts/{id}",
		PathParams: map[string]string{"id": "id"},
		Body:       []string{"name", "organizationId", "traits"},
	},
	"vitally.delete_account": {
		Method:     http.MethodDelete,
		Path:       "/resources/accounts/{id}",
		PathParams: map[string]string{"id": "id"},
	},
}

func (e *vitallyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Vitally",
		Auth:    providers.APIKeyBasic(":"),
		Routes:  vitallyRoutes,
		Message: func(payload any, _ int) string { return providers.ProviderRESTPayloadMessage(payload) },
		Resolver: func(credentials string) (string, providers.APIKeyAuth, string, error) {
			auth, secret, err := providers.ResolveAPIKeySecret(credentials, "Vitally", providers.APIKeyBasic(":"))
			if err != nil {
				return "", providers.APIKeyAuth{}, "", err
			}
			var credential struct {
				Region    string `json:"region"`
				Subdomain string `json:"subdomain"`
			}
			if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
				return "", providers.APIKeyAuth{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The Vitally Connection credential must be JSON with an apiKey.")
			}
			region := strings.ToLower(strings.TrimSpace(credential.Region))
			if region == "" {
				region = "us"
			}
			if region != "us" && region != "eu" {
				return "", providers.APIKeyAuth{}, "", contract.Errorf(contract.ErrCredentialInvalid, "region must be either us or eu.")
			}
			var baseURL string
			if region == "eu" {
				baseURL = vitallyEUBaseURL
			} else {
				subdomain := strings.ToLower(strings.TrimSpace(credential.Subdomain))
				if err := vitallyValidateSubdomain(subdomain); err != nil {
					return "", providers.APIKeyAuth{}, "", err
				}
				baseURL = "https://" + subdomain + ".rest.vitally.io"
			}
			if e.overrideBaseURL {
				baseURL = e.baseURL
			}
			return baseURL, auth, secret, nil
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			switch action {
			case "vitally.get_account", "vitally.create_account", "vitally.update_account":
				return map[string]any{"account": payload}, nil
			case "vitally.list_accounts":
				object, ok := payload.(map[string]any)
				if !ok {
					return map[string]any{"accounts": []any{}, "next": nil}, nil
				}
				results, ok := object["results"].([]any)
				if !ok {
					results = []any{}
				}
				return map[string]any{"accounts": results, "next": providers.ProviderNullableString(object["next"])}, nil
			case "vitally.delete_account":
				return map[string]any{"deleted": true, "raw": payload}, nil
			}
			return payload, nil
		},
	}
	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func vitallyValidateSubdomain(value string) error {
	if value == "" || len(value) > 63 || strings.HasPrefix(value, "-") || strings.HasSuffix(value, "-") {
		return contract.Errorf(contract.ErrCredentialInvalid, "subdomain is required when region is us and must be a single DNS label.")
	}
	for _, char := range value {
		if !((char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') || char == '-') {
			return contract.Errorf(contract.ErrCredentialInvalid, "subdomain must be a single DNS label containing only letters, numbers, or hyphens.")
		}
	}
	return nil
}
