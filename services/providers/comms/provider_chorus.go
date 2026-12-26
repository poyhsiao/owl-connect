package comms

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/credentials"
	"app/services/providers"
)

const chorusAPIBaseURL = "https://chorus.ai"

const chorusValidationPath = "/api/v1/users/me"

// chorusExecutor implements the Chorus account, team, engagement, conversation
// and scorecard reads and the Chorus proxy.
type chorusExecutor struct {
	client  *http.Client
	baseURL string
}

func NewChorusExecutor() *chorusExecutor {
	return &chorusExecutor{client: http.DefaultClient, baseURL: chorusAPIBaseURL}
}

func (e *chorusExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Chorus", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}
	switch req.ActionID {
	case "chorus.get_current_user":
		payload, err := e.request(ctx, secret, "/api/v1/users/me", nil, "application/vnd.api+json", false)
		if err != nil {
			return nil, err
		}

		user, err := chorusResource(payload, "Chorus current user response")
		if err != nil {
			return nil, err
		}

		return map[string]any{"user": user}, nil
	case "chorus.list_teams":
		payload, err := e.request(ctx, secret, "/api/v1/teams", nil, "application/vnd.api+json", false)
		if err != nil {
			return nil, err
		}
		teams, err := chorusResourceArray(payload, "Chorus teams response")
		if err != nil {
			return nil, err
		}

		return map[string]any{"teams": teams}, nil
	case "chorus.get_team":
		teamID, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, secret, "/api/v1/teams/"+url.PathEscape(teamID), nil, "application/vnd.api+json", false)
		if err != nil {
			return nil, err
		}

		team, err := chorusResource(payload, "Chorus team response")
		if err != nil {
			return nil, err
		}

		return map[string]any{"team": team}, nil
	case "chorus.list_engagements":
		query := chorusQuery(req.Input, chorusEngagementQuery)
		payload, err := e.request(ctx, secret, "/v3/engagements", query, "application/json", false)
		if err != nil {
			return nil, err
		}
		body, err := chorusObject(payload, "Chorus engagements response")
		if err != nil {
			return nil, err
		}
		engagements, err := chorusObjectArray(body["engagements"], "Chorus engagements")
		if err != nil {
			return nil, err
		}
		var continuationKey any
		if text, ok := body["continuation_key"].(string); ok {
			continuationKey = text
		}

		return map[string]any{"engagements": engagements, "continuationKey": continuationKey}, nil
	case "chorus.get_conversation":
		conversationID, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		query := chorusQuery(req.Input, chorusConversationQuery)
		payload, err := e.request(ctx, secret, "/api/v1/conversations/"+url.PathEscape(conversationID), query, "application/vnd.api+json", false)
		if err != nil {
			return nil, err
		}

		conversation, err := chorusResource(payload, "Chorus conversation response")
		if err != nil {
			return nil, err
		}

		return map[string]any{"conversation": conversation}, nil
	case "chorus.list_scorecards":
		query := chorusQuery(req.Input, chorusScorecardQuery)
		payload, err := e.request(ctx, secret, "/api/v1/scorecards", query, "application/vnd.api+json", false)
		if err != nil {
			return nil, err
		}
		scorecards, err := chorusResourceArray(payload, "Chorus scorecards response")
		if err != nil {
			return nil, err
		}

		return map[string]any{"scorecards": scorecards}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity reads the current user to prove the API token works.
func (e *chorusExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	_, secret, err := providers.ResolveAPIKeySecret(credential, "Chorus", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return "", err
	}
	payload, err := e.request(ctx, secret, chorusValidationPath, nil, "application/vnd.api+json", true)
	if err != nil {
		return "", err
	}
	user, err := chorusResource(payload, "Chorus current user response")
	if err != nil {
		return "", err
	}
	if id, ok := credentials.ProviderIdentity(user, "id"); ok {
		return "chorus:user:" + id, nil
	}

	return "chorus:user:api_key", nil
}

func (e *chorusExecutor) request(ctx context.Context, secret, path string, query url.Values, accept string, validate bool) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + "/" + strings.TrimPrefix(path, "/")
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
		Headers: map[string]string{
			"accept":        accept,
			"authorization": secret,
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil && (status >= 200 && status < 300) {
		return nil, contract.Errorf(contract.ErrProviderRequest, "invalid Chorus JSON response")
	}
	if parseErr != nil {
		payload = string(raw)
	}
	if status < 200 || status >= 300 {
		message := chorusErrorMessage(payload)
		if message == "" {
			message = fmt.Sprintf("Chorus request failed with status %d", status)
		}
		message = providers.ProviderRedactKey(message, secret)
		if validate && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}

		return nil, providers.ProviderStatusError(status, message)
	}

	return payload, nil
}

func chorusErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if text, ok := record["message"].(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	if text, ok := record["detail"].(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	if text, ok := record["error"].(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
		if first, ok := errors[0].(map[string]any); ok {
			for _, name := range []string{"detail", "title"} {
				if text, ok := first[name].(string); ok && strings.TrimSpace(text) != "" {
					return text
				}
			}
		}
	}

	return ""
}

func chorusObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s is invalid", label)
	}

	return record, nil
}

func chorusResource(payload any, label string) (map[string]any, error) {
	body, err := chorusObject(payload, label)
	if err != nil {
		return nil, err
	}

	return chorusObject(body["data"], label+" data")
}

func chorusResourceArray(payload any, label string) ([]any, error) {
	body, err := chorusObject(payload, label)
	if err != nil {
		return nil, err
	}

	return chorusObjectArray(body["data"], label+" data")
}

func chorusObjectArray(value any, label string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s is invalid", label)
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s item is invalid", label)
		}
		out = append(out, record)
	}

	return out, nil
}

type chorusQueryMapping struct {
	input  string
	query  string
	format func(any) (string, bool)
}

var chorusEngagementQuery = []chorusQueryMapping{
	{"compliance", "compliance", chorusScalarQuery},
	{"continuationKey", "continuation_key", chorusScalarQuery},
	{"dispositionConnected", "disposition_connected", chorusScalarQuery},
	{"dispositionGatekeeper", "disposition_gatekeeper", chorusScalarQuery},
	{"dispositionTree", "disposition_tree", chorusScalarQuery},
	{"dispositionVoicemail", "disposition_voicemail", chorusScalarQuery},
	{"engagementIds", "engagement_id", chorusCommaArrayQuery},
	{"engagementType", "engagement_type", chorusScalarQuery},
	{"contentType", "content_type", chorusScalarQuery},
	{"maxDate", "max_date", chorusScalarQuery},
	{"maxDuration", "max_duration", chorusScalarQuery},
	{"minDate", "min_date", chorusScalarQuery},
	{"minDuration", "min_duration", chorusScalarQuery},
	{"participantsEmail", "participants_email", chorusScalarQuery},
	{"teamIds", "team_id", chorusCommaArrayQuery},
	{"userIds", "user_id", chorusCommaArrayQuery},
	{"withTrackers", "with_trackers", chorusScalarQuery},
}

var chorusConversationQuery = []chorusQueryMapping{
	{"fields", "fields", chorusCommaArrayQuery},
	{"forceRegeneration", "force_regeneration", chorusScalarQuery},
	{"skipSummaryGeneration", "skip_summary_generation", chorusScalarQuery},
	{"includeMeetingMetadata", "include_meeting_metadata", chorusScalarQuery},
}

var chorusScorecardQuery = []chorusQueryMapping{
	{"recipientIds", "filter[recipients]", chorusCommaArrayQuery},
	{"reviewerIds", "filter[reviewers]", chorusCommaArrayQuery},
	{"initiativeId", "filter[initiative]", chorusScalarQuery},
	{"submittedRange", "filter[submitted]", chorusScalarQuery},
	{"pageSize", "page[size]", chorusScalarQuery},
	{"pageNumber", "page[number]", chorusScalarQuery},
}

func chorusQuery(input map[string]any, mappings []chorusQueryMapping) url.Values {
	query := url.Values{}
	for _, mapping := range mappings {
		formatted, ok := mapping.format(input[mapping.input])
		if ok && formatted != "" {
			query.Set(mapping.query, formatted)
		}
	}

	return query
}

func chorusScalarQuery(value any) (string, bool) {
	switch typed := value.(type) {
	case nil:
		return "", false
	case string:
		if typed == "" {
			return "", false
		}

		return typed, true
	case bool:
		return strconv.FormatBool(typed), true
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	case int:
		return strconv.Itoa(typed), true
	default:
		return fmt.Sprint(typed), true
	}
}

func chorusCommaArrayQuery(value any) (string, bool) {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return "", false
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, chorusArrayItem(item))
	}

	return strings.Join(parts, ","), true
}

func chorusArrayItem(value any) string {
	switch typed := value.(type) {
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case string:
		return typed
	default:
		return fmt.Sprint(typed)
	}
}

type chorusProxy struct {
	executor *chorusExecutor
}

func NewChorusProxy() *chorusProxy {
	return &chorusProxy{executor: NewChorusExecutor()}
}

// Proxy forwards a caller request to Chorus with the raw API token as Authorization.
func (p *chorusProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Chorus", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}
	req.Credentials = fmt.Sprintf(`{"baseUrl":%q,"apiKey":%q}`, p.executor.baseURL, secret)
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Headers: func(key string) map[string]string {
			return map[string]string{"Authorization": key, "accept": "application/json"}
		},
	}

	return forward.Proxy(ctx, req)
}
