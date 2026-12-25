package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const brightDataBaseURL = "https://api.brightdata.com"

type brightDataExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBrightDataExecutor() *brightDataExecutor {
	return &brightDataExecutor{client: http.DefaultClient, baseURL: brightDataBaseURL}
}

func (e *brightDataExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "bright_data.get_account_status", "bright_data.list_datasets", "bright_data.get_dataset_metadata",
		"bright_data.list_dataset_views", "bright_data.get_snapshot_metadata", "bright_data.get_snapshot_parts":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Bright Data", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "bright_data.get_account_status":
		return e.getAccountStatus(ctx, auth)
	case "bright_data.list_datasets":
		return e.listDatasets(ctx, auth)
	case "bright_data.get_dataset_metadata":
		return e.getDatasetMetadata(ctx, req.Input, auth)
	case "bright_data.list_dataset_views":
		return e.listDatasetViews(ctx, auth)
	case "bright_data.get_snapshot_metadata":
		return e.getSnapshotMetadata(ctx, req.Input, auth)
	default:
		return e.getSnapshotParts(ctx, req.Input, auth)
	}
}

func (e *brightDataExecutor) getAccountStatus(ctx context.Context, auth providers.APIKeyAuth) (any, error) {
	payload, err := e.request(ctx, auth, "/status", nil, false)
	if err != nil {
		return nil, err
	}
	record, err := brightDataObject(payload, "Bright Data account status response")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"status":          brightDataString(record["status"]),
		"customer":        brightDataString(record["customer"]),
		"canMakeRequests": record["can_make_requests"] == true,
		"authFailReason":  brightDataNullableString(record["auth_fail_reason"]),
		"ip":              brightDataNullableString(record["ip"]),
		"raw":             record,
	}, nil
}

func (e *brightDataExecutor) listDatasets(ctx context.Context, auth providers.APIKeyAuth) (any, error) {
	payload, err := e.request(ctx, auth, "/datasets/list", nil, false)
	if err != nil {
		return nil, err
	}
	datasets, err := brightDataArray(payload, "Bright Data dataset list response")
	if err != nil {
		return nil, err
	}
	normalized := make([]map[string]any, 0, len(datasets))
	for _, dataset := range datasets {
		normalized = append(normalized, map[string]any{
			"id":   brightDataString(dataset["id"]),
			"name": brightDataString(dataset["name"]),
			"size": brightDataInteger(dataset["size"]),
		})
	}

	return map[string]any{"datasets": normalized, "raw": datasets}, nil
}

func (e *brightDataExecutor) getDatasetMetadata(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	datasetID, err := providers.ProviderInputString(input, "datasetId")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, "/datasets/"+url.PathEscape(datasetID)+"/metadata", nil, true)
	if err != nil {
		return nil, err
	}
	record, err := brightDataObject(payload, "Bright Data dataset metadata response")
	if err != nil {
		return nil, err
	}
	fields, ok := record["fields"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "fields is required in Bright Data response")
	}

	return map[string]any{
		"id":     brightDataString(record["id"]),
		"fields": fields,
		"raw":    record,
	}, nil
}

func (e *brightDataExecutor) listDatasetViews(ctx context.Context, auth providers.APIKeyAuth) (any, error) {
	payload, err := e.request(ctx, auth, "/datasets/views", nil, false)
	if err != nil {
		return nil, err
	}
	views, err := brightDataArray(payload, "Bright Data dataset views response")
	if err != nil {
		return nil, err
	}

	return map[string]any{"views": views, "raw": views}, nil
}

func (e *brightDataExecutor) getSnapshotMetadata(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	snapshotID, err := providers.ProviderInputString(input, "snapshotId")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, "/datasets/snapshots/"+url.PathEscape(snapshotID), nil, true)
	if err != nil {
		return nil, err
	}
	snapshot, err := brightDataObject(payload, "Bright Data snapshot metadata response")
	if err != nil {
		return nil, err
	}

	return map[string]any{"snapshot": snapshot, "raw": snapshot}, nil
}

func (e *brightDataExecutor) getSnapshotParts(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	snapshotID, err := providers.ProviderInputString(input, "snapshotId")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	if value := providers.ProviderOptionalString(input, "format"); value != "" {
		query.Set("format", value)
	}
	if value, ok := input["compress"].(bool); ok {
		query.Set("compress", strconv.FormatBool(value))
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "batchSize"); err != nil {
		return nil, err
	} else if ok {
		query.Set("batch_size", strconv.Itoa(value))
	}

	payload, err := e.request(ctx, auth, "/datasets/snapshots/"+url.PathEscape(snapshotID)+"/parts", query, true)
	if err != nil {
		return nil, err
	}
	record, err := brightDataObject(payload, "Bright Data snapshot parts response")
	if err != nil {
		return nil, err
	}
	parts, ok := record["parts"].(float64)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "parts must be a finite number in Bright Data response")
	}

	return map[string]any{"parts": parts, "raw": record}, nil
}

func (e *brightDataExecutor) request(ctx context.Context, auth providers.APIKeyAuth, path string, query url.Values, notFoundAsInvalidInput bool) (any, error) {
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
			"accept":        "application/json",
			"user-agent":    providers.ProviderUserAgent,
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}

	payload := brightDataPayload(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(brightDataError(status, payload, notFoundAsInvalidInput), auth.HeaderValue)
	}

	return payload, nil
}

func brightDataPayload(raw []byte) any {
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

func brightDataError(status int, payload any, notFoundAsInvalidInput bool) error {
	message := brightDataErrorMessage(payload)
	if message == "" {
		message = http.StatusText(status)
	}
	if message == "" {
		message = "Bright Data request failed"
	}

	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	case status == http.StatusBadRequest || status == http.StatusUnprocessableEntity ||
		(notFoundAsInvalidInput && status == http.StatusNotFound):
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func brightDataErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, name := range []string{"error", "message", "detail", "title"} {
		if value, ok := record[name].(string); ok && value != "" {
			return value
		}
	}

	return ""
}

func brightDataObject(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be a JSON object", label)
	}

	return record, nil
}

func brightDataArray(value any, label string) ([]map[string]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be a JSON array", label)
	}
	records := make([]map[string]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be a JSON array", label)
		}
		records = append(records, record)
	}

	return records, nil
}

func brightDataString(value any) string {
	text, _ := value.(string)

	return text
}

func brightDataNullableString(value any) any {
	if text, ok := value.(string); ok && text != "" {
		return text
	}

	return nil
}

func brightDataInteger(value any) int64 {
	if number, ok := value.(float64); ok && number == float64(int64(number)) {
		return int64(number)
	}

	return 0
}
