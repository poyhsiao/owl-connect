package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	campaignCleanerBaseURL     = "https://api.campaigncleaner.com"
	campaignCleanerCreditsPath = "/v1/get_credits"
)

// campaignCleanerExecutor implements the Campaign Cleaner analysis actions.
type campaignCleanerExecutor struct {
	client  *http.Client
	baseURL string
	// upload stores generated PDF analyses in transit storage; tests replace it.
	upload providers.TransitUploader
}

func NewCampaignCleanerExecutor(upload providers.TransitUploader) *campaignCleanerExecutor {
	return &campaignCleanerExecutor{client: http.DefaultClient, baseURL: campaignCleanerBaseURL, upload: upload}
}

func (e *campaignCleanerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "campaign_cleaner.send_campaign", "campaign_cleaner.get_campaign_status", "campaign_cleaner.get_campaign",
		"campaign_cleaner.get_campaign_pdf_analysis", "campaign_cleaner.list_campaigns",
		"campaign_cleaner.get_credits", "campaign_cleaner.delete_campaign":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Campaign Cleaner", providers.APIKeyHeader("x-cc-api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input

	switch req.ActionID {
	case "campaign_cleaner.send_campaign":
		body, err := campaignCleanerSendBody(input)
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, auth, secret, http.MethodPost, "/v1/send_campaign",
			map[string]any{"send_campaign": body})
		if err != nil {
			return nil, err
		}
		campaign, err := campaignCleanerReference(payload)
		if err != nil {
			return nil, err
		}

		return map[string]any{"campaign": campaign}, nil

	case "campaign_cleaner.get_campaign_status":
		id, err := providers.ProviderInputString(input, "campaign_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, auth, secret, http.MethodPost, "/v1/get_campaign_status", campaignCleanerIDBody(id))
		if err != nil {
			return nil, err
		}
		record, err := campaignCleanerObject(payload)
		if err != nil {
			return nil, err
		}
		summary := record["campaign_status"]
		if _, ok := summary.(map[string]any); !ok {
			summary = record["campaign"]
		}
		parsed, err := campaignCleanerSummary(summary)
		if err != nil {
			return nil, err
		}

		return map[string]any{"campaign_status": parsed}, nil

	case "campaign_cleaner.get_campaign":
		id, err := providers.ProviderInputString(input, "campaign_id")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"id": id}
		if minimize, ok := input["minimize_html"].(bool); ok {
			body["minimize_html"] = minimize
		}
		payload, err := e.call(ctx, auth, secret, http.MethodPost, "/v1/get_campaign", map[string]any{"campaign": body})
		if err != nil {
			return nil, err
		}
		record, err := campaignCleanerObject(payload)
		if err != nil {
			return nil, err
		}
		campaign, ok := record["campaign"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Campaign Cleaner response missing campaign.")
		}

		return map[string]any{"campaign": campaign}, nil

	case "campaign_cleaner.get_campaign_pdf_analysis":
		return e.pdfAnalysis(ctx, auth, secret, req, input)

	case "campaign_cleaner.list_campaigns":
		payload, err := e.call(ctx, auth, secret, http.MethodGet, "/v1/get_campaign_list", nil)
		if err != nil {
			return nil, err
		}
		record, err := campaignCleanerObject(payload)
		if err != nil {
			return nil, err
		}
		campaigns := make([]any, 0)
		if items, ok := record["campaign_list"].([]any); ok {
			campaigns = make([]any, 0, len(items))
			for _, item := range items {
				summary, err := campaignCleanerSummary(item)
				if err != nil {
					return nil, err
				}
				campaigns = append(campaigns, summary)
			}
		}

		return map[string]any{"campaigns": campaigns}, nil

	case "campaign_cleaner.get_credits":
		payload, err := e.call(ctx, auth, secret, http.MethodGet, campaignCleanerCreditsPath, nil)
		if err != nil {
			return nil, err
		}
		credits, err := campaignCleanerCredits(payload)
		if err != nil {
			return nil, err
		}

		return map[string]any{"credits": credits}, nil

	default: // campaign_cleaner.delete_campaign
		id, err := providers.ProviderInputString(input, "campaign_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, auth, secret, http.MethodPost, "/v1/delete_campaign", campaignCleanerIDBody(id))
		if err != nil {
			return nil, err
		}
		record, err := campaignCleanerObject(payload)
		if err != nil {
			return nil, err
		}
		status, _ := record["status"].(string)
		if status != "success" && status != "failure" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Campaign Cleaner delete response missing status.")
		}
		out := map[string]any{"status": status}
		if message := campaignCleanerErrorMessage(record["error"]); message != "" {
			out["error"] = message
		}

		return out, nil
	}
}

func (e *campaignCleanerExecutor) call(
	ctx context.Context, auth providers.APIKeyAuth, secret, method, path string, body any,
) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     e.baseURL + path,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := campaignCleanerPayload(raw)
	if status < 200 || status >= 300 {
		return nil, campaignCleanerStatusError(status, providers.ProviderRedactKey(campaignCleanerErrorMessage(payload), secret))
	}

	return payload, nil
}

func (e *campaignCleanerExecutor) pdfAnalysis(
	ctx context.Context, auth providers.APIKeyAuth, secret string, req contract.ExecuteRequest, input map[string]any,
) (any, error) {
	if e.upload == nil {
		return nil, contract.Errorf(contract.ErrPolicyDenied, "Transit file storage is not enabled.")
	}
	id, err := providers.ProviderInputString(input, "campaign_id")
	if err != nil {
		return nil, err
	}
	header := http.Header{}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.baseURL + "/v1/get_campaign_pdf_analysis",
		Body:   campaignCleanerIDBody(id),
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
			"accept":        "application/pdf",
		},
		ResponseHeader:   &header,
		MaxResponseBytes: contract.MaxFileBytes,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, campaignCleanerStatusError(status,
			providers.ProviderRedactKey(campaignCleanerErrorMessage(campaignCleanerPayload(raw)), secret))
	}
	mimeType := header.Get("content-type")
	if mimeType == "" {
		mimeType = "application/pdf"
	}
	name := campaignCleanerDispositionFilename(header.Get("content-disposition"))
	if name == "" {
		name = "campaign-cleaner-" + id + ".pdf"
	}
	if name = campaignCleanerSanitizeFilename(name); name == "" {
		name = "campaign-cleaner.pdf"
	}
	record, err := e.upload(ctx, req.Token, name, raw, mimeType)
	if err != nil {
		return nil, err
	}
	fileID := strconv.FormatInt(record.ID, 10)

	return map[string]any{"content": map[string]any{
		"fileId":      fileID,
		"downloadUrl": "/v1/files/" + fileID,
		"sizeBytes":   len(raw),
		"name":        name,
		"mimeType":    mimeType,
	}}, nil
}

func campaignCleanerSendBody(input map[string]any) (map[string]any, error) {
	body := map[string]any{}
	html, err := providers.ProviderInputString(input, "campaign_html")
	if err != nil {
		return nil, err
	}
	body["campaign_html"] = html
	name, err := providers.ProviderInputString(input, "campaign_name")
	if err != nil {
		return nil, err
	}
	body["campaign_name"] = name
	for _, name := range []string{
		"adjust_font_colors", "adjust_font_size", "convert_h_to_p_tags", "host_extensionless_images",
		"inline_css", "inline_css_important", "media_queries_important", "preserve_media_queries",
		"remove_classes_and_ids", "remove_comments", "remove_control_non_printable", "remove_css_inheritance",
		"remove_image_height", "remove_successive_punctuation", "replace_diacritics",
		"replace_non_ascii_characters", "resize_and_host",
	} {
		if value, ok := input[name].(bool); ok {
			body[name] = value
		}
	}
	for _, name := range []string{"min_font_size_allowed", "max_font_size_allowed"} {
		value, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil {
			return nil, err
		}
		if ok {
			body[name] = value
		}
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "image_max_width"); err != nil {
		return nil, err
	} else if ok {
		body["set_image_max_width"] = value
	}
	for _, name := range []string{"custom_info", "relative_links_base_url", "webhook_url"} {
		if value, ok := input[name].(string); ok {
			body[name] = value
		}
	}
	if value, ok := input["surrounding_div"].(map[string]any); ok {
		div, err := campaignCleanerSurroundingDiv(value)
		if err != nil {
			return nil, err
		}
		if len(div) > 0 {
			body["surrounding_div"] = div
		}
	}

	return body, nil
}

func campaignCleanerSurroundingDiv(input map[string]any) (map[string]any, error) {
	out := map[string]any{}
	if value, ok, err := providers.ProviderOptionalInt(input, "max_width"); err != nil {
		return nil, err
	} else if ok {
		out["max_width"] = value
	}
	if value := providers.ProviderOptionalString(input, "text_align"); value != "" {
		out["text_align"] = value
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "font_size"); err != nil {
		return nil, err
	} else if ok {
		out["font_size"] = value
	}
	if value, ok := input["center_to_parent"].(bool); ok {
		out["center_to_parent"] = value
	}

	return out, nil
}

func campaignCleanerIDBody(id string) map[string]any {
	return map[string]any{"campaign": map[string]any{"id": id}}
}

func campaignCleanerPayload(raw []byte) any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return text
	}

	return payload
}

func campaignCleanerObject(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Campaign Cleaner response must be an object.")
	}

	return record, nil
}

func campaignCleanerReference(payload any) (map[string]any, error) {
	record, err := campaignCleanerObject(payload)
	if err != nil {
		return nil, err
	}
	campaign, _ := record["campaign"].(map[string]any)
	id, _ := campaign["id"].(string)
	if id == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Campaign Cleaner response missing campaign.id.")
	}

	return map[string]any{"id": id}, nil
}

func campaignCleanerSummary(value any) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Campaign Cleaner campaign summary response is missing.")
	}
	id, _ := record["id"].(string)
	name, _ := record["campaign_name"].(string)
	status, _ := record["status"].(string)
	dateAdded, _ := record["date_added"].(string)
	if id == "" || name == "" || status == "" || dateAdded == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Campaign Cleaner campaign summary response is incomplete.")
	}

	return map[string]any{
		"id":            id,
		"campaign_name": name,
		"status":        status,
		"date_added":    dateAdded,
	}, nil
}

func campaignCleanerCredits(payload any) (float64, error) {
	record, err := campaignCleanerObject(payload)
	if err != nil {
		return 0, err
	}
	switch value := record["credits"].(type) {
	case float64:
		return value, nil
	case string:
		if credits, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil {
			return credits, nil
		}
	}

	return 0, contract.Errorf(contract.ErrProviderRequest, "Campaign Cleaner response missing credits.")
}

func campaignCleanerErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, name := range []string{"error", "message"} {
		switch value := record[name].(type) {
		case string:
			if text := strings.TrimSpace(value); text != "" {
				return text
			}
		case map[string]any:
			for _, nested := range []string{"message", "error", "detail"} {
				if text, ok := value[nested].(string); ok && strings.TrimSpace(text) != "" {
					return strings.TrimSpace(text)
				}
			}
		}
	}

	return ""
}

func campaignCleanerStatusError(status int, message string) error {
	if strings.TrimSpace(message) == "" {
		message = "Campaign Cleaner request failed with status " + strconv.Itoa(status) + "."
	}
	switch status {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

func campaignCleanerDispositionFilename(disposition string) string {
	for _, segment := range strings.Split(disposition, ";") {
		trimmed := strings.TrimSpace(segment)
		if strings.HasPrefix(trimmed, "filename=") {
			return strings.Trim(trimmed[len("filename="):], `"`)
		}
	}

	return ""
}

func campaignCleanerSanitizeFilename(value string) string {
	var builder strings.Builder
	dash := false
	for _, char := range value {
		allowed := char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' ||
			char == '_' || char == '.' || char == '-'
		if allowed {
			builder.WriteRune(char)
			dash = false
			continue
		}
		if !dash {
			builder.WriteByte('-')
			dash = true
		}
	}

	return strings.Trim(builder.String(), "-")
}

// campaignCleanerProxy forwards caller requests to the Campaign Cleaner API
// with the connection's API key.
type campaignCleanerProxy struct {
	baseURL string
	forward *providers.HTTPProxyExecutor
}

func NewCampaignCleanerProxy() *campaignCleanerProxy {
	return &campaignCleanerProxy{
		baseURL: campaignCleanerBaseURL,
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "x-cc-api-key", apiKey
			},
		},
	}
}

func (p *campaignCleanerProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Campaign Cleaner")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Campaign Cleaner Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
