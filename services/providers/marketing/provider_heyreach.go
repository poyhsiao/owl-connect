package marketing

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const heyreachDefaultBaseURL = "https://api.heyreach.io/api/public"

type heyreachExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHeyreachExecutor() *heyreachExecutor {
	return &heyreachExecutor{client: http.DefaultClient, baseURL: heyreachDefaultBaseURL}
}

func (e *heyreachExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action := strings.TrimPrefix(req.ActionID, "heyreach.")
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "HeyReach", providers.APIKeyHeader("X-API-KEY", ""))
	if err != nil {
		return nil, err
	}

	method := http.MethodPost
	var path string
	var body map[string]any
	var query string
	switch action {
	case "list_campaigns":
		path = "/campaign/GetAll"
		body = heyreachCompact(req.Input, "offset", "limit", "keyword", "statuses", "accountIds")
	case "get_campaign":
		method, path = http.MethodGet, "/campaign/GetById"
		id, err := providers.RequiredInt(req.Input, "campaignId")
		if err != nil {
			return nil, err
		}
		query = "?campaignId=" + providers.ProviderStringValue(float64(id))
	case "list_lists":
		path = "/list/GetAll"
		body = heyreachCompact(req.Input, "offset", "limit")
	case "create_empty_list":
		path = "/list/CreateEmptyList"
		body = heyreachCompact(req.Input, "name", "type")
	case "list_leads":
		path = "/list/GetLeadsFromList"
		listID, err := providers.RequiredInt(req.Input, "listId")
		if err != nil {
			return nil, err
		}
		body = heyreachCompact(req.Input, "offset", "limit", "keyword", "createdFrom", "createdTo", "leadLinkedInId", "leadProfileUrl")
		body["listId"] = listID
	case "get_lead":
		path = "/lead/GetLead"
		url, err := providers.ProviderInputString(req.Input, "profileUrl")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"profileUrl": url}
	case "get_lead_tags":
		path = "/lead/GetTags"
		url, err := providers.ProviderInputString(req.Input, "profileUrl")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"profileUrl": url}
	case "list_linkedin_accounts":
		path = "/li_account/GetAll"
		body = heyreachCompact(req.Input, "offset", "limit")
	case "get_overall_stats":
		path = "/stats/GetOverallStats"
		body = heyreachStatsBody(req.Input)
	case "get_overall_stats_by_campaign":
		path = "/stats/GetOverallStatsByCampaign"
		body = heyreachStatsBody(req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	if len(body) == 0 {
		body = nil
	}
	target := strings.TrimRight(e.baseURL, "/") + path + query
	payload, err := providers.APIKeyCall(ctx, e.client, "HeyReach", auth, secret, providers.ProviderCall{
		Method: method,
		URL:    target,
		Body:   body,
	})
	if err != nil {
		return nil, err
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "HeyReach response must be an object.")
	}

	switch action {
	case "list_campaigns", "list_lists", "list_leads", "list_linkedin_accounts":
		key := map[string]string{
			"list_campaigns":         "campaigns",
			"list_lists":             "lists",
			"list_leads":             "leads",
			"list_linkedin_accounts": "accounts",
		}[action]
		source := object
		if data, ok := object["data"].(map[string]any); ok {
			source = data
		}
		items := []any{}
		if rawItems, ok := source["items"].([]any); ok {
			for _, item := range rawItems {
				if record, ok := item.(map[string]any); ok {
					items = append(items, record)
				}
			}
		}
		return map[string]any{"totalCount": source["totalCount"], key: items, "raw": object}, nil
	case "get_lead":
		var value any = object
		if data, exists := object["data"]; exists {
			value = data
		}
		lead, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "HeyReach returned an invalid lead response.")
		}
		return map[string]any{"lead": lead}, nil
	case "get_lead_tags":
		var tags []string
		if records, ok := object["data"].([]any); ok {
			tags = heyreachStringList(records)
		} else if records, ok := object["tags"].([]any); ok {
			tags = heyreachStringList(records)
		} else {
			tags = []string{}
		}
		return map[string]any{"tags": tags, "raw": object}, nil
	default:
		key := map[string]string{
			"get_campaign":                  "campaign",
			"create_empty_list":             "list",
			"get_overall_stats":             "stats",
			"get_overall_stats_by_campaign": "stats",
		}[action]
		return map[string]any{key: object}, nil
	}
}

func heyreachCompact(input map[string]any, keys ...string) map[string]any {
	body := map[string]any{}
	for _, key := range keys {
		if value, exists := input[key]; exists && value != nil {
			body[key] = value
		}
	}

	return body
}

func heyreachStatsBody(input map[string]any) map[string]any {
	body := map[string]any{"accountIds": []any{}, "campaignIds": []any{}}
	if items, ok := input["accountIds"].([]any); ok {
		body["accountIds"] = items
	}
	if items, ok := input["campaignIds"].([]any); ok {
		body["campaignIds"] = items
	}
	for _, key := range []string{"startDate", "endDate"} {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			body[key] = value
		}
	}

	return body
}

func heyreachStringList(items []any) []string {
	result := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			result = append(result, text)
		}
	}

	return result
}
