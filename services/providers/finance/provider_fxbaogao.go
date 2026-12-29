package finance

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const fxbaogaoDefaultBaseURL = "https://api.fxbaogao.com"

type fxbaogaoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFxbaogaoExecutor() *fxbaogaoExecutor {
	return &fxbaogaoExecutor{client: http.DefaultClient, baseURL: fxbaogaoDefaultBaseURL}
}

func (e *fxbaogaoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Fxbaogao",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Headers: map[string]string{"content-type": "application/json"},
		Routes: map[string]providers.RESTRoute{
			"fxbaogao.search_reports": {
				Method:       http.MethodPost,
				Path:         "/mofoun/agent/search",
				ForwardInput: true,
				Defaults:     map[string]any{"keywords": "", "orgNames": []any{}, "pageNum": 1},
			},
			"fxbaogao.get_paragraphs": {
				Method:       http.MethodPost,
				Path:         "/mofoun/agent/paragraph",
				Required:     []string{"reportId"},
				ForwardInput: true,
			},
			"fxbaogao.get_pdf_url": {
				Method:   http.MethodGet,
				Path:     "/mofoun/agent/download",
				Required: []string{"reportId"},
				Query:    []string{"reportId"},
			},
		},
		Message: fxbaogaoErrorMessage,
		StatusError: func(status int, message string) error {
			if status == http.StatusTooManyRequests {
				return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
			}
			return providers.ProviderStatusError(http.StatusBadGateway, message)
		},
		Transform: func(action string, payload any, _ http.Header, input map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Fxbaogao response must be an object.")
			}
			if code, ok := record["code"].(float64); ok && code != 0 {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, fxbaogaoErrorMessage(record, http.StatusOK))
			}
			switch action {
			case "fxbaogao.search_reports":
				var reports []any
				if data, ok := record["data"].([]any); ok {
					reports = data
				} else if data, ok := record["data"].(map[string]any); ok {
					reports, _ = data["dataList"].([]any)
				}
				if reports == nil {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Fxbaogao search response is missing its report list.")
				}
				normalized := make([]any, 0, len(reports))
				for _, item := range reports {
					report, ok := item.(map[string]any)
					if !ok || report["reportId"] == nil {
						normalized = append(normalized, item)
						continue
					}
					copied := make(map[string]any, len(report)+1)
					for key, value := range report {
						copied[key] = value
					}
					copied["reportUrl"] = "https://www.fxbaogao.com/view?id=" + url.QueryEscape(providers.ProviderStringValue(report["reportId"]))
					normalized = append(normalized, copied)
				}
				return map[string]any{"reports": normalized, "raw": record}, nil
			case "fxbaogao.get_pdf_url":
				return map[string]any{
					"reportId":  input["reportId"],
					"resources": fxbaogaoPDFResources(record),
					"raw":       record,
				}, nil
			default:
				return record, nil
			}
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func fxbaogaoErrorMessage(payload any, status int) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	parts := make([]string, 0, 2)
	for _, key := range []string{"code", "msg", "message"} {
		if value := providers.ProviderStringValue(record[key]); value != "" {
			parts = append(parts, value)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "Fxbaogao request failed: " + strings.Join(parts, ": ")
}

func fxbaogaoPDFResources(payload map[string]any) []any {
	keySet := map[string]bool{"pdfurl": true, "url": true, "fileurl": true, "downloadurl": true}
	resources := []any{}
	seen := map[string]bool{}
	var walk func(value any)
	walk = func(value any) {
		switch typed := value.(type) {
		case []any:
			for _, item := range typed {
				walk(item)
			}
		case map[string]any:
			for field, child := range typed {
				reference, ok := child.(string)
				if !ok {
					walk(child)
					continue
				}
				lower := strings.ToLower(field)
				reference = strings.TrimSpace(reference)
				if reference == "" || !(keySet[lower] ||
					(lower == "data" && (strings.HasPrefix(reference, "http://") || strings.HasPrefix(reference, "https://") ||
						strings.HasPrefix(reference, "/") || strings.Contains(strings.ToLower(reference), ".pdf")))) {
					continue
				}
				parsed, err := url.Parse(reference)
				if err != nil {
					continue
				}
				if !parsed.IsAbs() {
					base, baseErr := url.Parse("https://dr.fxbaogao.com/")
					if baseErr != nil {
						continue
					}
					parsed = base.ResolveReference(parsed)
				}
				if parsed.Scheme == "http" || parsed.Scheme == "https" {
					if !seen[parsed.String()] {
						seen[parsed.String()] = true
						resources = append(resources, map[string]any{"field": field, "url": parsed.String()})
					}
				}
			}
		}
	}
	walk(payload)
	return resources
}
