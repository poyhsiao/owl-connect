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

const instantlyAIDefaultBaseURL = "https://api.instantly.ai"

var instantlyAIListLeadsFields = []string{
	"search", "filter", "campaign", "list_id", "in_campaign", "in_list", "ids", "excluded_ids",
	"contacts", "limit", "starting_after", "organization_user_ids", "smart_view_id",
	"is_website_visitor", "distinct_contacts", "enrichment_status", "esg_code",
}

var instantlyAICreateLeadFields = []string{
	"campaign", "list_id", "email", "personalization", "website", "last_name", "first_name",
	"company_name", "job_title", "phone", "lt_interest_status", "pl_value_lead", "assigned_to",
	"skip_if_in_workspace", "skip_if_in_campaign", "skip_if_in_list", "blocklist_id",
	"verify_leads_for_lead_finder", "verify_leads_on_import", "custom_variables",
}

type instantlyAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewInstantlyAIExecutor() *instantlyAIExecutor {
	return &instantlyAIExecutor{client: http.DefaultClient, baseURL: instantlyAIDefaultBaseURL}
}

func (e *instantlyAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Instantly.ai", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	var body any
	query := url.Values{}
	switch action := strings.TrimPrefix(req.ActionID, "instantly_ai."); action {
	case "list_campaigns":
		path = "/api/v2/campaigns"
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(limit))
		}
		for _, field := range []string{"starting_after", "search", "ai_sales_agent_id"} {
			if value := providers.ProviderOptionalString(req.Input, field); value != "" {
				query.Set(field, value)
			}
		}
		if status, ok, err := providers.ProviderOptionalNumber(req.Input, "status"); err != nil {
			return nil, err
		} else if ok {
			query.Set("status", strconv.FormatFloat(status, 'f', -1, 64))
		}
		if tags, ok := req.Input["tag_ids"].([]any); ok {
			query.Set("tag_ids", instantlyAIStringList(tags))
		}
	case "get_campaign":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path = "/api/v2/campaigns/" + providers.JSEncode(id)
	case "list_leads":
		method, path = http.MethodPost, "/api/v2/leads/list"
		body = instantlyAICompactFields(req.Input, instantlyAIListLeadsFields)
	case "create_lead":
		if err := instantlyAIValidateCreateLead(req.Input); err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/api/v2/leads"
		body = instantlyAICompactFields(req.Input, instantlyAICreateLeadFields)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	requestURL := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: requestURL, Headers: map[string]string{"authorization": auth.HeaderValue}, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := ""
		if object, ok := payload.(map[string]any); ok {
			message = providers.ProviderStringOrEmpty(object["message"])
			if message == "" {
				message = providers.ProviderStringOrEmpty(object["error"])
			}
		}
		if message == "" {
			if text, ok := payload.(string); ok {
				message = text
			}
		}
		if message == "" {
			message = http.StatusText(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}

	return payload, nil
}

func instantlyAICompactFields(input map[string]any, fields []string) map[string]any {
	out := make(map[string]any)
	for _, field := range fields {
		value, ok := input[field]
		if !ok || value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			if typed == "" {
				continue
			}
		case []any:
			out[field] = instantlyAIStringList(typed)
			continue
		}
		out[field] = value
	}
	return out
}

func instantlyAIStringList(items []any) string {
	values := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && text != "" {
			values = append(values, text)
		}
	}
	return strings.Join(values, ",")
}

func instantlyAIValidateCreateLead(input map[string]any) error {
	has := func(key string) bool {
		value, _ := input[key].(string)
		return strings.TrimSpace(value) != ""
	}
	hasCampaign, hasListID := has("campaign"), has("list_id")
	if !hasCampaign && !hasListID {
		return contract.Errorf(contract.ErrInvalidInput, "campaign or list_id is required.")
	}
	if hasCampaign && !has("email") {
		return contract.Errorf(contract.ErrInvalidInput, "email is required when campaign is provided.")
	}
	if hasListID && !has("email") && !has("first_name") && !has("last_name") {
		return contract.Errorf(contract.ErrInvalidInput, "email, first_name, or last_name is required when list_id is provided.")
	}
	return nil
}
