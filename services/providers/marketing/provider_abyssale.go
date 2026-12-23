package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const abyssaleBaseURL = "https://api.abyssale.com"

// abyssaleExecutor implements the Abyssale design, font, project and banner
// actions.
type abyssaleExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAbyssaleExecutor() *abyssaleExecutor {
	return &abyssaleExecutor{client: http.DefaultClient, baseURL: abyssaleBaseURL}
}

func (e *abyssaleExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "abyssale.list_designs", "abyssale.get_design", "abyssale.get_design_format",
		"abyssale.list_fonts", "abyssale.list_projects", "abyssale.create_project",
		"abyssale.generate_banner", "abyssale.get_banner", "abyssale.create_dynamic_image_url":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Abyssale", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "abyssale.list_designs":
		return e.listDesigns(ctx, auth)
	case "abyssale.get_design":
		return e.getDesign(ctx, auth, req.Input)
	case "abyssale.get_design_format":
		return e.getDesignFormat(ctx, auth, req.Input)
	case "abyssale.list_fonts":
		return e.listFonts(ctx, auth)
	case "abyssale.list_projects":
		return e.listProjects(ctx, auth)
	case "abyssale.create_project":
		return e.createProject(ctx, auth, req.Input)
	case "abyssale.generate_banner":
		return e.generateBanner(ctx, auth, req.Input)
	case "abyssale.get_banner":
		return e.getBanner(ctx, auth, req.Input)
	default:
		return e.createDynamicImageURL(ctx, auth, req.Input)
	}
}

func (e *abyssaleExecutor) listDesigns(ctx context.Context, auth providers.APIKeyAuth) (any, error) {
	payload, err := e.request(ctx, auth, http.MethodGet, "/designs", nil)
	if err != nil {
		return nil, err
	}
	designs, err := abyssaleObjectArray(payload, "Abyssale returned invalid designs payload")
	if err != nil {
		return nil, err
	}
	normalized := make([]any, 0, len(designs))
	for _, design := range designs {
		normalized = append(normalized, abyssaleNormalizeDesign(design))
	}

	return map[string]any{"designs": normalized, "raw": designs}, nil
}

func (e *abyssaleExecutor) getDesign(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	designID, err := providers.ProviderInputString(input, "designId")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, http.MethodGet, "/designs/"+providers.JSEncode(designID), nil)
	if err != nil {
		return nil, err
	}
	object, err := abyssaleObject(payload, "Abyssale returned invalid design payload")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"design":    abyssaleNormalizeDesign(object),
		"formats":   abyssaleOptionalObjectArray(object["formats"]),
		"elements":  abyssaleOptionalObjectArray(object["elements"]),
		"variables": abyssaleRecordOrEmpty(object["variables"]),
		"raw":       object,
	}, nil
}

func (e *abyssaleExecutor) getDesignFormat(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	designID, err := providers.ProviderInputString(input, "designId")
	if err != nil {
		return nil, err
	}
	formatSpecifier, err := providers.ProviderInputString(input, "formatSpecifier")
	if err != nil {
		return nil, err
	}
	path := "/designs/" + providers.JSEncode(designID) + "/formats/" + providers.JSEncode(formatSpecifier)
	payload, err := e.request(ctx, auth, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	object, err := abyssaleObject(payload, "Abyssale returned invalid design format payload")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"format":    abyssaleNormalizeFormat(object),
		"elements":  abyssaleOptionalObjectArray(object["elements"]),
		"variables": abyssaleRecordOrEmpty(object["variables"]),
		"raw":       object,
	}, nil
}

func (e *abyssaleExecutor) listFonts(ctx context.Context, auth providers.APIKeyAuth) (any, error) {
	payload, err := e.request(ctx, auth, http.MethodGet, "/fonts", nil)
	if err != nil {
		return nil, err
	}
	fonts, err := abyssaleObjectArray(payload, "Abyssale returned invalid fonts payload")
	if err != nil {
		return nil, err
	}
	normalized := make([]any, 0, len(fonts))
	for _, font := range fonts {
		normalized = append(normalized, abyssaleNormalizeFont(font))
	}

	return map[string]any{"fonts": normalized, "raw": fonts}, nil
}

func (e *abyssaleExecutor) listProjects(ctx context.Context, auth providers.APIKeyAuth) (any, error) {
	payload, err := e.request(ctx, auth, http.MethodGet, "/projects", nil)
	if err != nil {
		return nil, err
	}
	projects, err := abyssaleObjectArray(payload, "Abyssale returned invalid projects payload")
	if err != nil {
		return nil, err
	}
	normalized := make([]any, 0, len(projects))
	for _, project := range projects {
		normalized = append(normalized, abyssaleNormalizeProject(project))
	}

	return map[string]any{"projects": normalized, "raw": projects}, nil
}

func (e *abyssaleExecutor) createProject(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	name, err := providers.ProviderInputString(input, "name")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, http.MethodPost, "/projects", map[string]any{"name": name})
	if err != nil {
		return nil, err
	}
	object, err := abyssaleObject(payload, "Abyssale returned invalid project payload")
	if err != nil {
		return nil, err
	}

	return map[string]any{"project": abyssaleNormalizeProject(object), "raw": object}, nil
}

func (e *abyssaleExecutor) generateBanner(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	designID, err := providers.ProviderInputString(input, "designId")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"elements": abyssaleRecordOrEmpty(input["elements"])}
	if value := providers.ProviderOptionalString(input, "templateFormatName"); value != "" {
		body["template_format_name"] = value
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "fileCompressionLevel"); err != nil {
		return nil, err
	} else if ok {
		body["file_compression_level"] = value
	}

	payload, err := e.request(ctx, auth, http.MethodPost, "/banner-builder/"+providers.JSEncode(designID)+"/generate", body)
	if err != nil {
		return nil, err
	}
	object, err := abyssaleObject(payload, "Abyssale returned invalid banner payload")
	if err != nil {
		return nil, err
	}

	return map[string]any{"banner": abyssaleNormalizeBanner(object), "raw": object}, nil
}

func (e *abyssaleExecutor) getBanner(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	bannerID, err := providers.ProviderInputString(input, "bannerId")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, http.MethodGet, "/banners/"+providers.JSEncode(bannerID), nil)
	if err != nil {
		return nil, err
	}
	object, err := abyssaleObject(payload, "Abyssale returned invalid banner payload")
	if err != nil {
		return nil, err
	}

	return map[string]any{"banner": abyssaleNormalizeBanner(object), "raw": object}, nil
}

func (e *abyssaleExecutor) createDynamicImageURL(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	designID, err := providers.ProviderInputString(input, "designId")
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	if value, ok := abyssaleOptionalBool(input["enableRateLimit"]); ok {
		body["enable_rate_limit"] = value
	}
	if value, ok := abyssaleOptionalBool(input["enableProductionMode"]); ok {
		body["enable_production_mode"] = value
	}

	payload, err := e.request(ctx, auth, http.MethodPost, "/designs/"+providers.JSEncode(designID)+"/dynamic-image-url", body)
	if err != nil {
		return nil, err
	}
	object, err := abyssaleObject(payload, "Abyssale returned invalid dynamic image payload")
	if err != nil {
		return nil, err
	}

	imageURL := abyssaleOptionalString(object["url"])
	if imageURL == "" {
		imageURL = abyssaleOptionalString(object["dynamic_image_url"])
	}
	if imageURL == "" {
		imageURL = abyssaleOptionalString(object["dynamicImageUrl"])
	}
	id := abyssaleOptionalString(object["id"])
	if id == "" {
		id = abyssaleOptionalString(object["uid"])
	}

	return map[string]any{
		"id":  abyssaleNullableString(id),
		"url": abyssaleNullableString(imageURL),
		"raw": object,
	}, nil
}

func (e *abyssaleExecutor) request(ctx context.Context, auth providers.APIKeyAuth, method, path string, body map[string]any) (any, error) {
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}

	payload := abyssaleReadPayload(raw)
	if status < 200 || status >= 300 {
		message := abyssaleErrorMessage(payload)
		if message == "" {
			message = http.StatusText(status)
		}
		if message == "" {
			message = "Abyssale request failed"
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, auth.HeaderValue))
	}

	return payload, nil
}

func abyssaleReadPayload(raw []byte) any {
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

func abyssaleErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error", "detail", "title"} {
		if text := abyssaleOptionalString(record[key]); text != "" {
			return text
		}
	}

	return ""
}

func abyssaleNormalizeDesign(input map[string]any) map[string]any {
	return map[string]any{
		"id":         abyssaleNullableString(abyssaleOptionalString(input["id"])),
		"name":       abyssaleNullableString(abyssaleOptionalString(input["name"])),
		"type":       abyssaleDesignType(input["type"]),
		"previewUrl": abyssaleFirstString(input["preview_url"], input["previewUrl"]),
		"createdAt":  abyssaleNullableInt(input["created_at_ts"]),
		"updatedAt":  abyssaleNullableInt(input["updated_at_ts"]),
		"raw":        input,
	}
}

func abyssaleNormalizeProject(input map[string]any) map[string]any {
	return map[string]any{
		"id":        abyssaleNullableString(abyssaleOptionalString(input["id"])),
		"name":      abyssaleNullableString(abyssaleOptionalString(input["name"])),
		"createdAt": abyssaleNullableInt(input["created_at_ts"]),
		"raw":       input,
	}
}

func abyssaleNormalizeFont(input map[string]any) map[string]any {
	id := abyssaleOptionalString(input["id"])
	if id == "" {
		id = abyssaleOptionalString(input["uid"])
	}
	family := abyssaleOptionalString(input["family"])
	if family == "" {
		family = abyssaleOptionalString(input["font_family"])
	}

	return map[string]any{
		"id":     abyssaleNullableString(id),
		"name":   abyssaleNullableString(abyssaleOptionalString(input["name"])),
		"family": abyssaleNullableString(family),
		"raw":    input,
	}
}

func abyssaleNormalizeFormat(input map[string]any) map[string]any {
	dynamicImageURL := abyssaleOptionalString(input["dynamic_image_url"])
	if dynamicImageURL == "" {
		dynamicImageURL = abyssaleOptionalString(input["dynamicImageUrl"])
	}

	return map[string]any{
		"id":              abyssaleNullableString(abyssaleOptionalString(input["id"])),
		"uid":             abyssaleNullableString(abyssaleOptionalString(input["uid"])),
		"width":           abyssaleNullableInt(input["width"]),
		"height":          abyssaleNullableInt(input["height"]),
		"unit":            abyssaleNullableString(abyssaleOptionalString(input["unit"])),
		"previewUrl":      abyssaleFirstString(input["preview_url"], input["previewUrl"]),
		"dynamicImageUrl": abyssaleNullableString(dynamicImageURL),
		"raw":             input,
	}
}

func abyssaleNormalizeBanner(input map[string]any) map[string]any {
	id := abyssaleOptionalString(input["id"])
	if id == "" {
		id = abyssaleOptionalString(input["uid"])
	}
	bannerURL := abyssaleOptionalString(input["url"])
	if bannerURL == "" {
		bannerURL = abyssaleOptionalString(input["file_url"])
	}
	fileType := abyssaleOptionalString(input["file_type"])
	if fileType == "" {
		fileType = abyssaleOptionalString(input["mime_type"])
	}

	return map[string]any{
		"id":        abyssaleNullableString(id),
		"url":       abyssaleNullableString(bannerURL),
		"fileType":  abyssaleNullableString(fileType),
		"createdAt": abyssaleNullableInt(input["created_at_ts"]),
		"raw":       input,
	}
}

func abyssaleDesignType(value any) any {
	switch text := abyssaleOptionalString(value); text {
	case "static", "animated", "printer", "printer_multipage":
		return text
	default:
		return nil
	}
}

func abyssaleObject(value any, message string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}

	return record, nil
}

func abyssaleObjectArray(value any, message string) ([]map[string]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
		}
		out = append(out, record)
	}

	return out, nil
}

func abyssaleOptionalObjectArray(value any) []map[string]any {
	items, ok := value.([]any)
	if !ok {
		return []map[string]any{}
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			out = append(out, record)
		}
	}

	return out
}

func abyssaleRecordOrEmpty(value any) map[string]any {
	if record, ok := value.(map[string]any); ok {
		return record
	}

	return map[string]any{}
}

func abyssaleOptionalString(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}

	return strings.TrimSpace(text)
}

func abyssaleNullableString(value string) any {
	if value == "" {
		return nil
	}

	return value
}

func abyssaleFirstString(values ...any) any {
	for _, value := range values {
		if text := abyssaleOptionalString(value); text != "" {
			return text
		}
	}

	return nil
}

func abyssaleNullableInt(value any) any {
	number, ok := value.(float64)
	if !ok || number != float64(int(number)) {
		return nil
	}

	return int(number)
}

func abyssaleOptionalBool(value any) (bool, bool) {
	flag, ok := value.(bool)

	return flag, ok
}
