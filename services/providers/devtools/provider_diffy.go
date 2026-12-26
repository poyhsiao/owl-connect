package devtools

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const diffyBaseURL = "https://app.diffy.website/api/"

type diffyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDiffyExecutor() *diffyExecutor {
	return &diffyExecutor{}
}

var diffyRoutes = map[string]struct {
	path      string
	outputKey string
	idField   string
}{
	"diffy.list_projects":    {"projects", "projects", ""},
	"diffy.get_project":      {"projects/{id}", "project", "projectId"},
	"diffy.list_screenshots": {"projects/{id}/screenshots", "screenshots", "projectId"},
	"diffy.get_screenshot":   {"snapshots/{id}", "screenshot", "screenshotId"},
	"diffy.list_diffs":       {"projects/{id}/diffs", "diffs", "projectId"},
	"diffy.get_diff":         {"diffs/{id}", "diff", "diffId"},
}

func (e *diffyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := diffyRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Diffy")
	if err != nil {
		return nil, err
	}
	token, err := e.exchangeKey(ctx, apiKey)
	if err != nil {
		return nil, err
	}
	redact := func(err error) error {
		return providers.ProviderRedactError(providers.ProviderRedactError(err, apiKey), token)
	}

	path := route.path
	if route.idField != "" {
		id, ok, err := providers.ProviderOptionalInt(req.Input, route.idField)
		if err != nil || !ok || id < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", route.idField)
		}
		path = strings.Replace(path, "{id}", strconv.Itoa(id), 1)
	}
	query := ""
	if req.ActionID == "diffy.list_diffs" {
		page, ok, err := providers.ProviderOptionalInt(req.Input, "page")
		if err != nil || !ok {
			page = 0
		}
		if page < 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "page must be non-negative.")
		}
		query = "?page=" + strconv.Itoa(page)
	}

	payload, err := e.call(ctx, http.MethodGet, path+query, map[string]string{"Authorization": "Bearer " + token}, nil)
	if err != nil {
		return nil, redact(err)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, redact(contract.Errorf(contract.ErrProviderRequest, "Diffy returned invalid JSON."))
	}

	switch req.ActionID {
	case "diffy.list_projects":
		return map[string]any{"projects": diffyObjectArray(record["projects"], "Diffy projects response")}, nil
	case "diffy.list_screenshots":
		return map[string]any{"screenshots": diffyObjectArray(record["screenshotsForDiff"], "Diffy screenshots response")}, nil
	case "diffy.list_diffs":
		return map[string]any{
			"diffs":      diffyObjectArray(record["diffs"], "Diffy comparisons response"),
			"page":       pageValue(query),
			"totalPages": providers.ProviderNullableNumber(record["totalPages"]),
		}, nil
	default:
		return map[string]any{route.outputKey: record}, nil
	}
}

func (e *diffyExecutor) exchangeKey(ctx context.Context, apiKey string) (string, error) {
	payload, err := e.call(ctx, http.MethodPost, "auth/key", nil, map[string]any{"key": apiKey})
	if err != nil {
		return "", providers.ProviderRedactError(err, apiKey)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return "", providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Diffy auth response did not include token."), apiKey)
	}
	token, _ := record["token"].(string)
	if token == "" {
		return "", providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Diffy auth response did not include token."), apiKey)
	}

	return token, nil
}

func (e *diffyExecutor) call(ctx context.Context, method, path string, headers map[string]string, body any) (any, error) {
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	base := e.baseURL
	if base == "" {
		base = diffyBaseURL
	}
	allHeaders := providers.ProviderRequestHeaders(providers.APIKeyAuth{}, map[string]string{"content-type": "application/json"})
	for name, value := range headers {
		allHeaders[name] = value
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method:  method,
		URL:     base + path,
		Body:    body,
		Headers: allHeaders,
	})
	if err != nil {
		return nil, err
	}
	var payload any = map[string]any{}
	if len(raw) > 0 {
		payload, err = providers.ProviderJSONValue(raw)
		if err != nil {
			if status < 200 || status >= 300 {
				return nil, providers.ProviderError("Diffy", "", status, string(raw))
			}
			return nil, contract.Errorf(contract.ErrProviderRequest, "Diffy returned invalid JSON.")
		}
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderError("Diffy", "", status, payload)
	}
	if _, ok := payload.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Diffy returned invalid JSON.")
	}

	return payload, nil
}

func diffyObjectArray(value any, label string) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return []any{}
		}
	}

	return items
}

func pageValue(query string) int {
	if query == "" {
		return 0
	}
	page, _ := strconv.Atoi(query[len("?page="):])
	return page
}

func NewDiffyProxy() *providers.PinnedProxy {
	return providers.NewPinnedProxy("Diffy", diffyBaseURL, nil)
}
