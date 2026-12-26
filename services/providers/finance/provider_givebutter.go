package finance

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"net/http"
	"strings"
)

const givebutterAPIBaseURL = "https://api.givebutter.com"

type givebutterExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGivebutterExecutor() *givebutterExecutor {
	return &givebutterExecutor{client: http.DefaultClient, baseURL: givebutterAPIBaseURL}
}

var givebutterActionSpecs = map[string]providers.ActionSpec{
	"givebutter.get_campaign":         {Method: http.MethodGet, Path: "/v1/campaigns/{campaignId}"},
	"givebutter.get_chapter":          {Method: http.MethodGet, Path: "/v1/chapters/{chapterId}"},
	"givebutter.get_contact":          {Method: http.MethodGet, Path: "/v1/contacts/{contactId}"},
	"givebutter.get_fund":             {Method: http.MethodGet, Path: "/v1/funds/{fundId}"},
	"givebutter.get_recurring_plan":   {Method: http.MethodGet, Path: "/v1/plans/{recurringPlanId}"},
	"givebutter.get_transaction":      {Method: http.MethodGet, Path: "/v1/transactions/{transactionId}"},
	"givebutter.list_campaigns":       {Method: http.MethodGet, Path: "/v1/campaigns", Query: []providers.ActionField{{Name: "page", Input: "page", Kind: providers.ActionInt}, {Name: "per_page", Input: "perPage", Kind: providers.ActionInt}}},
	"givebutter.list_chapters":        {Method: http.MethodGet, Path: "/v1/chapters", Query: []providers.ActionField{{Name: "page", Input: "page", Kind: providers.ActionInt}, {Name: "per_page", Input: "perPage", Kind: providers.ActionInt}}},
	"givebutter.list_contacts":        {Method: http.MethodGet, Path: "/v1/contacts", Query: []providers.ActionField{{Name: "page", Input: "page", Kind: providers.ActionInt}, {Name: "per_page", Input: "perPage", Kind: providers.ActionInt}}},
	"givebutter.list_funds":           {Method: http.MethodGet, Path: "/v1/funds", Query: []providers.ActionField{{Name: "page", Input: "page", Kind: providers.ActionInt}, {Name: "per_page", Input: "perPage", Kind: providers.ActionInt}}},
	"givebutter.list_recurring_plans": {Method: http.MethodGet, Path: "/v1/plans/{recurringPlanId}"},
	"givebutter.list_transactions":    {Method: http.MethodGet, Path: "/v1/transactions", Query: []providers.ActionField{{Name: "page", Input: "page", Kind: providers.ActionInt}, {Name: "per_page", Input: "perPage", Kind: providers.ActionInt}}},
}

func (e *givebutterExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := givebutterActionSpecs[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Givebutter", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	out, _, err := providers.ExecuteActionSpecDetailed(ctx, e.client, e.baseURL, spec, req.Input,
		map[string]string{auth.HeaderName: auth.HeaderValue}, secret)
	if err != nil {
		return nil, err
	}
	record, ok := out.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Givebutter returned a non-object response.")
	}
	return givebutterResponse(req.ActionID, record), nil

}

var givebutterOutputKeys = map[string]string{
	"givebutter.list_campaigns": "campaigns", "givebutter.get_campaign": "campaign",
	"givebutter.list_contacts": "contacts", "givebutter.get_contact": "contact",
	"givebutter.list_transactions": "transactions", "givebutter.get_transaction": "transaction",
	"givebutter.list_funds": "funds", "givebutter.get_fund": "fund",
	"givebutter.list_recurring_plans": "recurringPlans", "givebutter.get_recurring_plan": "recurringPlan",
	"givebutter.list_chapters": "chapters", "givebutter.get_chapter": "chapter",
}

func givebutterResponse(actionID string, record map[string]any) map[string]any {
	key := givebutterOutputKeys[actionID]
	data := record["data"]
	if strings.HasPrefix(actionID, "givebutter.list_") {
		items, _ := data.([]any)
		if items == nil {
			items = []any{}
		}
		links, _ := record["links"].(map[string]any)
		if links == nil {
			links = map[string]any{}
		}
		meta, _ := record["meta"].(map[string]any)
		if meta == nil {
			meta = map[string]any{}
		}
		return map[string]any{key: items, "links": links, "meta": meta, "raw": record}
	}
	value, ok := data.(map[string]any)
	if !ok {
		value = record
	}
	return map[string]any{key: value, "raw": record}
}
