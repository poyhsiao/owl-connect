package productivity

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const dovetailBaseURL = "https://dovetail.com/api"

var dovetailSorts = map[string]bool{
	"created_at:asc": true, "created_at:desc": true, "title:asc": true, "title:desc": true,
}

// DovetailExecutor implements Dovetail token, project and data actions.
type DovetailExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewDovetailExecutor() *DovetailExecutor { return &DovetailExecutor{} }

func (e *DovetailExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return dovetailBaseURL
}

func (e *DovetailExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *DovetailExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "dovetail.get_token_info", "dovetail.list_projects", "dovetail.list_data",
		"dovetail.get_data", "dovetail.create_data", "dovetail.update_data", "dovetail.export_data":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Dovetail", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "dovetail.get_token_info":
		root, err := e.request(ctx, auth, secret, "/v1/token/info", http.MethodGet, nil, nil)
		if err != nil {
			return nil, err
		}
		token, err := dovetailDataObject(root, "Dovetail token response")
		if err != nil {
			return nil, err
		}

		return map[string]any{"token": token}, nil
	case "dovetail.list_projects":
		query, err := dovetailQuery(req.Input, true)
		if err != nil {
			return nil, err
		}
		root, err := e.request(ctx, auth, secret, "/v1/projects", http.MethodGet, query, nil)
		if err != nil {
			return nil, err
		}
		items, err := dovetailDataArray(root, "Dovetail projects response")
		if err != nil {
			return nil, err
		}
		page, err := dovetailPageMetadata(root)
		if err != nil {
			return nil, err
		}

		return dovetailMerge(map[string]any{"projects": items}, page), nil
	case "dovetail.list_data":
		query, err := dovetailQuery(req.Input, false)
		if err != nil {
			return nil, err
		}
		root, err := e.request(ctx, auth, secret, "/v1/data", http.MethodGet, query, nil)
		if err != nil {
			return nil, err
		}
		items, err := dovetailDataArray(root, "Dovetail data response")
		if err != nil {
			return nil, err
		}
		page, err := dovetailPageMetadata(root)
		if err != nil {
			return nil, err
		}

		return dovetailMerge(map[string]any{"dataItems": items}, page), nil
	case "dovetail.get_data":
		dataID, err := providers.ProviderInputString(req.Input, "dataId")
		if err != nil {
			return nil, err
		}
		root, err := e.request(ctx, auth, secret, "/v1/data/"+url.PathEscape(dataID), http.MethodGet, nil, nil)
		if err != nil {
			return nil, err
		}
		item, err := dovetailDataObject(root, "Dovetail data response")
		if err != nil {
			return nil, err
		}

		return map[string]any{"dataItem": item}, nil
	case "dovetail.create_data":
		projectID, err := providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"project_id": projectID}
		for _, name := range []string{"title", "content"} {
			if value := providers.ProviderOptionalString(req.Input, name); value != "" {
				body[name] = value
			}
		}
		if fields, ok := req.Input["fields"]; ok && fields != nil {
			if _, ok := fields.([]any); !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "fields must be an array.")
			}
			body["fields"] = fields
		}
		root, err := e.request(ctx, auth, secret, "/v1/data", http.MethodPost, nil, body)
		if err != nil {
			return nil, err
		}
		item, err := dovetailDataObject(root, "Dovetail create data response")
		if err != nil {
			return nil, err
		}

		return map[string]any{"dataItem": item}, nil
	case "dovetail.update_data":
		dataID, err := providers.ProviderInputString(req.Input, "dataId")
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		if title := providers.ProviderOptionalString(req.Input, "title"); title != "" {
			body["title"] = title
		}
		if fields, ok := req.Input["fields"]; ok && fields != nil {
			if _, ok := fields.([]any); !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "fields must be an array.")
			}
			body["fields"] = fields
		}
		root, err := e.request(ctx, auth, secret, "/v1/data/"+url.PathEscape(dataID), http.MethodPatch, nil, body)
		if err != nil {
			return nil, err
		}
		item, err := dovetailDataObject(root, "Dovetail update data response")
		if err != nil {
			return nil, err
		}

		return map[string]any{"dataItem": item}, nil
	default:
		dataID, err := providers.ProviderInputString(req.Input, "dataId")
		if err != nil {
			return nil, err
		}
		format := providers.ProviderOptionalString(req.Input, "format")
		if format != "html" && format != "markdown" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "format must be html or markdown.")
		}
		root, err := e.request(ctx, auth, secret, "/v1/data/"+url.PathEscape(dataID)+"/export/"+url.PathEscape(format), http.MethodGet, nil, nil)
		if err != nil {
			return nil, err
		}
		item, err := dovetailDataObject(root, "Dovetail export data response")
		if err != nil {
			return nil, err
		}

		return map[string]any{"exportedData": item}, nil
	}
}

func (e *DovetailExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, path, method string, query url.Values, body any) (map[string]any, error) {
	endpoint := e.baseURL() + path
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: method, URL: endpoint, Body: body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := dovetailErrorMessage(payload)
		if message == "" {
			message = fmt.Sprintf("Dovetail request failed with HTTP %d", status)
		}

		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Dovetail returned invalid JSON")
	}

	return record, nil
}

func dovetailQuery(input map[string]any, projects bool) (url.Values, error) {
	query := url.Values{}
	if cursor := providers.ProviderOptionalString(input, "startCursor"); cursor != "" {
		query.Set("page[start_cursor]", cursor)
	}
	if value, ok, err := providers.ProviderOptionalNumber(input, "limit"); err != nil {
		return nil, err
	} else if ok {
		if value < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be positive.")
		}
		query.Set("page[limit]", strconv.FormatFloat(value, 'f', -1, 64))
	}
	if sort := providers.ProviderOptionalString(input, "sort"); sort != "" {
		if !dovetailSorts[sort] {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sort is not supported.")
		}
		query.Set("sort", sort)
	}
	if contains := providers.ProviderOptionalString(input, "titleContains"); contains != "" {
		query.Set("filter[title][contains]", contains)
	}
	if !projects {
		for _, name := range []struct{ input, query string }{
			{"projectId", "filter[project_id]"}, {"createdAtGte", "filter[created_at][gte]"},
			{"createdAtLte", "filter[created_at][lte]"},
		} {
			if value := providers.ProviderOptionalString(input, name.input); value != "" {
				query.Set(name.query, value)
			}
		}
	}

	return query, nil
}

func dovetailErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	errors, ok := record["errors"].([]any)
	if !ok || len(errors) == 0 {
		return ""
	}
	first, ok := errors[0].(map[string]any)
	if !ok {
		return ""
	}
	if text, ok := first["message"].(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	if text, ok := first["title"].(string); ok && strings.TrimSpace(text) != "" {
		return text
	}

	return ""
}

func dovetailDataObject(root map[string]any, label string) (map[string]any, error) {
	record, ok := root["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must contain a data object", label)
	}

	return record, nil
}

func dovetailDataArray(root map[string]any, label string) ([]any, error) {
	items, ok := root["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must contain a data array", label)
	}
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s items must be objects", label)
		}
	}

	return items, nil
}

func dovetailPageMetadata(root map[string]any) (map[string]any, error) {
	page, ok := root["page"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Dovetail response is missing page metadata")
	}
	total, ok, err := providers.ProviderOptionalInt(map[string]any{"v": page["total_count"]}, "v")
	if err != nil || !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Dovetail page is missing total_count")
	}
	hasMore, ok := page["has_more"].(bool)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Dovetail page is missing has_more")
	}
	var nextCursor any
	if text, ok := page["next_cursor"].(string); ok && text != "" {
		nextCursor = text
	}

	return map[string]any{"totalCount": total, "hasMore": hasMore, "nextCursor": nextCursor}, nil
}

func dovetailMerge(base, extra map[string]any) map[string]any {
	for key, value := range extra {
		base[key] = value
	}

	return base
}
