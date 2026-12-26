package marketing

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const chattermillBaseURL = "https://api.chattermill.com/v1"

// chattermillFamily names one Chattermill collection: the API path segment,
// the output key and the singular wrapper returned by the detail endpoint.
type chattermillFamily struct {
	path  string
	key   string
	field string
}

var (
	chattermillDataSources = chattermillFamily{path: "data_sources", key: "dataSources", field: "dataSource"}
	chattermillDataTypes   = chattermillFamily{path: "data_types", key: "dataTypes", field: "dataType"}
	chattermillThemes      = chattermillFamily{path: "themes", key: "themes", field: "theme"}
	chattermillCategories  = chattermillFamily{path: "categories", key: "categories", field: "category"}
	chattermillAttributes  = chattermillFamily{path: "attributes", key: "attributes", field: "attribute"}
	chattermillTags        = chattermillFamily{path: "tags", key: "tags", field: "tag"}
)

// chattermillExecutor implements the Chattermill project, response,
// segment, metric and taxonomy actions.
type chattermillExecutor struct {
	client  *http.Client
	baseURL string
}

func NewChattermillExecutor() *chattermillExecutor {
	return &chattermillExecutor{client: http.DefaultClient, baseURL: chattermillBaseURL}
}

func (e *chattermillExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Chattermill", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "chattermill.list_projects":
		raw, err := e.getJSON(ctx, "/projects", nil, auth, secret)
		if err != nil {
			return nil, err
		}
		return map[string]any{"projects": chattermillArray(raw, "projects"), "raw": raw}, nil
	case "chattermill.get_project":
		return e.getWrappedPath(ctx, "/projects", "project", req.Input, auth, secret)
	case "chattermill.list_responses":
		return e.listResponses(ctx, req.Input, "/responses", auth, secret)
	case "chattermill.get_response":
		return e.getWrapped(ctx, req.Input, "/responses", "response", auth, secret)
	case "chattermill.create_response":
		return e.writeResponse(ctx, req.Input, http.MethodPost, auth, secret)
	case "chattermill.update_response":
		return e.writeResponse(ctx, req.Input, http.MethodPut, auth, secret)
	case "chattermill.delete_response":
		return e.deleteResponse(ctx, req.Input, auth, secret)
	case "chattermill.search_responses":
		return e.listResponses(ctx, req.Input, "/responses/search", auth, secret)
	case "chattermill.list_data_sources":
		return e.listFamily(ctx, req.Input, chattermillDataSources, auth, secret)
	case "chattermill.get_data_source":
		return e.getFamily(ctx, req.Input, chattermillDataSources, auth, secret)
	case "chattermill.list_data_types":
		return e.listFamily(ctx, req.Input, chattermillDataTypes, auth, secret)
	case "chattermill.get_data_type":
		return e.getFamily(ctx, req.Input, chattermillDataTypes, auth, secret)
	case "chattermill.list_custom_segments":
		project, err := providers.ProviderInputString(req.Input, "project")
		if err != nil {
			return nil, err
		}
		raw, err := e.getJSON(ctx, "/"+url.PathEscape(project)+"/custom_segments", nil, auth, secret)
		if err != nil {
			return nil, err
		}
		return map[string]any{"customSegments": chattermillArray(raw, "custom_segments"), "raw": raw}, nil
	case "chattermill.get_metric":
		project, err := providers.ProviderInputString(req.Input, "project")
		if err != nil {
			return nil, err
		}
		metricType, err := providers.ProviderInputString(req.Input, "type")
		if err != nil {
			return nil, err
		}
		raw, err := e.getJSON(ctx, "/"+url.PathEscape(project)+"/metrics/"+url.PathEscape(metricType), chattermillQuery(req.Input, nil), auth, secret)
		if err != nil {
			return nil, err
		}
		return map[string]any{"metric": raw, "raw": raw}, nil
	case "chattermill.list_themes":
		return e.listFamily(ctx, req.Input, chattermillThemes, auth, secret)
	case "chattermill.get_theme":
		return e.getFamily(ctx, req.Input, chattermillThemes, auth, secret)
	case "chattermill.list_categories":
		return e.listFamily(ctx, req.Input, chattermillCategories, auth, secret)
	case "chattermill.get_category":
		return e.getFamily(ctx, req.Input, chattermillCategories, auth, secret)
	case "chattermill.list_attributes":
		return e.listFamily(ctx, req.Input, chattermillAttributes, auth, secret)
	case "chattermill.get_attribute":
		return e.getFamily(ctx, req.Input, chattermillAttributes, auth, secret)
	case "chattermill.list_tags":
		return e.listFamily(ctx, req.Input, chattermillTags, auth, secret)
	case "chattermill.get_tag":
		return e.getFamily(ctx, req.Input, chattermillTags, auth, secret)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *chattermillExecutor) listResponses(ctx context.Context, input map[string]any, suffix string, auth providers.APIKeyAuth, secret string) (any, error) {
	project, err := providers.ProviderInputString(input, "project")
	if err != nil {
		return nil, err
	}
	raw, err := e.getJSON(ctx, "/"+url.PathEscape(project)+suffix, chattermillResponseQuery(input), auth, secret)
	if err != nil {
		return nil, err
	}

	return map[string]any{"responses": chattermillArray(raw, "responses"), "raw": raw}, nil
}

func (e *chattermillExecutor) writeResponse(ctx context.Context, input map[string]any, method string, auth providers.APIKeyAuth, secret string) (any, error) {
	project, err := providers.ProviderInputString(input, "project")
	if err != nil {
		return nil, err
	}
	path := "/" + url.PathEscape(project) + "/responses"
	if method == http.MethodPut {
		responseID, err := providers.ProviderInputString(input, "responseId")
		if err != nil {
			return nil, err
		}
		path += "/" + url.PathEscape(responseID)
	}
	response, _ := input["response"].(map[string]any)
	if response == nil {
		response = map[string]any{}
	}
	raw, err := e.requestJSON(ctx, path, method, nil, map[string]any{"response": response}, auth, secret)
	if err != nil {
		return nil, err
	}
	record, _ := raw.(map[string]any)
	nested, _ := record["response"].(map[string]any)

	return map[string]any{"response": nested, "raw": raw}, nil
}

func (e *chattermillExecutor) deleteResponse(ctx context.Context, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	project, err := providers.ProviderInputString(input, "project")
	if err != nil {
		return nil, err
	}
	responseID, err := providers.ProviderInputString(input, "responseId")
	if err != nil {
		return nil, err
	}
	raw, err := e.requestJSON(ctx, "/"+url.PathEscape(project)+"/responses/"+url.PathEscape(responseID), http.MethodDelete, nil, nil, auth, secret)
	if err != nil {
		return nil, err
	}

	return map[string]any{"deleted": true, "responseId": responseID, "raw": raw}, nil
}

func (e *chattermillExecutor) listFamily(ctx context.Context, input map[string]any, family chattermillFamily, auth providers.APIKeyAuth, secret string) (any, error) {
	project, err := providers.ProviderInputString(input, "project")
	if err != nil {
		return nil, err
	}
	raw, err := e.getJSON(ctx, "/"+url.PathEscape(project)+"/"+family.path, nil, auth, secret)
	if err != nil {
		return nil, err
	}

	return map[string]any{family.key: chattermillArray(raw, family.path), "raw": raw}, nil
}

func (e *chattermillExecutor) getFamily(ctx context.Context, input map[string]any, family chattermillFamily, auth providers.APIKeyAuth, secret string) (any, error) {
	project, err := providers.ProviderInputString(input, "project")
	if err != nil {
		return nil, err
	}

	return e.getWrappedPath(ctx, "/"+url.PathEscape(project)+"/"+family.path, family.field, input, auth, secret)
}

func (e *chattermillExecutor) getWrapped(ctx context.Context, input map[string]any, suffix, field string, auth providers.APIKeyAuth, secret string) (any, error) {
	project, err := providers.ProviderInputString(input, "project")
	if err != nil {
		return nil, err
	}

	return e.getWrappedPath(ctx, "/"+url.PathEscape(project)+suffix, field, input, auth, secret)
}

func (e *chattermillExecutor) getWrappedPath(ctx context.Context, path, field string, input map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	id, err := providers.ProviderInputString(input, "id")
	if err != nil {
		return nil, err
	}
	raw, err := e.getJSON(ctx, path+"/"+url.PathEscape(id), nil, auth, secret)
	if err != nil {
		return nil, err
	}
	record, _ := raw.(map[string]any)
	var wrapped any = map[string]any{}
	if nested, ok := record[field].(map[string]any); ok {
		wrapped = nested
	} else if record != nil {
		wrapped = record
	}

	return map[string]any{field: wrapped, "raw": raw}, nil
}

func (e *chattermillExecutor) getJSON(ctx context.Context, path string, query url.Values, auth providers.APIKeyAuth, secret string) (any, error) {
	return e.requestJSON(ctx, path, http.MethodGet, query, nil, auth, secret)
}

func (e *chattermillExecutor) requestJSON(ctx context.Context, path, method string, query url.Values, body map[string]any, auth providers.APIKeyAuth, secret string) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if body != nil {
		call.Body = body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := chattermillPayload(raw, status)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(chattermillErrorMessage(payload, status), secret))
	}
	if decodeErr != nil {
		return nil, decodeErr
	}

	return payload, nil
}

// chattermillPayload decodes a response body. An error response may be plain
// text; a successful one must be JSON.
func chattermillPayload(raw []byte, status int) (any, error) {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil, nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		if status < 200 || status >= 300 {
			return text, nil
		}

		return nil, contract.Errorf(contract.ErrProviderRequest, "Chattermill returned invalid JSON.")
	}

	return payload, nil
}

func chattermillArray(payload any, key string) []any {
	record, _ := payload.(map[string]any)
	if items, ok := record[key].([]any); ok {
		return items
	}

	return []any{}
}

func chattermillErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error"} {
			if text, ok := record[key].(string); ok && text != "" {
				return text
			}
		}
	}
	if text := http.StatusText(status); text != "" {
		return text
	}

	return fmt.Sprintf("Chattermill request failed with HTTP %d", status)
}

// chattermillResponseQuery maps the documented response filters onto the
// snake_case query parameters Chattermill expects.
func chattermillResponseQuery(input map[string]any) url.Values {
	return chattermillQuery(input, []chattermillQueryField{
		{"page", "page"},
		{"perPage", "per_page"},
		{"from", "from"},
		{"to", "to"},
		{"dataType", "data_type"},
		{"dataSource", "data_source"},
		{"filterProperty", "filter_property"},
		{"filterValue", "filter_value"},
		{"textAnalyticsProcessed", "text_analytics_processed"},
		{"commentPresent", "comment_present"},
		{"scoreFrom", "score_from"},
		{"scoreTo", "score_to"},
		{"customSegmentId", "custom_segment_id"},
		{"themeId", "theme_id"},
		{"updatedFrom", "updated_from"},
		{"updatedTo", "updated_to"},
		{"responseId", "response_id"},
		{"userMetaProperty", "user_meta_property"},
		{"userMetaValue", "user_meta_value"},
	})
}

type chattermillQueryField struct {
	input string
	query string
}

func chattermillQuery(input map[string]any, fields []chattermillQueryField) url.Values {
	query := url.Values{}
	if fields == nil {
		for key, value := range input {
			if text := providers.ProviderStringValue(value); text != "" {
				query.Set(key, text)
			}
		}

		return query
	}
	for _, field := range fields {
		if text := providers.ProviderStringValue(input[field.input]); text != "" {
			query.Set(field.query, text)
		}
	}

	return query
}

// chattermillProxy forwards caller requests to the Chattermill API with the
// connection's API key.
type chattermillProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewChattermillProxy() *chattermillProxy {
	forward := providers.NewHTTPProxyExecutor()
	forward.Authorize = func(apiKey string) (string, string) {
		return "Authorization", "Bearer " + apiKey
	}
	forward.Headers = func(string) map[string]string {
		return map[string]string{"accept": "application/json"}
	}

	return &chattermillProxy{forward: forward, baseURL: chattermillBaseURL}
}

func (p *chattermillProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Chattermill")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Chattermill Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
