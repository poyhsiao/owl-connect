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

const googledocsAPIBaseURL = "https://docs.googleapis.com/v1"

type GoogledocsRoute struct {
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

var googledocsRequiredFields = map[string][]string{
	"googledocs.copy_document":            []string{"document_id"},
	"googledocs.create_document":          []string{"title"},
	"googledocs.create_document2":         []string{"title"},
	"googledocs.create_footer":            []string{"document_id", "type"},
	"googledocs.create_footnote":          []string{"documentId"},
	"googledocs.create_header":            []string{"documentId"},
	"googledocs.create_named_range":       []string{"documentId", "name", "rangeStartIndex", "rangeEndIndex"},
	"googledocs.create_paragraph_bullets": []string{"document_id", "createParagraphBullets"},
	"googledocs.delete_content_range":     []string{"document_id", "range"},
	"googledocs.delete_footer":            []string{"document_id", "footer_id"},
	"googledocs.delete_header":            []string{"document_id", "header_id"},
	"googledocs.delete_named_range":       []string{"document_id", "deleteNamedRange"},
	"googledocs.delete_paragraph_bullets": []string{"document_id", "range"},
	"googledocs.delete_table_column":      []string{"document_id", "requests"},
	"googledocs.delete_table_row":         []string{"documentId", "tableCellLocation"},
	"googledocs.export_document_as_pdf":   []string{"file_id"},
	"googledocs.get_document_by_id":       []string{"id"},
	"googledocs.get_document_plaintext":   []string{"document_id"},
	"googledocs.insert_inline_image":      []string{"documentId", "uri", "location"},
	"googledocs.insert_page_break":        []string{"documentId", "insertPageBreak"},
	"googledocs.insert_table_action":      []string{"documentId", "rows", "columns"},
	"googledocs.insert_table_column":      []string{"document_id", "requests"},
	"googledocs.insert_text_action":       []string{"document_id"},
	"googledocs.list_spreadsheet_charts":  []string{"spreadsheet_id"},
	"googledocs.replace_all_text":         []string{"document_id", "find_text", "replace_text"},
	"googledocs.replace_image":            []string{"document_id", "replace_image"},
	"googledocs.search_documents":         nil,
	"googledocs.unmerge_table_cells":      []string{"documentId", "tableRange"},
	"googledocs.update_document_batch":    []string{"document_id", "requests"},
	"googledocs.update_document_style":    []string{"document_id", "document_style"},
	"googledocs.update_existing_document": []string{"document_id", "editDocs"},
	"googledocs.update_table_row_style":   []string{"documentId", "updateTableRowStyle"},
}

var googledocsRoutes = map[string]GoogledocsRoute{
	"googledocs.copy_document": {
		Method: "POST",
		Path:   "/documents/{document_id}:copy",
		PathMap: map[string]string{
			"{document_id}": "document_id",
		},
		Body: []string{"title", "include_shared_drives"},
	},
	"googledocs.create_document": {
		Method: "POST",
		Path:   "/documents",
		Body:   []string{"title", "text"},
	},
	"googledocs.create_document2": {
		Method: "POST",
		Path:   "/documents",
		Body:   []string{"title"},
	},
	"googledocs.create_footer": {
		Method: "POST",
		Path:   "/documents/{document_id}:batchUpdate",
		PathMap: map[string]string{
			"{document_id}": "document_id",
		},
		Body: []string{"type", "section_break_location"},
	},
	"googledocs.create_footnote": {
		Method: "POST",
		Path:   "/documents/{documentId}:batchUpdate",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
		Body: []string{"location", "endOfSegmentLocation"},
	},
	"googledocs.create_header": {
		Method: "POST",
		Path:   "/documents/{documentId}:batchUpdate",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
		Body: []string{"type", "text", "sectionBreakLocation"},
	},
	"googledocs.create_named_range": {
		Method: "POST",
		Path:   "/documents/{documentId}:batchUpdate",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
		Body: []string{"name", "rangeStartIndex", "rangeEndIndex", "rangeSegmentId"},
	},
	"googledocs.create_paragraph_bullets": {
		Method: "POST",
		Path:   "/documents/{document_id}:batchUpdate",
		PathMap: map[string]string{
			"{document_id}": "document_id",
		},
		Body: []string{"createParagraphBullets"},
	},
	"googledocs.delete_content_range": {
		Method: "POST",
		Path:   "/documents/{document_id}:batchUpdate",
		PathMap: map[string]string{
			"{document_id}": "document_id",
		},
		Body: []string{"range"},
	},
	"googledocs.delete_footer": {
		Method: "POST",
		Path:   "/documents/{document_id}:batchUpdate",
		PathMap: map[string]string{
			"{document_id}": "document_id",
		},
		Body: []string{"footer_id", "tab_id"},
	},
	"googledocs.delete_header": {
		Method: "POST",
		Path:   "/documents/{document_id}:batchUpdate",
		PathMap: map[string]string{
			"{document_id}": "document_id",
		},
		Body: []string{"header_id", "tab_id"},
	},
	"googledocs.delete_named_range": {
		Method: "POST",
		Path:   "/documents/{document_id}:batchUpdate",
		PathMap: map[string]string{
			"{document_id}": "document_id",
		},
		Body: []string{"deleteNamedRange"},
	},
	"googledocs.delete_paragraph_bullets": {
		Method: "POST",
		Path:   "/documents/{document_id}:batchUpdate",
		PathMap: map[string]string{
			"{document_id}": "document_id",
		},
		Body: []string{"range", "tab_id"},
	},
	"googledocs.delete_table_column": {
		Method: "POST",
		Path:   "/documents/{document_id}:batchUpdate",
		PathMap: map[string]string{
			"{document_id}": "document_id",
		},
		Body: []string{"requests"},
	},
	"googledocs.delete_table_row": {
		Method: "POST",
		Path:   "/documents/{documentId}:batchUpdate",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
		Body: []string{"tableCellLocation"},
	},
	"googledocs.export_document_as_pdf": {
		Method: "GET",
		Path:   "@drive/drive/v3/files/{file_id}/export",
		PathMap: map[string]string{
			"{file_id}": "file_id",
		},
		Query: []string{"filename"},
	},
	"googledocs.get_document_by_id": {
		Method: "GET",
		Path:   "/documents/{id}",
		PathMap: map[string]string{
			"{id}": "id",
		},
		Query: []string{"include_tabs_content"},
	},
	"googledocs.get_document_plaintext": {
		Method: "GET",
		Path:   "@drive/drive/v3/files/{document_id}/export",
		PathMap: map[string]string{
			"{document_id}": "document_id",
		},
		Query: []string{"include_tables", "include_footers", "include_headers", "include_footnotes", "include_tabs_content", "table_row_delimiter", "table_cell_delimiter"},
	},
	"googledocs.insert_inline_image": {
		Method: "POST",
		Path:   "/documents/{documentId}:batchUpdate",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
		Body: []string{"uri", "location", "objectSize"},
	},
	"googledocs.insert_page_break": {
		Method: "POST",
		Path:   "/documents/{documentId}:batchUpdate",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
		Body: []string{"insertPageBreak"},
	},
	"googledocs.insert_table_action": {
		Method: "POST",
		Path:   "/documents/{documentId}:batchUpdate",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
		Body: []string{"rows", "columns", "index", "segmentId", "tabId", "insertAtEndOfSegment"},
	},
	"googledocs.insert_table_column": {
		Method: "POST",
		Path:   "/documents/{document_id}:batchUpdate",
		PathMap: map[string]string{
			"{document_id}": "document_id",
		},
		Body: []string{"requests"},
	},
	"googledocs.insert_text_action": {
		Method: "POST",
		Path:   "/documents/{document_id}:batchUpdate",
		PathMap: map[string]string{
			"{document_id}": "document_id",
		},
		Body: []string{"text_to_insert", "append_to_end", "insertion_index", "segment_id"},
	},
	"googledocs.list_spreadsheet_charts": {
		Method: "GET",
		Path:   "@sheets/sheets/v4/spreadsheets/{spreadsheet_id}",
		PathMap: map[string]string{
			"{spreadsheet_id}": "spreadsheet_id",
		},
	},
	"googledocs.replace_all_text": {
		Method: "POST",
		Path:   "/documents/{document_id}:batchUpdate",
		PathMap: map[string]string{
			"{document_id}": "document_id",
		},
		Body: []string{"find_text", "replace_text", "match_case", "search_by_regex", "tab_ids"},
	},
	"googledocs.replace_image": {
		Method: "POST",
		Path:   "/documents/{document_id}:batchUpdate",
		PathMap: map[string]string{
			"{document_id}": "document_id",
		},
		Body: []string{"replace_image"},
	},
	"googledocs.search_documents": {
		Method: "GET",
		Path:   "@drive/drive/v3/files",
		Query:  []string{"query", "order_by", "page_token", "max_results", "starred_only", "created_after", "modified_after", "shared_with_me", "include_trashed", "include_shared_drives"},
	},
	"googledocs.unmerge_table_cells": {
		Method: "POST",
		Path:   "/documents/{documentId}:batchUpdate",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
		Body: []string{"tableRange"},
	},
	"googledocs.update_document_batch": {
		Method: "POST",
		Path:   "/documents/{document_id}:batchUpdate",
		PathMap: map[string]string{
			"{document_id}": "document_id",
		},
		Body: []string{"requests", "write_control"},
	},
	"googledocs.update_document_style": {
		Method: "POST",
		Path:   "/documents/{document_id}:batchUpdate",
		PathMap: map[string]string{
			"{document_id}": "document_id",
		},
		Body: []string{"document_style", "fields", "tab_id"},
	},
	"googledocs.update_existing_document": {
		Method: "POST",
		Path:   "/documents/{document_id}:batchUpdate",
		PathMap: map[string]string{
			"{document_id}": "document_id",
		},
		Body: []string{"editDocs"},
	},
	"googledocs.update_table_row_style": {
		Method: "POST",
		Path:   "/documents/{documentId}:batchUpdate",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
		Body: []string{"updateTableRowStyle"},
	},
}

type GoogledocsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGoogledocsExecutor() *GoogledocsExecutor {
	return &GoogledocsExecutor{client: http.DefaultClient, baseURL: googledocsAPIBaseURL}
}

func (e *GoogledocsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := googledocsRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Google Docs")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := ""
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Google Docs", providers.OAuth2TokenExchange{
		URL: tokenEndpoint,
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range googledocsRequiredFields[req.ActionID] {
		if err := googledocsRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := googledocsRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path
	if strings.HasPrefix(path, "@drive/") || strings.HasPrefix(path, "@sheets/") {
		if cut := strings.IndexByte(path, '/'); cut > 0 {
			path = path[cut:]
		}
	}

	for _, key := range route.PathKeys {
		value, err := googledocsPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := googledocsPathValue(input, key)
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
	target := strings.TrimRight(googledocsBaseURL(e.baseURL, route.Path), "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token}

	body, err := googledocsBuildBody(input, route)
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Google Docs"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Google Docs"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Google Docs"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func googledocsBuildBody(input map[string]any, route GoogledocsRoute) (any, error) {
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

func googledocsRequireField(input map[string]any, name string) error {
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

func googledocsPathValue(input map[string]any, name string) (string, error) {
	if err := googledocsRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func googledocsBaseURL(base, path string) string {
	if base != googledocsAPIBaseURL {
		return base
	}
	switch {
	case strings.HasPrefix(path, "@drive/"):
		return "https://www.googleapis.com"
	case strings.HasPrefix(path, "@sheets/"):
		return "https://sheets.googleapis.com"
	default:
		return base
	}
}
