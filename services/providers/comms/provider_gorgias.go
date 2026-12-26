package comms

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
)

type gorgiasExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGorgiasExecutor() *gorgiasExecutor {
	return &gorgiasExecutor{client: http.DefaultClient}
}

var gorgiasActionSpecs = map[string]providers.ActionSpec{
	"gorgias.get_account":    {Method: http.MethodGet, Path: "/api/account"},
	"gorgias.get_ticket":     {Method: http.MethodGet, Path: "/api/tickets/{ticketId:int}", Query: []providers.ActionField{{Name: "relationships", Input: "relationships", Kind: providers.ActionCSV}}, NotFoundAsInvalidInput: true},
	"gorgias.list_customers": {Method: http.MethodGet, Path: "/api/customers", Query: []providers.ActionField{{Name: "cursor", Input: "cursor"}, {Name: "email", Input: "email"}, {Name: "external_id", Input: "externalId"}, {Name: "limit", Input: "limit", Kind: providers.ActionInt}}},
	"gorgias.list_tags":      {Method: http.MethodGet, Path: "/api/tags", Query: []providers.ActionField{{Name: "cursor", Input: "cursor"}, {Name: "search", Input: "search"}, {Name: "limit", Input: "limit", Kind: providers.ActionInt}, {Name: "order_by", Input: "orderBy", Enum: []string{"created_datetime", "name", "usage", "created_datetime:asc", "created_datetime:desc", "name:asc", "name:desc", "usage:asc,name:asc", "usage:desc,name:desc"}}}},
	"gorgias.list_tickets":   {Method: http.MethodGet, Path: "/api/tickets", Query: []providers.ActionField{{Name: "cursor", Input: "cursor"}, {Name: "customer_id", Input: "customerId", Kind: providers.ActionInt}, {Name: "trashed", Input: "trashed", Kind: providers.ActionBool}, {Name: "external_id", Input: "externalId"}, {Name: "limit", Input: "limit", Kind: providers.ActionInt}, {Name: "view_id", Input: "viewId", Kind: providers.ActionInt}, {Name: "rule_id", Input: "ruleId", Kind: providers.ActionInt}, {Name: "ticket_ids", Input: "ticketIds", Kind: providers.ActionCSV}, {Name: "order_by", Input: "orderBy", Enum: []string{"created_datetime:asc", "created_datetime:desc", "updated_datetime:asc", "updated_datetime:desc"}}}},
	"gorgias.list_users":     {Method: http.MethodGet, Path: "/api/users", Query: []providers.ActionField{{Name: "cursor", Input: "cursor"}, {Name: "external_id", Input: "externalId"}, {Name: "email", Input: "email"}, {Name: "limit", Input: "limit", Kind: providers.ActionInt}, {Name: "order_by", Input: "orderBy", Enum: []string{"created_datetime:asc", "created_datetime:desc", "name:asc", "name:desc", "email:asc", "email:desc", "role.name:asc", "role.name:desc"}}, {Name: "roles", Input: "roles", Kind: providers.ActionCSV}, {Name: "search", Input: "search"}, {Name: "available_first", Input: "availableFirst", Kind: providers.ActionBool}}},
}

func (e *gorgiasExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := gorgiasActionSpecs[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential struct {
		providers.APIKeyCredential
		Email  string `json:"email"`
		Domain string `json:"domain"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Gorgias Connection credential must be JSON with an apiKey.")
	}
	email := strings.TrimSpace(credential.Email)
	if email == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Gorgias Connection credential needs an email.")
	}
	rawSecret, err := providers.ParseAPIKeyCredential(req.Credentials, "Gorgias")
	if err != nil {
		return nil, err
	}
	baseURL := e.baseURL
	if baseURL == "" {
		domain := strings.TrimSpace(credential.Domain)
		if domain == "" {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Gorgias Connection credential needs a domain or baseUrl.")
		}
		domain = strings.TrimPrefix(strings.TrimPrefix(domain, "https://"), "http://")
		domain = strings.SplitN(domain, ".gorgias.com", 2)[0]
		domain = strings.SplitN(domain, "/", 2)[0]
		if domain == "" {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Gorgias Connection credential needs a valid domain.")
		}
		baseURL = "https://" + domain + ".gorgias.com"
	}
	basic := base64.StdEncoding.EncodeToString([]byte(email + ":" + rawSecret))
	return providers.ExecuteActionSpec(ctx, e.client, baseURL, spec, req.Input,
		map[string]string{"Authorization": "Basic " + basic}, rawSecret)

}
