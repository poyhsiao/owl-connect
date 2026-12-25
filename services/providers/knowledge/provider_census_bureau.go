package knowledge

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const censusBureauBaseURL = "https://api.census.gov"

// censusBureauExecutor implements the Census Data API metadata and query endpoints.
type censusBureauExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCensusBureauExecutor() *censusBureauExecutor {
	return &censusBureauExecutor{client: http.DefaultClient, baseURL: censusBureauBaseURL}
}

func (e *censusBureauExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Census Bureau", providers.APIKeyQuery("key"))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "census_bureau.list_datasets":
		return e.listDatasets(ctx, auth, req.Input)
	case "census_bureau.list_variables":
		return e.listVariables(ctx, auth, req.Input)
	case "census_bureau.list_groups":
		return e.listGroups(ctx, auth, req.Input)
	case "census_bureau.get_group":
		return e.getGroup(ctx, auth, req.Input)
	case "census_bureau.query_dataset":
		return e.queryDataset(ctx, auth, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *censusBureauExecutor) listDatasets(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	payload, err := e.request(ctx, auth, "/data.json", url.Values{})
	if err != nil {
		return nil, err
	}
	record, err := censusRecord(payload, "Census datasets response")
	if err != nil {
		return nil, err
	}
	items, err := censusArray(record["dataset"], "Census datasets response dataset")
	if err != nil {
		return nil, err
	}
	datasets := make([]map[string]any, 0, len(items))
	for _, item := range items {
		dataset, err := censusDataset(item)
		if err != nil {
			return nil, err
		}
		datasets = append(datasets, dataset)
	}
	filtered, err := censusFilterDatasets(datasets, input)
	if err != nil {
		return nil, err
	}
	offset := 0
	if value, ok, err := providers.ProviderOptionalInt(input, "offset"); err != nil {
		return nil, err
	} else if ok {
		if value < 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "offset must not be negative.")
		}
		offset = value
	}
	limit := 50
	if value, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if ok {
		if value < 1 || value > 500 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 500.")
		}
		limit = value
	}
	if offset > len(filtered) {
		offset = len(filtered)
	}
	end := offset + limit
	if end > len(filtered) {
		end = len(filtered)
	}
	page := make([]any, 0, end-offset)
	for _, dataset := range filtered[offset:end] {
		page = append(page, dataset)
	}

	return map[string]any{"datasets": page, "count": len(page), "totalMatched": len(filtered)}, nil
}

func (e *censusBureauExecutor) listVariables(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	datasetPath, err := censusDatasetPath(input["datasetPath"])
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, "/data/"+datasetPath+"/variables.json", url.Values{})
	if err != nil {
		return nil, err
	}
	record, err := censusRecord(payload, "Census variables response")
	if err != nil {
		return nil, err
	}
	variables, err := censusVariables(record["variables"])
	if err != nil {
		return nil, err
	}

	return map[string]any{"variables": variables, "count": len(variables), "raw": record}, nil
}

func (e *censusBureauExecutor) listGroups(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	datasetPath, err := censusDatasetPath(input["datasetPath"])
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, "/data/"+datasetPath+"/groups.json", url.Values{})
	if err != nil {
		return nil, err
	}
	record, err := censusRecord(payload, "Census groups response")
	if err != nil {
		return nil, err
	}
	items, err := censusArray(record["groups"], "Census groups response groups")
	if err != nil {
		return nil, err
	}
	groups := make([]any, 0, len(items))
	for _, item := range items {
		group, err := censusGroup(item)
		if err != nil {
			return nil, err
		}
		groups = append(groups, group)
	}

	return map[string]any{"groups": groups, "count": len(groups), "raw": record}, nil
}

func (e *censusBureauExecutor) getGroup(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	datasetPath, err := censusDatasetPath(input["datasetPath"])
	if err != nil {
		return nil, err
	}
	group, err := censusRequiredString(input["group"], "group")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, "/data/"+datasetPath+"/groups/"+url.PathEscape(group)+".json", url.Values{})
	if err != nil {
		return nil, err
	}
	record, err := censusRecord(payload, "Census group response")
	if err != nil {
		return nil, err
	}
	variables, err := censusVariables(record["variables"])
	if err != nil {
		return nil, err
	}
	name := censusOptionalString(record["name"])
	if name == "" {
		name = group
	}

	return map[string]any{
		"group": map[string]any{
			"name":        name,
			"description": censusOptionalStringOrNil(record["description"]),
			"variables":   variables,
			"raw":         record,
		},
	}, nil
}

func (e *censusBureauExecutor) queryDataset(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	datasetPath, err := censusDatasetPath(input["datasetPath"])
	if err != nil {
		return nil, err
	}
	query, err := censusDatasetQuery(input)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, "/data/"+datasetPath, query)
	if err != nil {
		return nil, err
	}

	return censusQueryRows(payload)
}

func (e *censusBureauExecutor) request(ctx context.Context, auth providers.APIKeyAuth, path string, query url.Values) (any, error) {
	query.Set(auth.QueryName, auth.QueryValue)
	baseURL := e.baseURL
	if strings.TrimSpace(baseURL) == "" {
		baseURL = censusBureauBaseURL
	}
	target := strings.TrimRight(baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}
	payload := censusPayload(raw)
	if status < 200 || status >= 300 {
		message := censusErrorMessage(payload)
		if message == "" {
			message = "Census Bureau request failed"
		}

		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, auth.QueryValue))
	}

	return payload, nil
}

func censusPayload(raw []byte) any {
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

func censusErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, name := range []string{"error", "message", "title", "description"} {
		if message, ok := record[name].(string); ok && message != "" {
			return message
		}
	}

	return ""
}

func censusDatasetPath(value any) (string, error) {
	raw, err := censusRequiredString(value, "datasetPath")
	if err != nil {
		return "", err
	}
	switch {
	case strings.HasPrefix(raw, "/data/"):
		raw = raw[len("/data/"):]
	case strings.HasPrefix(raw, "data/"):
		raw = raw[len("data/"):]
	}
	segments := make([]string, 0)
	for _, segment := range strings.Split(raw, "/") {
		segment = strings.TrimSpace(segment)
		if segment != "" {
			segments = append(segments, segment)
		}
	}
	if len(segments) == 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "datasetPath must include a Census dataset path.")
	}
	for _, segment := range segments {
		if segment == "." || segment == ".." || strings.ContainsAny(segment, "?#\\:") {
			return "", contract.Errorf(contract.ErrInvalidInput, "datasetPath contains an unsupported segment.")
		}
	}
	for index, segment := range segments {
		segments[index] = url.PathEscape(segment)
	}

	return strings.Join(segments, "/"), nil
}

func censusDatasetQuery(input map[string]any) (url.Values, error) {
	variables, err := censusStringArray(input["variables"], "variables")
	if err != nil {
		return nil, err
	}
	geoFor, err := censusRequiredString(input["for"], "for")
	if err != nil {
		return nil, err
	}
	query := url.Values{"get": {strings.Join(variables, ",")}, "for": {geoFor}}
	if value, ok := input["in"]; ok && value != nil {
		if items, isArray := censusSlice(value); isArray {
			parts := make([]string, 0, len(items))
			for index, item := range items {
				part, err := censusRequiredString(item, "in["+strconv.Itoa(index)+"]")
				if err != nil {
					return nil, err
				}
				parts = append(parts, part)
			}
			query.Set("in", strings.Join(parts, "+"))
		} else {
			part, err := censusRequiredString(value, "in")
			if err != nil {
				return nil, err
			}
			query.Set("in", part)
		}
	}
	predicates, _ := input["predicates"].(map[string]any)
	keys := make([]string, 0, len(predicates))
	for key := range predicates {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		switch strings.ToLower(key) {
		case "get", "for", "in", "key", "api_key":
			return nil, contract.Errorf(contract.ErrInvalidInput, "predicates must not include reserved Census query parameter: %s", key)
		}
		values, err := censusPredicateValues(predicates[key], key)
		if err != nil {
			return nil, err
		}
		for _, value := range values {
			query.Add(key, value)
		}
	}

	return query, nil
}

func censusPredicateValues(value any, name string) ([]string, error) {
	if items, ok := censusSlice(value); ok {
		if len(items) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "predicates.%s must not be an empty array.", name)
		}
		values := make([]string, 0, len(items))
		for index, item := range items {
			text, err := censusPredicateScalar(item, name+"["+strconv.Itoa(index)+"]")
			if err != nil {
				return nil, err
			}
			values = append(values, text)
		}

		return values, nil
	}
	text, err := censusPredicateScalar(value, name)
	if err != nil {
		return nil, err
	}

	return []string{text}, nil
}

func censusPredicateScalar(value any, name string) (string, error) {
	switch scalar := value.(type) {
	case string:
		if trimmed := strings.TrimSpace(scalar); trimmed != "" {
			return trimmed, nil
		}
	case float64:
		if !math.IsNaN(scalar) && !math.IsInf(scalar, 0) {
			return strconv.FormatFloat(scalar, 'f', -1, 64), nil
		}
	case int:
		return strconv.Itoa(scalar), nil
	case bool:
		return strconv.FormatBool(scalar), nil
	}

	return "", contract.Errorf(contract.ErrInvalidInput, "predicates.%s must be a scalar value.", name)
}

func censusDataset(value any) (map[string]any, error) {
	record, err := censusRecord(value, "Census dataset")
	if err != nil {
		return nil, err
	}
	identifier := censusOptionalStringArray(record["identifier"])
	vintage, hasVintage := censusNullableInteger(record["c_vintage"])
	var datasetPath any
	if path := censusDeriveDatasetPath(record, vintage, hasVintage); path != "" {
		datasetPath = path
	}
	var distributionURL any
	if access := censusDistributionURL(record); access != "" {
		distributionURL = access
	}

	return map[string]any{
		"title":           censusOptionalString(record["title"]),
		"description":     censusOptionalStringOrNil(record["description"]),
		"vintage":         censusNullableValue(vintage, hasVintage),
		"datasetPath":     datasetPath,
		"identifier":      identifier,
		"distributionUrl": distributionURL,
		"raw":             record,
	}, nil
}

func censusFilterDatasets(datasets []map[string]any, input map[string]any) ([]map[string]any, error) {
	search := strings.ToLower(providers.ProviderOptionalString(input, "search"))
	vintage, hasVintage, err := providers.ProviderOptionalInt(input, "vintage")
	if err != nil {
		return nil, err
	}
	filtered := make([]map[string]any, 0, len(datasets))
	for _, dataset := range datasets {
		if hasVintage {
			value, ok := dataset["vintage"].(int)
			if !ok || value != vintage {
				continue
			}
		}
		if search == "" {
			filtered = append(filtered, dataset)
			continue
		}
		title := strings.ToLower(censusOptionalString(dataset["title"]))
		description := strings.ToLower(censusOptionalString(dataset["description"]))
		path := strings.ToLower(censusOptionalString(dataset["datasetPath"]))
		if strings.Contains(title, search) || strings.Contains(description, search) || strings.Contains(path, search) {
			filtered = append(filtered, dataset)
		}
	}

	return filtered, nil
}

func censusDeriveDatasetPath(record map[string]any, vintage int, hasVintage bool) string {
	components := censusOptionalStringArray(record["c_dataset"])
	if hasVintage && len(components) > 0 {
		return strings.Join(append([]string{strconv.Itoa(vintage)}, components...), "/")
	}
	accessURL := censusDistributionURL(record)
	if accessURL == "" {
		return ""
	}
	parsed, err := url.Parse(accessURL)
	if err != nil {
		return ""
	}
	parts := make([]string, 0)
	for _, part := range strings.Split(parsed.Path, "/") {
		if part != "" {
			parts = append(parts, part)
		}
	}
	for index, part := range parts {
		if part == "data" {
			return strings.Join(parts[index+1:], "/")
		}
	}

	return ""
}

func censusDistributionURL(record map[string]any) string {
	distribution, _ := record["distribution"].([]any)
	for _, item := range distribution {
		entry, _ := item.(map[string]any)
		if access := censusOptionalString(entry["accessURL"]); access != "" {
			return access
		}
	}

	return ""
}

func censusVariables(value any) ([]any, error) {
	record, err := censusRecord(value, "Census variables object")
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(record))
	for name := range record {
		names = append(names, name)
	}
	sort.Strings(names)
	variables := make([]any, 0, len(names))
	for _, name := range names {
		variable, err := censusVariable(name, record[name])
		if err != nil {
			return nil, err
		}
		variables = append(variables, variable)
	}

	return variables, nil
}

func censusVariable(name string, value any) (map[string]any, error) {
	record, err := censusRecord(value, "Census variable "+name)
	if err != nil {
		return nil, err
	}
	limit, hasLimit := censusNullableInteger(record["limit"])
	predicateOnly, hasPredicateOnly := censusNullableBoolean(record["predicateOnly"])
	required, hasRequired := censusNullableBoolean(record["required"])

	return map[string]any{
		"name":          name,
		"label":         censusOptionalStringOrNil(record["label"]),
		"concept":       censusOptionalStringOrNil(record["concept"]),
		"predicateType": censusOptionalStringOrNil(record["predicateType"]),
		"group":         censusOptionalStringOrNil(record["group"]),
		"limit":         censusNullableValue(limit, hasLimit),
		"predicateOnly": censusNullableValue(predicateOnly, hasPredicateOnly),
		"required":      censusNullableValue(required, hasRequired),
		"attributes":    censusOptionalStringOrNil(record["attributes"]),
		"values":        censusOptionalRecord(record["values"]),
		"raw":           record,
	}, nil
}

func censusGroup(value any) (map[string]any, error) {
	record, err := censusRecord(value, "Census group")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"name":         censusOptionalString(record["name"]),
		"description":  censusOptionalStringOrNil(record["description"]),
		"variablesUrl": censusOptionalStringOrNil(record["variables"]),
		"raw":          record,
	}, nil
}

func censusQueryRows(payload any) (map[string]any, error) {
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Census query response was not an array.")
	}
	rows := make([][]any, 0, len(items))
	for index, item := range items {
		cells, ok := item.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Census query response row %d was not an array.", index)
		}
		normalized := make([]any, len(cells))
		for cellIndex, cell := range cells {
			normalized[cellIndex] = censusCell(cell)
		}
		rows = append(rows, normalized)
	}
	if len(rows) == 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Census Bureau query response was empty.")
	}
	columns := make([]string, len(rows[0]))
	for index, cell := range rows[0] {
		column, ok := cell.(string)
		if !ok || column == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Census Bureau query response column %d was empty.", index)
		}
		columns[index] = column
	}
	dataRows := make([]any, 0, len(rows)-1)
	for _, row := range rows[1:] {
		normalized := make(map[string]any, len(columns))
		for index, column := range columns {
			if index < len(row) {
				normalized[column] = row[index]
			} else {
				normalized[column] = nil
			}
		}
		dataRows = append(dataRows, normalized)
	}
	rawRows := make([]any, len(rows))
	for index, row := range rows {
		rawRows[index] = row
	}

	return map[string]any{"columns": columns, "rows": dataRows, "rawRows": rawRows, "rowCount": len(dataRows)}, nil
}

func censusCell(value any) any {
	switch cell := value.(type) {
	case nil:
		return nil
	case string:
		return cell
	case float64:
		return strconv.FormatFloat(cell, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(cell)
	default:
		return fmt.Sprint(cell)
	}
}

func censusRecord(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s was not an object.", label)
	}

	return record, nil
}

func censusArray(value any, label string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s was not an array.", label)
	}

	return items, nil
}

func censusRequiredString(value any, name string) (string, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}

	return text, nil
}

func censusStringArray(value any, name string) ([]string, error) {
	items, ok := censusSlice(value)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array.", name)
	}
	values := make([]string, 0, len(items))
	for index, item := range items {
		text, err := censusRequiredString(item, name+"["+strconv.Itoa(index)+"]")
		if err != nil {
			return nil, err
		}
		values = append(values, text)
	}

	return values, nil
}

func censusOptionalStringArray(value any) []string {
	items, ok := censusSlice(value)
	if !ok {
		return []string{}
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && text != "" {
			values = append(values, text)
		}
	}

	return values
}

func censusSlice(value any) ([]any, bool) {
	switch items := value.(type) {
	case []any:
		return items, true
	case []string:
		values := make([]any, len(items))
		for index, item := range items {
			values[index] = item
		}

		return values, true
	}

	return nil, false
}

func censusOptionalString(value any) string {
	text, _ := value.(string)

	return text
}

func censusOptionalStringOrNil(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func censusOptionalRecord(value any) any {
	if record, ok := value.(map[string]any); ok {
		return record
	}

	return nil
}

func censusNullableInteger(value any) (int, bool) {
	if value == nil || value == "" {
		return 0, false
	}
	switch number := value.(type) {
	case float64:
		if number == math.Trunc(number) {
			return int(number), true
		}
	case int:
		return number, true
	case json.Number:
		if parsed, err := number.Int64(); err == nil {
			return int(parsed), true
		}
	case string:
		if parsed, err := strconv.ParseFloat(strings.TrimSpace(number), 64); err == nil && parsed == math.Trunc(parsed) {
			return int(parsed), true
		}
	}

	return 0, false
}

func censusNullableBoolean(value any) (bool, bool) {
	switch boolean := value.(type) {
	case bool:
		return boolean, true
	case string:
		switch strings.ToLower(strings.TrimSpace(boolean)) {
		case "true":
			return true, true
		case "false":
			return false, true
		}
	}

	return false, false
}

func censusNullableValue(value any, present bool) any {
	if !present {
		return nil
	}

	return value
}

type censusBureauProxy struct{}

func NewCensusBureauProxy() *censusBureauProxy {
	return &censusBureauProxy{}
}

// Proxy forwards a caller request to the Census Data API with the API key as
// the key query parameter.
func (p *censusBureauProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Census Bureau")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	for name, values := range req.Query {
		for _, value := range values {
			query.Add(name, value)
		}
	}
	query.Set("key", apiKey)
	req.Query = query
	forwarded, err := json.Marshal(map[string]string{"baseUrl": censusBureauBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Census Bureau Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Headers: func(string) map[string]string {
			return map[string]string{"accept": "application/json"}
		},
	}

	response, err := forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return response, nil
}
