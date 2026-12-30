package marketing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

// brazeExecutor implements the Braze campaign and Canvas read actions.
type brazeExecutor struct {
	client *http.Client
	// baseURL overrides the credential REST endpoint; tests set it.
	baseURL string
}

func NewBrazeExecutor() *brazeExecutor {
	return &brazeExecutor{client: http.DefaultClient}
}

// redirectClient re-checks every redirect target unless private networks are
// explicitly allowed, so a public REST endpoint cannot bounce into a private host.
func (e *brazeExecutor) redirectClient(ctx context.Context) *http.Client {
	allowPrivate := providers.AllowPrivateNetworkForContext(ctx)
	client := *e.client
	previous := client.CheckRedirect
	client.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if previous != nil {
			if err := previous(request, via); err != nil {
				return err
			}
		}
		if allowPrivate {
			return nil
		}

		return providers.CheckPublicProviderTarget(request.URL.Hostname())
	}

	return &client
}

func (e *brazeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Braze", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	endpoint, err := e.restEndpoint(ctx, req.Credentials)
	if err != nil {
		return nil, err
	}
	if e.baseURL != "" {
		endpoint = e.baseURL
	}

	switch req.ActionID {
	case "braze.list_campaigns":
		query, err := brazeListQuery(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, endpoint, "/campaigns/list", query)
		if err != nil {
			return nil, err
		}
		return brazeCampaignList(payload)
	case "braze.get_campaign_details":
		campaignID, err := providers.ProviderInputString(req.Input, "campaignId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, endpoint, "/campaigns/details", brazeDetailsQuery("campaign_id", campaignID, req.Input))
		if err != nil {
			return nil, err
		}
		return brazeCampaignDetails(payload, campaignID)
	case "braze.list_canvases":
		query, err := brazeListQuery(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, endpoint, "/canvas/list", query)
		if err != nil {
			return nil, err
		}
		return brazeCanvasList(payload)
	case "braze.get_canvas_details":
		canvasID, err := providers.ProviderInputString(req.Input, "canvasId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, endpoint, "/canvas/details", brazeDetailsQuery("canvas_id", canvasID, req.Input))
		if err != nil {
			return nil, err
		}
		return brazeCanvasDetails(payload, canvasID)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// restEndpoint reads and validates the required Braze REST endpoint origin.
func (e *brazeExecutor) restEndpoint(ctx context.Context, credentials string) (string, error) {
	var values struct {
		RestEndpoint string `json:"restEndpoint"`
	}
	if err := json.Unmarshal([]byte(credentials), &values); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Braze Connection credential must be JSON with an apiKey.")
	}

	trimmed := strings.TrimSpace(values.RestEndpoint)
	if trimmed == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "restEndpoint is required")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "restEndpoint must be a valid HTTPS URL")
	}
	if parsed.Scheme != "https" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "restEndpoint must be an HTTPS URL")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || strings.TrimRight(parsed.Path, "/") != "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "restEndpoint must be a clean HTTPS origin")
	}
	if !providers.AllowPrivateNetworkForContext(ctx) {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "restEndpoint must not target a private address")
		}
	}

	return parsed.Scheme + "://" + parsed.Host, nil
}

func (e *brazeExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, endpoint, path string, query url.Values) (any, error) {
	target := strings.TrimRight(endpoint, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.redirectClient(ctx), providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"accept": "application/json", auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	ok := status >= 200 && status < 300
	payload, parseErr := brazePayload(raw, ok)
	if !ok {
		return nil, brazeStatusError(status, payload, secret)
	}
	if parseErr != nil {
		return nil, parseErr
	}

	return payload, nil
}

func brazePayload(raw []byte, ok bool) (any, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}, nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		if ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Braze returned invalid JSON")
		}
		return map[string]any{"message": string(raw)}, nil
	}

	return payload, nil
}

func brazeStatusError(status int, payload any, secret string) error {
	message := providers.ProviderRedactKey(brazeErrorMessage(payload), secret)
	if message == "" {
		message = fmt.Sprintf("Braze request failed with status %d", status)
	}
	if status == 0 {
		status = http.StatusBadGateway
	}

	return providers.ProviderStatusError(status, message)
}

func brazeErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, name := range []string{"message", "error"} {
		if text, ok := brazeOptionalString(record[name]); ok {
			return text
		}
	}
	if errors, ok := record["errors"].([]any); ok {
		messages := make([]string, 0, len(errors))
		for _, entry := range errors {
			if text, ok := entry.(string); ok && strings.TrimSpace(text) != "" {
				messages = append(messages, strings.TrimSpace(text))
			}
		}
		if len(messages) > 0 {
			return strings.Join(messages, "; ")
		}
	}

	return ""
}

func brazeListQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	page, ok, err := providers.ProviderOptionalInt(input, "page")
	if err != nil {
		return nil, err
	}
	if ok {
		query.Set("page", strconv.Itoa(page))
	}
	if archived, ok := input["includeArchived"].(bool); ok {
		query.Set("include_archived", strconv.FormatBool(archived))
	}
	brazeSetQuery(query, "sort_direction", providers.ProviderOptionalString(input, "sortDirection"))
	brazeSetQuery(query, "last_edit.time[gt]", providers.ProviderOptionalString(input, "lastEditedAfter"))

	return query, nil
}

func brazeDetailsQuery(idName, idValue string, input map[string]any) url.Values {
	query := url.Values{}
	query.Set(idName, idValue)
	if draft, ok := input["postLaunchDraftVersion"].(bool); ok {
		query.Set("post_launch_draft_version", strconv.FormatBool(draft))
	}
	if translatable, ok := input["includeHasTranslatableContent"].(bool); ok {
		query.Set("include_has_translatable_content", strconv.FormatBool(translatable))
	}

	return query
}

func brazeSetQuery(query url.Values, name, value string) {
	if value != "" {
		query.Set(name, value)
	}
}

func brazeCampaignList(payload any) (map[string]any, error) {
	record, err := brazeResponseRecord(payload, "Braze campaign list response")
	if err != nil {
		return nil, err
	}
	entries, err := brazeObjectArray(record["campaigns"], "campaigns")
	if err != nil {
		return nil, err
	}
	campaigns := make([]any, 0, len(entries))
	for _, entry := range entries {
		item, err := brazeCampaignListItem(entry)
		if err != nil {
			return nil, err
		}
		campaigns = append(campaigns, item)
	}
	result := map[string]any{"campaigns": campaigns, "raw": record}
	if message, ok := brazeOptionalString(record["message"]); ok {
		result["message"] = message
	}

	return result, nil
}

func brazeCampaignListItem(value any) (map[string]any, error) {
	record, err := brazeResponseRecord(value, "campaign item")
	if err != nil {
		return nil, err
	}
	id, err := brazeOutputString(record["id"], "campaign.id")
	if err != nil {
		return nil, err
	}
	item := map[string]any{"id": id, "raw": record}
	if name, ok := brazeOptionalString(record["name"]); ok {
		item["name"] = name
	}
	if edited, ok := brazeOptionalString(record["last_edited"]); ok {
		item["lastEdited"] = edited
	}
	if isAPI, ok := record["is_api_campaign"].(bool); ok {
		item["isApiCampaign"] = isAPI
	}
	tags, present, err := brazeOptionalStringArray(record["tags"], "campaign.tags")
	if err != nil {
		return nil, err
	}
	if present {
		item["tags"] = tags
	}

	return item, nil
}

func brazeCanvasList(payload any) (map[string]any, error) {
	record, err := brazeResponseRecord(payload, "Braze Canvas list response")
	if err != nil {
		return nil, err
	}
	entries, err := brazeObjectArray(record["canvases"], "canvases")
	if err != nil {
		return nil, err
	}
	canvases := make([]any, 0, len(entries))
	for _, entry := range entries {
		item, err := brazeCanvasListItem(entry)
		if err != nil {
			return nil, err
		}
		canvases = append(canvases, item)
	}
	result := map[string]any{"canvases": canvases, "raw": record}
	if message, ok := brazeOptionalString(record["message"]); ok {
		result["message"] = message
	}

	return result, nil
}

func brazeCanvasListItem(value any) (map[string]any, error) {
	record, err := brazeResponseRecord(value, "Canvas item")
	if err != nil {
		return nil, err
	}
	id, err := brazeOutputString(record["id"], "canvas.id")
	if err != nil {
		return nil, err
	}
	item := map[string]any{"id": id, "raw": record}
	if name, ok := brazeOptionalString(record["name"]); ok {
		item["name"] = name
	}
	if edited, ok := brazeOptionalString(record["last_edited"]); ok {
		item["lastEdited"] = edited
	}
	tags, present, err := brazeOptionalStringArray(record["tags"], "canvas.tags")
	if err != nil {
		return nil, err
	}
	if present {
		item["tags"] = tags
	}

	return item, nil
}

func brazeCampaignDetails(payload any, campaignID string) (map[string]any, error) {
	record, err := brazeResponseRecord(payload, "Braze campaign details response")
	if err != nil {
		return nil, err
	}
	campaign := map[string]any{"id": campaignID, "raw": record}
	if name, ok := brazeOptionalString(record["name"]); ok {
		campaign["name"] = name
	}
	if description, present := brazeNullableString(record, "description"); present {
		campaign["description"] = description
	}
	for field, name := range map[string]string{
		"createdAt": "created_at", "updatedAt": "updated_at", "scheduleType": "schedule_type",
	} {
		if text, ok := brazeOptionalString(record[name]); ok {
			campaign[field] = text
		}
	}
	for field, name := range map[string]string{
		"archived": "archived", "draft": "draft", "enabled": "enabled", "hasPostLaunchDraft": "has_post_launch_draft",
	} {
		if flag, ok := record[name].(bool); ok {
			campaign[field] = flag
		}
	}
	for field, name := range map[string]string{
		"channels": "channels", "tags": "tags", "teams": "teams",
	} {
		values, present, err := brazeOptionalStringArray(record[name], "campaign."+name)
		if err != nil {
			return nil, err
		}
		if present {
			campaign[field] = values
		}
	}
	if firstSent, present := brazeNullableString(record, "first_sent"); present {
		campaign["firstSent"] = firstSent
	}
	if lastSent, present := brazeNullableString(record, "last_sent"); present {
		campaign["lastSent"] = lastSent
	}
	if messages, present, err := brazeOptionalObject(record["messages"], "campaign.messages"); err != nil {
		return nil, err
	} else if present {
		campaign["messages"] = messages
	}
	if behaviors, present, err := brazeOptionalObjectArray(record["conversion_behaviors"], "campaign.conversion_behaviors"); err != nil {
		return nil, err
	} else if present {
		campaign["conversionBehaviors"] = behaviors
	}

	result := map[string]any{"campaign": campaign, "raw": record}
	if message, ok := brazeOptionalString(record["message"]); ok {
		result["message"] = message
	}

	return result, nil
}

func brazeCanvasDetails(payload any, canvasID string) (map[string]any, error) {
	record, err := brazeResponseRecord(payload, "Braze Canvas details response")
	if err != nil {
		return nil, err
	}
	canvas := map[string]any{"id": canvasID, "raw": record}
	if name, ok := brazeOptionalString(record["name"]); ok {
		canvas["name"] = name
	}
	if description, present := brazeNullableString(record, "description"); present {
		canvas["description"] = description
	}
	for field, name := range map[string]string{
		"createdAt": "created_at", "updatedAt": "updated_at", "scheduleType": "schedule_type",
	} {
		if text, ok := brazeOptionalString(record[name]); ok {
			canvas[field] = text
		}
	}
	for field, name := range map[string]string{
		"archived": "archived", "draft": "draft", "enabled": "enabled", "hasPostLaunchDraft": "has_post_launch_draft",
	} {
		if flag, ok := record[name].(bool); ok {
			canvas[field] = flag
		}
	}
	if firstEntry, present := brazeNullableString(record, "first_entry"); present {
		canvas["firstEntry"] = firstEntry
	}
	if lastEntry, present := brazeNullableString(record, "last_entry"); present {
		canvas["lastEntry"] = lastEntry
	}
	for field, name := range map[string]string{
		"channels": "channels", "tags": "tags", "teams": "teams",
	} {
		values, present, err := brazeOptionalStringArray(record[name], "canvas."+name)
		if err != nil {
			return nil, err
		}
		if present {
			canvas[field] = values
		}
	}
	for field, name := range map[string]string{
		"variants": "variants", "steps": "steps",
	} {
		values, present, err := brazeOptionalObjectArray(record[name], "canvas."+name)
		if err != nil {
			return nil, err
		}
		if present {
			canvas[field] = values
		}
	}

	result := map[string]any{"canvas": canvas, "raw": record}
	if message, ok := brazeOptionalString(record["message"]); ok {
		result["message"] = message
	}

	return result, nil
}

func brazeResponseRecord(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object.", label)
	}

	return record, nil
}

func brazeObjectArray(value any, field string) ([]any, error) {
	array, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an array", field)
	}
	out := make([]any, 0, len(array))
	for index, entry := range array {
		if _, ok := entry.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s[%d] must be an object", field, index)
		}
		out = append(out, entry)
	}

	return out, nil
}

func brazeOptionalObject(value any, field string) (map[string]any, bool, error) {
	if value == nil {
		return nil, false, nil
	}
	record, ok := value.(map[string]any)
	if !ok {
		return nil, false, contract.Errorf(contract.ErrProviderRequest, "%s must be an object", field)
	}

	return record, true, nil
}

func brazeOptionalObjectArray(value any, field string) ([]any, bool, error) {
	if value == nil {
		return nil, false, nil
	}
	array, err := brazeObjectArray(value, field)
	if err != nil {
		return nil, false, err
	}

	return array, true, nil
}

func brazeOptionalStringArray(value any, field string) ([]any, bool, error) {
	if value == nil {
		return nil, false, nil
	}
	array, ok := value.([]any)
	if !ok {
		return nil, false, contract.Errorf(contract.ErrProviderRequest, "%s must be an array", field)
	}
	out := make([]any, 0, len(array))
	for index, entry := range array {
		text, ok := entry.(string)
		if !ok {
			return nil, false, contract.Errorf(contract.ErrProviderRequest, "%s[%d] must be a string", field, index)
		}
		out = append(out, text)
	}

	return out, true, nil
}

// brazeNullableString distinguishes an absent field from an explicit JSON null.
func brazeNullableString(record map[string]any, name string) (any, bool) {
	value, present := record[name]
	if !present {
		return nil, false
	}
	if value == nil {
		return nil, true
	}
	if text, ok := brazeOptionalString(value); ok {
		return text, true
	}

	return nil, false
}

func brazeOptionalString(value any) (string, bool) {
	text, ok := value.(string)
	if !ok {
		return "", false
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return "", false
	}

	return trimmed, true
}

func brazeOutputString(value any, field string) (string, error) {
	text, ok := brazeOptionalString(value)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "%s is required.", field)
	}

	return text, nil
}
