package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const pdflessBaseURL = "https://api.pdfless.com"

type pdflessExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPdflessExecutor() *pdflessExecutor {
	return &pdflessExecutor{client: http.DefaultClient, baseURL: pdflessBaseURL}
}

func (e *pdflessExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Pdfless", providers.APIKeyHeader("apikey", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := "/v1/workspaces"
	query := url.Values{}
	if req.ActionID == "pdfless.list_document_templates" {
		path = "/v1/document-templates"
		for _, pair := range [][2]string{{"page", "Page"}, {"pageSize", "PageSize"}} {
			if n, ok, err := providers.ProviderOptionalInt(input, pair[0]); err != nil {
				return nil, err
			} else if ok {
				query.Set(pair[1], strconv.Itoa(n))
			}
		}
	} else if req.ActionID != "pdfless.get_workspace" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"apikey": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, pdflessErrorMessage(payload, status)), secret)
	}
	record, ok := pdflessUnwrap(payload)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Pdfless response must be an object.")
	}
	if req.ActionID == "pdfless.get_workspace" {
		active, ok := record["active"].(bool)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Pdfless response missing boolean field: active.")
		}
		created := pdflessFirstString(record, "created", "created_at")
		if created == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Pdfless response missing string field: created.")
		}
		return map[string]any{
			"workspace": map[string]any{
				"name":           providers.ProviderNullableString(record["name"]),
				"active":         active,
				"createdAt":      created,
				"updatedAt":      providers.ProviderNullableString(pdflessFirstValue(record, "modified", "modified_at", "updated_at")),
				"quota":          providers.ProviderNullableNumber(pdflessFirstValue(record, "quota")),
				"remainingQuota": providers.ProviderNullableNumber(pdflessFirstValue(record, "remainingQuota", "remaining_quota")),
			},
		}, nil
	}
	templates := make([]any, 0)
	pagination := map[string]any(nil)
	if list, ok := payload.([]any); ok {
		templates = append(templates, pdflessNormalizeTemplates(list)...)
	} else {
		rawList := pdflessTemplateArray(record["data"])
		if nested, ok := record["data"].(map[string]any); ok {
			rawList = pdflessTemplateArray(nested["data"])
			if page, ok := nested["pagination"].(map[string]any); ok {
				pagination = pdflessNormalizePagination(page)
			}
		}
		if page, ok := record["pagination"].(map[string]any); ok {
			pagination = pdflessNormalizePagination(page)
		}
		templates = append(templates, pdflessNormalizeTemplates(rawList)...)
	}
	result := map[string]any{"templates": templates}
	if pagination != nil {
		result["pagination"] = pagination
	}
	return result, nil
}

func pdflessUnwrap(payload any) (map[string]any, bool) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, false
	}
	if nested, ok := record["data"].(map[string]any); ok {
		return nested, true
	}
	return record, true
}

func pdflessTemplateArray(value any) []any {
	list, _ := value.([]any)
	return list
}

func pdflessNormalizeTemplates(items []any) []any {
	out := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := pdflessUnwrap(item)
		if !ok {
			continue
		}
		id := pdflessFirstString(record, "id")
		created := pdflessFirstString(record, "created", "created_at")
		if id == "" || created == "" {
			continue
		}
		out = append(out, map[string]any{
			"id":              id,
			"name":            providers.ProviderNullableString(record["name"]),
			"imagePreviewUrl": providers.ProviderNullableString(pdflessFirstValue(record, "imagePreviewUrl", "image_preview_url")),
			"pdfPreviewUrl":   providers.ProviderNullableString(pdflessFirstValue(record, "pdfPreviewUrl", "pdf_preview_url")),
			"createdAt":       created,
			"updatedAt":       providers.ProviderNullableString(pdflessFirstValue(record, "modified", "modified_at", "updated_at")),
		})
	}
	return out
}

func pdflessNormalizePagination(record map[string]any) map[string]any {
	return map[string]any{
		"page":       pdflessFirstInt(record, "page"),
		"pageSize":   pdflessFirstInt(record, "pageSize", "page_size"),
		"totalItems": pdflessFirstInt(record, "totalItems", "total_items"),
		"totalPages": pdflessFirstInt(record, "totalPages", "total_pages"),
	}
}

func pdflessFirstValue(record map[string]any, keys ...string) any {
	for _, key := range keys {
		if value, ok := record[key]; ok && value != nil {
			return value
		}
	}
	return nil
}

func pdflessFirstString(record map[string]any, keys ...string) string {
	for _, key := range keys {
		if text, ok := record[key].(string); ok && text != "" {
			return text
		}
	}
	return ""
}

func pdflessFirstInt(record map[string]any, keys ...string) int {
	for _, key := range keys {
		if n, ok := providers.ProviderInteger(record[key]); ok {
			return n
		}
	}
	return 0
}

func pdflessErrorMessage(payload any, status int) string {
	if message := providers.ProviderErrorMessage(payload); message != "" {
		return message
	}
	return "Pdfless request failed with HTTP " + strconv.Itoa(status) + "."
}
