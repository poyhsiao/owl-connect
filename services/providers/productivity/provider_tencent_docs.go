package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const tencentdocsAPIBaseURL = "https://docs.qq.com"

type TencentDocsRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var tencentdocsRequiredFields = map[string][]string{
	"tencent_docs.batch_update_doc":                []string{"fileID", "requests"},
	"tencent_docs.batch_update_sheet":              nil,
	"tencent_docs.convert_file_id":                 nil,
	"tencent_docs.create_file":                     []string{"title", "type"},
	"tencent_docs.generate_form_result":            nil,
	"tencent_docs.get_current_user":                nil,
	"tencent_docs.get_doc_content":                 nil,
	"tencent_docs.get_export_progress":             nil,
	"tencent_docs.get_file_metadata":               nil,
	"tencent_docs.get_sheet_range":                 nil,
	"tencent_docs.list_folder":                     nil,
	"tencent_docs.list_smartsheet_sheets":          nil,
	"tencent_docs.rename_file":                     nil,
	"tencent_docs.search_files":                    []string{"searchKey", "searchType"},
	"tencent_docs.start_export":                    []string{"fileID"},
	"tencent_docs.update_form_collection_deadline": []string{"formID"},
}

var tencentdocsRoutes = map[string]TencentDocsRoute{
	"tencent_docs.batch_update_doc": {
		Method: "POST",
		Path:   "/batch-update-doc",
		Body:   []string{"fileID", "requests", "version"},
	},
	"tencent_docs.batch_update_sheet": {
		Method: "POST",
		Path:   "/batch-update-sheet",
		Body:   []string{"fileID", "requests"},
	},
	"tencent_docs.convert_file_id": {
		Method: "GET",
		Path:   "/convert-file-id",
	},
	"tencent_docs.create_file": {
		Method: "POST",
		Path:   "/create-file",
		Body:   []string{"title", "type", "templateID", "templateVersion", "folderID", "ext"},
	},
	"tencent_docs.generate_form_result": {
		Method: "POST",
		Path:   "/generate-form-result",
		Body:   []string{"formID"},
	},
	"tencent_docs.get_current_user": {
		Method: "GET",
		Path:   "/get-current-user",
	},
	"tencent_docs.get_doc_content": {
		Method: "GET",
		Path:   "/get-doc-content",
	},
	"tencent_docs.get_export_progress": {
		Method: "GET",
		Path:   "/get-export-progress",
	},
	"tencent_docs.get_file_metadata": {
		Method: "GET",
		Path:   "/get-file-metadata",
	},
	"tencent_docs.get_sheet_range": {
		Method: "GET",
		Path:   "/get-sheet-range",
	},
	"tencent_docs.list_folder": {
		Method: "GET",
		Path:   "/list-folder",
		Query:  []string{"limit"},
	},
	"tencent_docs.list_smartsheet_sheets": {
		Method: "GET",
		Path:   "/list-smartsheet-sheets",
	},
	"tencent_docs.rename_file": {
		Method: "POST",
		Path:   "/rename-file",
		Body:   []string{"fileID", "title"},
	},
	"tencent_docs.search_files": {
		Method: "GET",
		Path:   "/search-files",
		Query:  []string{"searchKey", "searchType", "offset"},
	},
	"tencent_docs.start_export": {
		Method: "POST",
		Path:   "/start-export",
		Body:   []string{"fileID", "exportType"},
	},
	"tencent_docs.update_form_collection_deadline": {
		Method: "PATCH",
		Path:   "/update-form-collection-deadline",
		Body:   []string{"formID", "endTime"},
	},
}

type TencentDocsExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewTencentDocsExecutor() *TencentDocsExecutor {
	return &TencentDocsExecutor{client: http.DefaultClient, baseURL: tencentdocsAPIBaseURL, tokenURL: "https://docs.qq.com/oauth/v2/token"}
}

func (e *TencentDocsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := tencentdocsRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Tencent Docs")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := "https://docs.qq.com/oauth/v2/token"
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Tencent Docs", providers.OAuth2TokenExchange{
		URL: tokenEndpoint,
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range tencentdocsRequiredFields[req.ActionID] {
		if err := tencentdocsRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := tencentdocsRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := tencentdocsPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := tencentdocsPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token}

	body, err := tencentdocsBuildBody(input, route)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Tencent Docs"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Tencent Docs"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Tencent Docs"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func tencentdocsBuildBody(input map[string]any, route TencentDocsRoute) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}
	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func tencentdocsRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func tencentdocsPathValue(input map[string]any, name string) (string, error) {
	if err := tencentdocsRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
