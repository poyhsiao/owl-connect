package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const aimfoxBaseURL = "https://api.aimfox.com/api/v2"

var aimfoxLeadSearchBodyKeys = []string{
	"keywords", "current_companies", "past_companies", "education", "interests", "labels",
	"languages", "locations", "origins", "skills", "lead_of", "optimize",
}

// AimfoxExecutor implements the Aimfox campaign, lead and analytics actions.
type AimfoxExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewAimfoxExecutor() *AimfoxExecutor {
	return &AimfoxExecutor{}
}

func (e *AimfoxExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return aimfoxBaseURL
}

func (e *AimfoxExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *AimfoxExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Aimfox", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body map[string]any
	switch req.ActionID {
	case "aimfox.list_campaigns":
		path = "/campaigns"
		if value := providers.ProviderOptionalString(req.Input, "outreach_type"); value != "" {
			query.Set("outreach_type", value)
		}
		if value, ok := req.Input["accepts_profiles"].(bool); ok {
			query.Set("accepts_profiles", strconv.FormatBool(value))
		}
	case "aimfox.get_campaign", "aimfox.get_campaign_metrics":
		id, err := providers.ProviderInputString(req.Input, "campaign_id")
		if err != nil {
			return nil, err
		}
		path = "/campaigns/" + providers.JSEncode(id)
		if req.ActionID == "aimfox.get_campaign_metrics" {
			path += "/metrics"
		}
	case "aimfox.add_profile_to_campaign":
		id, err := providers.ProviderInputString(req.Input, "campaign_id")
		if err != nil {
			return nil, err
		}
		profile, err := providers.ProviderInputString(req.Input, "profile_url")
		if err != nil {
			return nil, err
		}
		method = http.MethodPost
		path = "/campaigns/" + providers.JSEncode(id) + "/audience"
		body = map[string]any{"profile_url": profile}
	case "aimfox.remove_profile_from_campaign":
		id, err := providers.ProviderInputString(req.Input, "campaign_id")
		if err != nil {
			return nil, err
		}
		urn, err := providers.ProviderInputString(req.Input, "urn")
		if err != nil {
			return nil, err
		}
		method = http.MethodDelete
		path = "/campaigns/" + providers.JSEncode(id) + "/audience/" + providers.JSEncode(urn)
	case "aimfox.get_lead":
		id, err := providers.ProviderInputString(req.Input, "lead_id")
		if err != nil {
			return nil, err
		}
		path = "/leads/" + providers.JSEncode(id)
	case "aimfox.search_leads", "aimfox.get_total_leads_count":
		method = http.MethodPost
		path = "/leads:search"
		body = aimfoxLeadSearchBody(req.Input)
		if req.ActionID == "aimfox.get_total_leads_count" {
			path += "/total"
		} else {
			for _, field := range []string{"start", "count"} {
				value, ok, err := providers.ProviderOptionalNumber(req.Input, field)
				if err != nil {
					return nil, err
				}
				if ok {
					query.Set(field, providers.ProviderStringValue(value))
				}
			}
		}
	case "aimfox.list_recent_leads":
		path = "/analytics/recent-leads"
	case "aimfox.list_interactions":
		bucket, err := providers.ProviderInputString(req.Input, "bucket")
		if err != nil {
			return nil, err
		}
		from, ok, err := providers.ProviderOptionalNumber(req.Input, "from")
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "from must be a number.")
		}
		to, ok, err := providers.ProviderOptionalNumber(req.Input, "to")
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "to must be a number.")
		}
		if from > to {
			return nil, contract.Errorf(contract.ErrInvalidInput, "from must be earlier than or equal to to.")
		}
		path = "/analytics/interactions"
		query.Set("bucket", bucket)
		query.Set("from", providers.ProviderStringValue(from))
		query.Set("to", providers.ProviderStringValue(to))
		if ids, ok := req.Input["account_ids"].([]any); ok {
			encoded, _ := json.Marshal(ids)
			query.Set("account_ids", string(encoded))
		}
		if value := providers.ProviderOptionalString(req.Input, "campaign_id"); value != "" {
			query.Set("campaign_id", value)
		}
	case "aimfox.list_workspace_labels":
		path = "/labels"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	payload, err := e.request(ctx, method, path, query, body, auth.HeaderValue)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	return aimfoxNormalize(req.ActionID, payload)
}

func (e *AimfoxExecutor) request(ctx context.Context, method, path string, query url.Values, body map[string]any, authorization string) (map[string]any, error) {
	target := e.baseURL() + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"authorization": authorization},
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client(), call)
	if err != nil {
		return nil, err
	}

	payload, err := aimfoxPayload(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, aimfoxErrorMessage(payload, status))
	}

	return payload, nil
}

func aimfoxPayload(raw []byte) (map[string]any, error) {
	if strings.TrimSpace(string(raw)) == "" {
		return map[string]any{}, nil
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Aimfox API returned a non-JSON response.")
	}
	payload, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Aimfox response must be an object.")
	}

	return payload, nil
}

func aimfoxErrorMessage(payload map[string]any, status int) string {
	if nested, ok := payload["error"].(map[string]any); ok {
		if text, ok := nested["message"].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	if text, ok := payload["message"].(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}

	return "Aimfox API request failed with status " + strconv.Itoa(status)
}

func aimfoxLeadSearchBody(input map[string]any) map[string]any {
	body := map[string]any{}
	for _, key := range aimfoxLeadSearchBodyKeys {
		if value, ok := input[key]; ok {
			body[key] = value
		}
	}

	return body
}

func aimfoxNormalize(actionID string, payload map[string]any) (map[string]any, error) {
	out := map[string]any{"status": aimfoxStatus(payload)}
	switch actionID {
	case "aimfox.list_campaigns", "aimfox.search_leads", "aimfox.list_recent_leads":
		key := map[string]string{
			"aimfox.list_campaigns":    "campaigns",
			"aimfox.search_leads":      "leads",
			"aimfox.list_recent_leads": "leads",
		}[actionID]
		items, err := aimfoxObjectArray(payload[key], key)
		if err != nil {
			return nil, err
		}
		out[key] = items
	case "aimfox.get_campaign":
		item, err := aimfoxRequiredObject(payload["campaign"], "campaign")
		if err != nil {
			return nil, err
		}
		out["campaign"] = item
	case "aimfox.get_campaign_metrics":
		item, err := aimfoxRequiredObject(payload["metrics"], "metrics")
		if err != nil {
			return nil, err
		}
		out["metrics"] = item
	case "aimfox.get_lead":
		item, err := aimfoxRequiredObject(payload["lead"], "lead")
		if err != nil {
			return nil, err
		}
		out["lead"] = item
	case "aimfox.get_total_leads_count":
		total, ok := payload["total_leads"].(float64)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Aimfox response missing total_leads.")
		}
		sync, ok := payload["sync"].(bool)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Aimfox response missing sync.")
		}
		accounts, _ := payload["accounts_sync"].(map[string]any)
		if accounts == nil {
			accounts = map[string]any{}
		}
		out["total_leads"] = total
		out["sync"] = sync
		out["accounts_sync"] = accounts
	case "aimfox.list_interactions":
		count, ok := payload["count"].(float64)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Aimfox response missing count.")
		}
		buckets, err := aimfoxObjectArray(payload["buckets"], "buckets")
		if err != nil {
			return nil, err
		}
		out["count"] = count
		out["buckets"] = buckets
	case "aimfox.list_workspace_labels":
		labels, err := aimfoxObjectArray(payload["labels"], "labels")
		if err != nil {
			return nil, err
		}
		out["labels"] = labels
	}

	return out, nil
}

func aimfoxStatus(payload map[string]any) any {
	if text, ok := payload["status"].(string); ok {
		return text
	}

	return nil
}

func aimfoxRequiredObject(value any, name string) (map[string]any, error) {
	object, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Aimfox response missing %s.", name)
	}

	return object, nil
}

func aimfoxObjectArray(value any, name string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Aimfox response missing %s.", name)
	}
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Aimfox response missing %s.", name)
		}
	}

	return items, nil
}
