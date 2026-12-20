package services

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
)

// openfdaDrugDatasets is the set of drug datasets the openFDA drug endpoints expose.
var openfdaDrugDatasets = map[string]bool{
	"event":       true,
	"label":       true,
	"ndc":         true,
	"enforcement": true,
	"orangebook":  true,
	"drugsfda":    true,
	"shortages":   true,
}

// openfdaExecutor implements the openFDA drug dataset actions.
type openfdaExecutor struct {
	client  *http.Client
	baseURL string
}

func newOpenfdaExecutor() *openfdaExecutor {
	return &openfdaExecutor{client: http.DefaultClient, baseURL: "https://api.fda.gov"}
}

func (e *openfdaExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "openfda.search_drug_records":
		return e.searchDrugRecords(ctx, req)
	case "openfda.count_drug_values":
		return e.countDrugValues(ctx, req)
	default:
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *openfdaExecutor) searchDrugRecords(ctx context.Context, req ExecuteRequest) (any, error) {
	dataset, err := openfdaDataset(req.Input)
	if err != nil {
		return nil, err
	}
	search, err := openfdaOptionalNonEmptyString(req.Input, "search")
	if err != nil {
		return nil, err
	}
	sortValue, err := openfdaOptionalNonEmptyString(req.Input, "sort")
	if err != nil {
		return nil, err
	}
	limit, limitSet, err := openfdaLimit(req.Input)
	if err != nil {
		return nil, err
	}
	skip, skipSet, err := openfdaSkip(req.Input)
	if err != nil {
		return nil, err
	}
	windowLimit, windowSkip := 1, 0
	if limitSet {
		windowLimit = limit
	}
	if skipSet {
		windowSkip = skip
	}
	if windowSkip+windowLimit > 26000 {
		return nil, runtimeErr(ErrInvalidInput, "skip and limit must address at most the first 26,000 matching records.")
	}

	params := url.Values{}
	if search != "" {
		params.Set("search", search)
	}
	if sortValue != "" {
		params.Set("sort", sortValue)
	}
	if limitSet {
		params.Set("limit", fmt.Sprint(limit))
	}
	if skipSet {
		params.Set("skip", fmt.Sprint(skip))
	}

	payload, err := e.request(ctx, req.Credentials, dataset, params)
	if err != nil {
		return nil, err
	}
	records, err := openfdaObjectArray(payload["results"], "results")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"meta":    openfdaMeta(payload["meta"]),
		"records": records,
	}, nil
}

func (e *openfdaExecutor) countDrugValues(ctx context.Context, req ExecuteRequest) (any, error) {
	dataset, err := openfdaDataset(req.Input)
	if err != nil {
		return nil, err
	}
	field, err := providerInputString(req.Input, "field")
	if err != nil {
		return nil, err
	}
	search, err := openfdaOptionalNonEmptyString(req.Input, "search")
	if err != nil {
		return nil, err
	}
	limit, limitSet, err := openfdaLimit(req.Input)
	if err != nil {
		return nil, err
	}

	params := url.Values{"count": {field}}
	if search != "" {
		params.Set("search", search)
	}
	if limitSet {
		params.Set("limit", fmt.Sprint(limit))
	}

	payload, err := e.request(ctx, req.Credentials, dataset, params)
	if err != nil {
		return nil, err
	}
	results, err := openfdaObjectArray(payload["results"], "results")
	if err != nil {
		return nil, err
	}
	counts := make([]any, 0, len(results))
	for _, item := range results {
		record := item.(map[string]any)
		term, ok := record["term"].(string)
		if !ok {
			return nil, runtimeErr(ErrProviderRequest, "openFDA results[].term must be a string.")
		}
		count, ok := openfdaInteger(record["count"])
		if !ok {
			return nil, runtimeErr(ErrProviderRequest, "openFDA results[].count must be an integer.")
		}
		counts = append(counts, map[string]any{"term": term, "count": count})
	}

	return map[string]any{
		"meta":   openfdaMeta(payload["meta"]),
		"counts": counts,
	}, nil
}

func (e *openfdaExecutor) request(ctx context.Context, credentials, dataset string, params url.Values) (map[string]any, error) {
	apiKey, err := openfdaAPIKey(credentials)
	if err != nil {
		return nil, err
	}
	if apiKey != "" {
		params.Set("api_key", apiKey)
	}

	target := e.baseURL + "/drug/" + url.PathEscape(dataset) + ".json"
	if encoded := params.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := doProviderCall(ctx, e.client, providerCall{Method: http.MethodGet, URL: target})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		message := openfdaErrorMessage(raw)
		if message == "" {
			message = fmt.Sprintf("openFDA request failed with status %d.", status)
		}

		return nil, openfdaStatusError(status, message)
	}

	return providerJSONObject(raw, "openFDA")
}

func openfdaDataset(input map[string]any) (string, error) {
	dataset, err := providerInputString(input, "dataset")
	if err != nil {
		return "", err
	}
	if !openfdaDrugDatasets[dataset] {
		return "", runtimeErr(ErrInvalidInput, "dataset must be one of event, label, ndc, enforcement, orangebook, drugsfda, shortages.")
	}

	return dataset, nil
}

func openfdaOptionalNonEmptyString(input map[string]any, name string) (string, error) {
	value, exists := input[name]
	if !exists || value == nil {
		return "", nil
	}
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", runtimeErr(ErrInvalidInput, "%s must be a non-empty string.", name)
	}

	return text, nil
}

func openfdaLimit(input map[string]any) (int, bool, error) {
	limit, ok, err := providerOptionalInt(input, "limit")
	if err != nil {
		return 0, false, err
	}
	if ok && (limit < 1 || limit > 99) {
		return 0, false, runtimeErr(ErrInvalidInput, "limit must be between 1 and 99.")
	}

	return limit, ok, nil
}

func openfdaSkip(input map[string]any) (int, bool, error) {
	skip, ok, err := providerOptionalInt(input, "skip")
	if err != nil {
		return 0, false, err
	}
	if ok && (skip < 0 || skip > 25999) {
		return 0, false, runtimeErr(ErrInvalidInput, "skip must be between 0 and 25999.")
	}

	return skip, ok, nil
}

func openfdaAPIKey(credentials string) (string, error) {
	if strings.TrimSpace(credentials) == "" {
		return "", nil
	}
	var payload struct {
		APIKey string `json:"apiKey"`
	}
	if err := json.Unmarshal([]byte(credentials), &payload); err != nil {
		return "", runtimeErr(ErrCredentialInvalid, "The openFDA Connection credential must be JSON with an apiKey.")
	}

	return strings.TrimSpace(payload.APIKey), nil
}

func openfdaStatusError(status int, message string) error {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return providerStatusError(http.StatusBadGateway, message)
	case http.StatusBadRequest, http.StatusNotFound:
		return providerStatusError(http.StatusBadRequest, message)
	default:
		return providerStatusError(status, message)
	}
}

func openfdaErrorMessage(raw []byte) string {
	value, err := providerJSONValue(raw)
	if err != nil {
		return ""
	}
	payload, _ := value.(map[string]any)
	if payload == nil {
		return ""
	}
	if failure, _ := payload["error"].(map[string]any); failure != nil {
		if message, _ := failure["message"].(string); message != "" {
			return message
		}
	}
	message, _ := payload["message"].(string)

	return message
}

func openfdaMeta(value any) map[string]any {
	meta, _ := value.(map[string]any)
	if meta == nil {
		meta = map[string]any{}
	}
	paging, _ := meta["results"].(map[string]any)

	return map[string]any{
		"disclaimer":  openfdaStringOrNil(meta["disclaimer"]),
		"terms":       openfdaStringOrNil(meta["terms"]),
		"license":     openfdaStringOrNil(meta["license"]),
		"lastUpdated": openfdaStringOrNil(meta["last_updated"]),
		"skip":        openfdaIntegerOrNil(paging["skip"]),
		"limit":       openfdaIntegerOrNil(paging["limit"]),
		"total":       openfdaIntegerOrNil(paging["total"]),
		"raw":         meta,
	}
}

func openfdaObjectArray(value any, field string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "openFDA %s must be an array.", field)
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, runtimeErr(ErrProviderRequest, "openFDA %s must contain objects.", field)
		}
		out = append(out, record)
	}

	return out, nil
}

func openfdaStringOrNil(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func openfdaIntegerOrNil(value any) any {
	if number, ok := openfdaInteger(value); ok {
		return number
	}

	return nil
}

func openfdaInteger(value any) (int, bool) {
	number, ok := value.(float64)
	if !ok || number != math.Trunc(number) {
		return 0, false
	}

	return int(number), true
}
