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

const googlesheetsAPIBaseURL = "https://sheets.googleapis.com/v4"

type GooglesheetsRoute struct {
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

var googlesheetsRequiredFields = map[string][]string{
	"googlesheets.add_sheet":                                    []string{"spreadsheetId"},
	"googlesheets.aggregate_column_data":                        []string{"spreadsheetId", "sheetName", "targetColumn", "operation"},
	"googlesheets.append_dimension":                             []string{"spreadsheetId", "sheetId", "dimension", "length"},
	"googlesheets.auto_resize_dimensions":                       []string{"spreadsheetId", "dimension", "startIndex", "endIndex"},
	"googlesheets.batch_clear_values_by_data_filter":            []string{"spreadsheetId", "dataFilters"},
	"googlesheets.batch_get":                                    []string{"spreadsheetId", "ranges"},
	"googlesheets.batch_update_values_by_data_filter":           []string{"spreadsheetId", "data", "valueInputOption"},
	"googlesheets.clear_basic_filter":                           []string{"spreadsheetId", "sheetId"},
	"googlesheets.clear_values":                                 []string{"spreadsheetId", "range"},
	"googlesheets.create_chart":                                 []string{"spreadsheetId", "sheetId"},
	"googlesheets.create_google_sheet1":                         nil,
	"googlesheets.create_spreadsheet_column":                    []string{"spreadsheetId"},
	"googlesheets.create_spreadsheet_row":                       []string{"spreadsheetId"},
	"googlesheets.delete_dimension":                             []string{"spreadsheetId"},
	"googlesheets.delete_sheet":                                 []string{"spreadsheetId", "sheetId"},
	"googlesheets.find_replace":                                 []string{"spreadsheetId", "find", "replace"},
	"googlesheets.format_cell":                                  []string{"spreadsheetId"},
	"googlesheets.get_conditional_format_rules":                 []string{"spreadsheetId"},
	"googlesheets.get_data_validation_rules":                    []string{"spreadsheetId"},
	"googlesheets.get_sheet_names":                              []string{"spreadsheetId"},
	"googlesheets.get_spreadsheet_by_data_filter":               []string{"spreadsheetId"},
	"googlesheets.get_spreadsheet_info":                         []string{"spreadsheetId"},
	"googlesheets.insert_dimension":                             []string{"spreadsheetId", "insertDimension"},
	"googlesheets.lookup_spreadsheet_row":                       []string{"spreadsheetId", "query"},
	"googlesheets.mutate_conditional_format_rules":              []string{"spreadsheetId", "operation", "sheetId"},
	"googlesheets.search_developer_metadata":                    []string{"spreadsheetId", "dataFilters"},
	"googlesheets.search_spreadsheets":                          nil,
	"googlesheets.set_basic_filter":                             []string{"spreadsheetId", "filter"},
	"googlesheets.set_data_validation_rule":                     []string{"spreadsheetId", "sheetId", "mode", "startRowIndex", "endRowIndex", "startColumnIndex", "endColumnIndex"},
	"googlesheets.spreadsheets_sheets_copy_to":                  []string{"spreadsheetId", "sheetId", "destinationSpreadsheetId"},
	"googlesheets.spreadsheets_values_append":                   []string{"spreadsheetId", "range", "values", "valueInputOption"},
	"googlesheets.spreadsheets_values_batch_clear":              []string{"spreadsheetId", "ranges"},
	"googlesheets.spreadsheets_values_batch_get_by_data_filter": []string{"spreadsheetId", "dataFilters"},
	"googlesheets.update_dimension_properties":                  []string{"spreadsheetId", "dimension", "startIndex", "endIndex"},
	"googlesheets.update_sheet_properties":                      []string{"spreadsheetId"},
	"googlesheets.update_spreadsheet_properties":                []string{"spreadsheetId", "properties", "fields"},
	"googlesheets.update_values_batch":                          []string{"spreadsheetId", "data", "valueInputOption"},
	"googlesheets.upsert_rows":                                  []string{"spreadsheetId", "sheetName", "rows"},
	"googlesheets.values_get":                                   []string{"spreadsheetId", "range"},
	"googlesheets.values_update":                                []string{"spreadsheetId", "range", "values", "valueInputOption"},
}

var googlesheetsRoutes = map[string]GooglesheetsRoute{
	"googlesheets.add_sheet": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}:batchUpdate",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"title", "properties", "forceUnique", "objectSheetConfig", "dataSourceConfig", "includeSpreadsheetInResponse", "responseRanges", "responseIncludeGridData"},
	},
	"googlesheets.aggregate_column_data": {
		Method: "GET",
		Path:   "/spreadsheets/{spreadsheetId}",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Query: []string{"sheetName", "targetColumn", "operation", "searchColumn", "searchValue", "caseSensitive", "hasHeaderRow", "percentageTotal"},
	},
	"googlesheets.append_dimension": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}:batchUpdate",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"sheetId", "dimension", "length", "includeSpreadsheetInResponse", "responseRanges", "responseIncludeGridData"},
	},
	"googlesheets.auto_resize_dimensions": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}:batchUpdate",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"sheetId", "sheetName", "dimension", "startIndex", "endIndex", "includeSpreadsheetInResponse", "responseRanges", "responseIncludeGridData"},
	},
	"googlesheets.batch_clear_values_by_data_filter": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}:batchClearValuesByDataFilter",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"dataFilters"},
	},
	"googlesheets.batch_get": {
		Method: "GET",
		Path:   "/spreadsheets/{spreadsheetId}/values:batchGet",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Query: []string{"ranges", "majorDimension", "valueRenderOption", "dateTimeRenderOption"},
	},
	"googlesheets.batch_update_values_by_data_filter": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}:batchUpdateValuesByDataFilter",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"data", "valueInputOption", "includeValuesInResponse", "responseValueRenderOption", "responseDateTimeRenderOption"},
	},
	"googlesheets.clear_basic_filter": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}:batchUpdate",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"sheetId", "includeSpreadsheetInResponse", "responseRanges", "responseIncludeGridData"},
	},
	"googlesheets.clear_values": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}/values/{range}:clear",
		PathMap: map[string]string{
			"{range}":         "range",
			"{spreadsheetId}": "spreadsheetId",
		},
	},
	"googlesheets.create_chart": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}:batchUpdate",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"sheetId", "chartSpec", "chartType", "dataRange", "title", "subtitle", "xAxisTitle", "yAxisTitle", "legendPosition", "backgroundRed", "backgroundGreen", "backgroundBlue"},
	},
	"googlesheets.create_google_sheet1": {
		Method: "POST",
		Path:   "/spreadsheets",
		Body:   []string{"title"},
	},
	"googlesheets.create_spreadsheet_column": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}:batchUpdate",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"sheetId", "sheetName", "insertIndex", "inheritFromBefore", "includeSpreadsheetInResponse", "responseRanges", "responseIncludeGridData"},
	},
	"googlesheets.create_spreadsheet_row": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}:batchUpdate",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"sheetId", "sheetName", "insertIndex", "inheritFromBefore", "includeSpreadsheetInResponse", "responseRanges", "responseIncludeGridData"},
	},
	"googlesheets.delete_dimension": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}:batchUpdate",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"deleteDimensionRequest", "sheetId", "sheetName", "dimension", "startIndex", "endIndex", "includeSpreadsheetInResponse", "responseRanges", "responseIncludeGridData"},
	},
	"googlesheets.delete_sheet": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}:batchUpdate",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"sheetId", "includeSpreadsheetInResponse", "responseRanges", "responseIncludeGridData"},
	},
	"googlesheets.find_replace": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}:batchUpdate",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"find", "replace", "allSheets", "range", "rangeSheetId", "sheetId", "sheetName", "startRowIndex", "endRowIndex", "startColumnIndex", "endColumnIndex", "includeFormulas", "matchCase", "matchEntireCell", "searchByRegex"},
	},
	"googlesheets.format_cell": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}:batchUpdate",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"range", "sheetName", "worksheetId", "startRowIndex", "endRowIndex", "startColumnIndex", "endColumnIndex", "red", "green", "blue", "bold", "italic", "underline", "strikethrough", "fontSize"},
	},
	"googlesheets.get_conditional_format_rules": {
		Method: "GET",
		Path:   "/spreadsheets/{spreadsheetId}",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Query: []string{"sheetId", "sheetTitle", "excludeTablesInBandedRanges"},
	},
	"googlesheets.get_data_validation_rules": {
		Method: "GET",
		Path:   "/spreadsheets/{spreadsheetId}",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Query: []string{"ranges", "sheetId", "sheetTitle", "includeEmpty"},
	},
	"googlesheets.get_sheet_names": {
		Method: "GET",
		Path:   "/spreadsheets/{spreadsheetId}",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Query: []string{"excludeHidden"},
	},
	"googlesheets.get_spreadsheet_by_data_filter": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}:getByDataFilter",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"dataFilters", "includeGridData", "excludeTablesInBandedRanges"},
	},
	"googlesheets.get_spreadsheet_info": {
		Method: "GET",
		Path:   "/spreadsheets/{spreadsheetId}",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Query: []string{"ranges", "includeGridData", "excludeTablesInBandedRanges"},
	},
	"googlesheets.insert_dimension": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}:batchUpdate",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"insertDimension", "includeSpreadsheetInResponse", "responseRanges", "responseIncludeGridData"},
	},
	"googlesheets.lookup_spreadsheet_row": {
		Method: "GET",
		Path:   "/spreadsheets/{spreadsheetId}/values:batchGet",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Query: []string{"query", "range", "caseSensitive", "normalizeWhitespace"},
	},
	"googlesheets.mutate_conditional_format_rules": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}:batchUpdate",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"operation", "sheetId", "index", "newIndex", "rule"},
	},
	"googlesheets.search_developer_metadata": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}:searchDeveloperMetadata",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"dataFilters"},
	},
	"googlesheets.search_spreadsheets": {
		Method: "GET",
		Path:   "@drive/drive/v3/files",
		Query:  []string{"query", "orderBy", "pageToken", "maxResults", "searchType", "starredOnly", "createdAfter", "modifiedAfter", "sharedWithMe", "includeTrashed", "includeSharedDrives"},
	},
	"googlesheets.set_basic_filter": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}:batchUpdate",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"filter", "includeSpreadsheetInResponse", "responseRanges", "responseIncludeGridData"},
	},
	"googlesheets.set_data_validation_rule": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}:batchUpdate",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"sheetId", "mode", "startRowIndex", "endRowIndex", "startColumnIndex", "endColumnIndex", "validationType", "values", "sourceRangeA1", "formula", "strict", "showCustomUi", "inputMessage", "filteredRowsIncluded"},
	},
	"googlesheets.spreadsheets_sheets_copy_to": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}:batchUpdate",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"sheetId", "destinationSpreadsheetId"},
	},
	"googlesheets.spreadsheets_values_append": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}/values/{range}:append",
		PathMap: map[string]string{
			"{range}":         "range",
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"values", "majorDimension", "insertDataOption", "valueInputOption", "includeValuesInResponse", "responseValueRenderOption", "responseDateTimeRenderOption"},
	},
	"googlesheets.spreadsheets_values_batch_clear": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}/values:batchClear",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"ranges"},
	},
	"googlesheets.spreadsheets_values_batch_get_by_data_filter": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}/values:batchGetByDataFilter",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"dataFilters", "majorDimension", "valueRenderOption", "dateTimeRenderOption"},
	},
	"googlesheets.update_dimension_properties": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}:batchUpdate",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"sheetId", "sheetName", "dimension", "startIndex", "endIndex", "pixelSize", "hiddenByUser", "includeSpreadsheetInResponse", "responseRanges", "responseIncludeGridData"},
	},
	"googlesheets.update_sheet_properties": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}:batchUpdate",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"updateSheetProperties", "properties", "fields", "includeSpreadsheetInResponse", "responseRanges", "responseIncludeGridData"},
	},
	"googlesheets.update_spreadsheet_properties": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}:batchUpdate",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"properties", "fields", "includeSpreadsheetInResponse", "responseRanges", "responseIncludeGridData"},
	},
	"googlesheets.update_values_batch": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}/values:batchUpdate",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"data", "valueInputOption", "includeValuesInResponse", "responseValueRenderOption", "responseDateTimeRenderOption"},
	},
	"googlesheets.upsert_rows": {
		Method: "POST",
		Path:   "/spreadsheets/{spreadsheetId}/values:batchUpdate",
		PathMap: map[string]string{
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"sheetName", "rows", "headers", "keyColumn", "keyColumnIndex", "tableStart", "strictMode", "normalizationMessage"},
	},
	"googlesheets.values_get": {
		Method: "GET",
		Path:   "/spreadsheets/{spreadsheetId}/values/{range}",
		PathMap: map[string]string{
			"{range}":         "range",
			"{spreadsheetId}": "spreadsheetId",
		},
		Query: []string{"majorDimension", "valueRenderOption", "dateTimeRenderOption"},
	},
	"googlesheets.values_update": {
		Method: "PUT",
		Path:   "/spreadsheets/{spreadsheetId}/values/{range}",
		PathMap: map[string]string{
			"{range}":         "range",
			"{spreadsheetId}": "spreadsheetId",
		},
		Body: []string{"values", "majorDimension", "valueInputOption", "includeValuesInResponse", "responseValueRenderOption", "responseDateTimeRenderOption", "autoExpandSheet"},
	},
}

type GooglesheetsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGooglesheetsExecutor() *GooglesheetsExecutor {
	return &GooglesheetsExecutor{client: http.DefaultClient, baseURL: googlesheetsAPIBaseURL}
}

func (e *GooglesheetsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := googlesheetsRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Google Sheets")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := ""
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Google Sheets", providers.OAuth2TokenExchange{
		URL: tokenEndpoint,
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range googlesheetsRequiredFields[req.ActionID] {
		if err := googlesheetsRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := googlesheetsRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path
	if strings.HasPrefix(path, "@drive/") {
		path = strings.TrimPrefix(path, "@drive")
	}

	for _, key := range route.PathKeys {
		value, err := googlesheetsPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := googlesheetsPathValue(input, key)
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
	target := strings.TrimRight(googlesheetsBaseURL(e.baseURL, route.Path), "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token}

	body, err := googlesheetsBuildBody(input, route)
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Google Sheets"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Google Sheets"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Google Sheets"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func googlesheetsBuildBody(input map[string]any, route GooglesheetsRoute) (any, error) {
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

func googlesheetsRequireField(input map[string]any, name string) error {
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

func googlesheetsPathValue(input map[string]any, name string) (string, error) {
	if err := googlesheetsRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func googlesheetsBaseURL(base, path string) string {
	if strings.HasPrefix(path, "@drive/") && base == googlesheetsAPIBaseURL {
		return "https://www.googleapis.com"
	}
	return base
}
