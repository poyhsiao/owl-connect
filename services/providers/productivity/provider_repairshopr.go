package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const repairshoprDefaultBaseURL = "https://repairshopr.com/api/v1"

type repairshoprExecutor struct {
	client     *http.Client
	baseURL    string
	hostSuffix string
}

func NewRepairshoprExecutor() *repairshoprExecutor {
	return &repairshoprExecutor{client: http.DefaultClient, baseURL: repairshoprDefaultBaseURL, hostSuffix: ".repairshopr.com"}
}

var repairshoprCustomerQuery = []string{"sort", "query", "firstname", "lastname", "business_name", "email", "page"}
var repairshoprTicketQuery = []string{
	"customer_id", "contact_id", "number", "resolved_after", "created_after", "since_updated_at",
	"status", "query", "user_id", "mine", "ticket_search_id", "asset_name", "asset_serial",
	"page", "comment_format", "all_comments",
}

func (e *repairshoprExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "RepairShopr",
		BaseURL: e.baseURL,
		Headers: map[string]string{"accept": "application/json"},
		Message: func(payload any, _ int) string { return providers.ProviderRESTPayloadMessage(payload) },
		Resolver: func(credentials string) (string, providers.APIKeyAuth, string, error) {
			var credential struct {
				APIKey    string `json:"apiKey"`
				Subdomain string `json:"subdomain"`
			}
			if err := json.Unmarshal([]byte(credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
				return "", providers.APIKeyAuth{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The RepairShopr Connection credential must be JSON with an apiKey and subdomain.")
			}
			if !repairshoprValidSubdomain(credential.Subdomain) {
				return "", providers.APIKeyAuth{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The RepairShopr Connection credential needs a valid subdomain.")
			}
			baseURL := e.baseURL
			if e.hostSuffix != "" && strings.Contains(baseURL, "repairshopr.com") {
				baseURL = "https://" + credential.Subdomain + e.hostSuffix + "/api/v1"
			}
			return baseURL, providers.APIKeyAuth{HeaderName: "Authorization", HeaderValue: credential.APIKey}, credential.APIKey, nil
		},
		Validate: func(action string, input map[string]any) error {
			if action == "repairshopr.get_customer" || action == "repairshopr.get_ticket" {
				if _, err := providers.ProviderRequiredInt(input, "id"); err != nil {
					return err
				}
			}

			return nil
		},
		Routes: map[string]providers.RESTRoute{
			"repairshopr.get_current_user": {Path: "/me"},
			"repairshopr.list_customers":   {Path: "/customers", Query: repairshoprCustomerQuery},
			"repairshopr.get_customer":     {Path: "/customers/{id}", PathParams: map[string]string{"id": "id"}},
			"repairshopr.list_tickets":     {Path: "/tickets", Query: repairshoprTicketQuery},
			"repairshopr.get_ticket":       {Path: "/tickets/{id}", PathParams: map[string]string{"id": "id"}},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func repairshoprValidSubdomain(value string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" || strings.HasPrefix(value, "-") || strings.HasSuffix(value, "-") {
		return false
	}
	for _, r := range value {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' {
			continue
		}
		return false
	}

	return true
}
