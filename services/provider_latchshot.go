package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"app/models"
	"app/services/contract"
)

const (
	latchshotBaseURL     = "https://latchshot.fly.dev"
	latchshotRenderPath  = "/v1/render"
	latchshotUsagePath   = "/v1/usage"
	latchshotJSONMaxSize = 64 * 1024
)

// latchshotExecutor renders guarded screenshots and PDFs of public pages and
// reads the API key's usage snapshot.
type latchshotExecutor struct {
	client  *http.Client
	baseURL string
	// upload stores the rendered artifact in transit storage; tests replace it.
	upload func(ctx context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error)
}

func newLatchshotExecutor() *latchshotExecutor {
	return &latchshotExecutor{client: http.DefaultClient, baseURL: latchshotBaseURL}
}

func (e *latchshotExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "latchshot.capture_page", "latchshot.get_usage":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := resolveAPIKey(req.Credentials, "Latchshot", apiKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	if req.ActionID == "latchshot.capture_page" {
		return e.capturePage(ctx, req, auth)
	}

	return e.getUsage(ctx, auth)
}

func (e *latchshotExecutor) capturePage(ctx context.Context, req contract.ExecuteRequest, auth apiKeyAuth) (any, error) {
	target, err := providerInputString(req.Input, "url")
	if err != nil {
		return nil, err
	}
	kind := providerOptionalString(req.Input, "kind")
	if kind == "" {
		kind = "screenshot"
	}
	format := providerOptionalString(req.Input, "format")
	if kind == "pdf" {
		format = "pdf"
	} else if format == "" {
		format = "png"
	}

	body := map[string]any{"url": target, "kind": kind, "format": format}
	for _, name := range []string{
		"width", "height", "scale", "fullPage", "waitUntil", "delay", "timeout",
		"darkMode", "reducedMotion", "paper", "landscape",
	} {
		if value, ok := req.Input[name]; ok {
			body[name] = value
		}
	}
	rawBody, err := json.Marshal(body)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The Latchshot request body is not JSON serializable.")
	}

	header := http.Header{}
	raw, status, err := doProviderCall(ctx, e.client, providerCall{
		Method: http.MethodPost,
		URL:    e.baseURL + latchshotRenderPath,
		Body:   json.RawMessage(rawBody),
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
			"accept":        "*/*",
		},
		ResponseHeader: &header,
	})
	if err != nil {
		return nil, providerRedactError(err, auth.HeaderValue)
	}
	if status < 200 || status >= 300 {
		message := providerRedactKey(latchshotErrorMessage(raw, status), auth.HeaderValue)
		return nil, providerStatusError(status, message)
	}

	mimeType, extension, err := latchshotArtifact(header.Get("content-type"), format)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Latchshot returned an empty artifact.")
	}

	upload := e.upload
	if upload == nil {
		if req.Token == nil {
			return nil, contract.Errorf(contract.ErrPolicyDenied, "Transit file storage is not enabled.")
		}
		upload = func(ctx context.Context, token *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
			return From(ctx).Files.UploadTransit(ctx, token, filename, body, mimeType)
		}
	}
	record, err := upload(ctx, req.Token, "latchshot-capture."+extension, raw, mimeType)
	if err != nil {
		return nil, err
	}

	out := map[string]any{
		"file": map[string]any{
			"fileId":      strconv.FormatInt(record.ID, 10),
			"downloadUrl": "/v1/files/" + strconv.FormatInt(record.ID, 10),
			"sizeBytes":   record.Size,
			"name":        record.Filename,
			"mimeType":    mimeType,
		},
	}
	if diagnostics := latchshotDiagnostics(header); len(diagnostics) > 0 {
		out["diagnostics"] = diagnostics
	}
	if quota := latchshotQuota(header); len(quota) > 0 {
		out["quota"] = quota
	}

	return out, nil
}

func (e *latchshotExecutor) getUsage(ctx context.Context, auth apiKeyAuth) (any, error) {
	raw, status, err := doProviderCall(ctx, e.client, providerCall{
		Method:  http.MethodGet,
		URL:     e.baseURL + latchshotUsagePath,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providerRedactError(err, auth.HeaderValue)
	}
	if status < 200 || status >= 300 {
		message := providerRedactKey(latchshotErrorMessage(raw, status), auth.HeaderValue)
		return nil, providerStatusError(status, message)
	}
	if len(raw) > latchshotJSONMaxSize {
		return nil, contract.Errorf(contract.ErrProviderRequest, "The Latchshot usage response exceeded %d bytes.", latchshotJSONMaxSize)
	}

	payload, err := providerJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Latchshot returned an invalid usage response.")
	}

	return latchshotUsage(payload)
}

func latchshotErrorMessage(raw []byte, status int) string {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return fmt.Sprintf("Latchshot request failed with HTTP %d.", status)
	}
	var payload any
	if json.Unmarshal(raw, &payload) == nil {
		if record, ok := payload.(map[string]any); ok {
			if nested, ok := record["error"].(map[string]any); ok {
				if message, ok := nested["message"].(string); ok && message != "" {
					return message
				}
			}
			if message, ok := record["message"].(string); ok && message != "" {
				return message
			}
		}
	}
	if len(text) > 500 {
		text = text[:500]
	}

	return text
}

func latchshotArtifact(contentType, format string) (string, string, error) {
	mimeType := strings.ToLower(strings.TrimSpace(strings.SplitN(contentType, ";", 2)[0]))
	extensions := map[string]string{
		"image/png":       "png",
		"image/jpeg":      "jpg",
		"application/pdf": "pdf",
	}
	extension, ok := extensions[mimeType]
	if !ok {
		return "", "", contract.Errorf(contract.ErrProviderRequest, "Latchshot returned an unsupported artifact type.")
	}

	expected := "image/png"
	switch format {
	case "pdf":
		expected = "application/pdf"
	case "jpeg":
		expected = "image/jpeg"
	}
	if mimeType != expected {
		return "", "", contract.Errorf(contract.ErrProviderRequest, "Latchshot artifact type did not match the requested format.")
	}

	return mimeType, extension, nil
}

func latchshotDiagnostics(header http.Header) map[string]any {
	diagnostics := map[string]any{}
	if value, ok := latchshotHeaderInteger(header, "x-latchshot-render-ms"); ok {
		diagnostics["renderMs"] = value
	}
	for name, key := range map[string]string{
		"x-latchshot-navigation": "navigation",
		"x-latchshot-fonts":      "fonts",
		"x-latchshot-scripts":    "scripts",
	} {
		if value := header.Get(name); value != "" {
			diagnostics[key] = value
		}
	}

	return diagnostics
}

func latchshotQuota(header http.Header) map[string]any {
	quota := map[string]any{}
	for name, key := range map[string]string{
		"x-quota-limit":     "limit",
		"x-quota-remaining": "remaining",
	} {
		if value, ok := latchshotHeaderInteger(header, name); ok {
			quota[key] = value
		}
	}
	if value := header.Get("x-quota-reset"); value != "" {
		quota["resetAt"] = value
	}

	return quota
}

func latchshotHeaderInteger(header http.Header, name string) (int64, bool) {
	text := header.Get(name)
	if text == "" {
		return 0, false
	}
	for _, char := range text {
		if char < '0' || char > '9' {
			return 0, false
		}
	}
	value, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0, false
	}

	return value, true
}

func latchshotUsage(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Latchshot usage response must be an object.")
	}
	customer, ok := record["customer"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Latchshot usage response is missing customer data.")
	}
	usage, ok := record["usage"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Latchshot usage response is missing usage data.")
	}

	normalizedUsage := map[string]any{}
	for _, field := range []string{"period", "plan", "resetAt"} {
		value, err := latchshotRequiredString(usage, field, "usage.")
		if err != nil {
			return nil, err
		}
		normalizedUsage[field] = value
	}
	for _, field := range []string{"limit", "remaining", "successful", "failed", "reserved", "outputBytes", "renderMs"} {
		value, err := latchshotNonNegativeInteger(usage[field], "usage."+field, false)
		if err != nil {
			return nil, err
		}
		normalizedUsage[field] = value
	}
	if updatedAt, present := usage["updatedAt"]; present && updatedAt != nil {
		value, err := latchshotNonNegativeString(updatedAt, "usage.updatedAt")
		if err != nil {
			return nil, err
		}
		normalizedUsage["updatedAt"] = value
	} else {
		normalizedUsage["updatedAt"] = nil
	}

	links, ok := record["links"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Latchshot usage response is missing continuation links.")
	}
	normalizedLinks := map[string]any{}
	for _, field := range []string{"plans", "requestPaidPlan", "requestPaidPlanDocs"} {
		value, err := latchshotRequiredString(links, field, "links.")
		if err != nil {
			return nil, err
		}
		normalizedLinks[field] = value
	}

	upgradeRequest, err := latchshotUpgradeRequest(record["upgradeRequest"])
	if err != nil {
		return nil, err
	}

	customerName, err := latchshotRequiredString(customer, "name", "customer.")
	if err != nil {
		return nil, err
	}
	customerPlan, err := latchshotRequiredString(customer, "plan", "customer.")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"customer": map[string]any{
			"name": customerName,
			"plan": customerPlan,
		},
		"usage":          normalizedUsage,
		"upgradeRequest": upgradeRequest,
		"links":          normalizedLinks,
	}, nil
}

func latchshotUpgradeRequest(value any) (any, error) {
	if value == nil {
		return nil, nil
	}
	request, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Latchshot upgrade request must be an object.")
	}

	out := map[string]any{}
	for _, field := range []string{"id", "keyId"} {
		number, err := latchshotNonNegativeInteger(request[field], "upgradeRequest."+field, true)
		if err != nil {
			return nil, err
		}
		out[field] = number
	}
	for _, field := range []string{"requestedPlan", "status", "createdAt", "updatedAt"} {
		text, err := latchshotRequiredString(request, field, "upgradeRequest.")
		if err != nil {
			return nil, err
		}
		out[field] = text
	}
	if note, ok := request["note"].(string); ok {
		out["note"] = note
	} else {
		out["note"] = nil
	}

	return out, nil
}

func latchshotRequiredString(record map[string]any, field, prefix string) (string, error) {
	value, ok := record[field].(string)
	if !ok || value == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "%s%s is invalid.", prefix, field)
	}

	return value, nil
}

func latchshotNonNegativeString(value any, field string) (string, error) {
	text, ok := value.(string)
	if !ok || text == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "%s is invalid.", field)
	}

	return text, nil
}

func latchshotNonNegativeInteger(value any, field string, positive bool) (int64, error) {
	number, ok := value.(float64)
	if !ok || number != float64(int64(number)) || (positive && number <= 0) || (!positive && number < 0) {
		return 0, contract.Errorf(contract.ErrProviderRequest, "%s is invalid.", field)
	}

	return int64(number), nil
}
