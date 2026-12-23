package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const cincopaBaseURL = "https://api.cincopa.com/v2"

type cincopaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCincopaExecutor() *cincopaExecutor {
	return &cincopaExecutor{client: http.DefaultClient, baseURL: cincopaBaseURL}
}

func (e *cincopaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Cincopa", providers.APIKeyQuery("api_token"))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "cincopa.list_galleries":
		query, err := cincopaListQuery(req.Input, "search", "page", "itemsPerPage", "filterTags")
		if err != nil {
			return nil, err
		}
		body, err := e.request(ctx, auth, secret, "/gallery.list.json", query)
		if err != nil {
			return nil, err
		}
		workspace, err := cincopaStringValue(body["workspace"], "workspace")
		if err != nil {
			return nil, err
		}
		galleries, err := cincopaArrayRecords(body["galleries"], "galleries", "gallery row")
		if err != nil {
			return nil, err
		}
		tagCloud, err := cincopaTagCloud(body["tag_cloud"])
		if err != nil {
			return nil, err
		}
		pagination, err := cincopaPagination(body["items_data"], "page_count")
		if err != nil {
			return nil, err
		}
		return map[string]any{"workspace": workspace, "galleries": galleries, "tagCloud": tagCloud, "pagination": pagination}, nil
	case "cincopa.list_gallery_items":
		fid, err := providers.ProviderInputString(req.Input, "fid")
		if err != nil {
			return nil, err
		}
		query, err := cincopaListQuery(req.Input, "details", "page", "itemsPerPage")
		if err != nil {
			return nil, err
		}
		query.Set("fid", fid)
		body, err := e.request(ctx, auth, secret, "/gallery.get_items.json", query)
		if err != nil {
			return nil, err
		}
		folder, err := cincopaRequiredRecord(body["folder"], "folder")
		if err != nil {
			return nil, err
		}
		output := map[string]any{}
		for _, field := range []string{"fid", "upload_url", "claimed", "spfid"} {
			value, err := cincopaRequiredString(body[field], field)
			if err != nil {
				return nil, err
			}
			output[cincopaCamel(field)] = value
		}
		items, err := cincopaArrayRecords(folder["items"], "folder.items", "gallery item row")
		if err != nil {
			return nil, err
		}
		pagination, err := cincopaPagination(folder["items_data"], "pages_count")
		if err != nil {
			return nil, err
		}
		output["items"] = items
		output["pagination"] = pagination
		return output, nil
	case "cincopa.list_assets":
		query, err := cincopaListQuery(req.Input, "search", "types", "rid", "referenceId", "tag", "details", "page", "itemsPerPage")
		if err != nil {
			return nil, err
		}
		body, err := e.request(ctx, auth, secret, "/asset.list.json", query)
		if err != nil {
			return nil, err
		}
		items, err := cincopaArrayRecords(body["items"], "items", "asset row")
		if err != nil {
			return nil, err
		}
		pagination, err := cincopaPagination(body["items_data"], "pages_count")
		if err != nil {
			return nil, err
		}
		return map[string]any{"items": items, "pagination": pagination}, nil
	case "cincopa.list_asset_tags":
		body, err := e.request(ctx, auth, secret, "/asset.get_tags.json", nil)
		if err != nil {
			return nil, err
		}
		tagCloud, err := cincopaTagCloud(body["tag_cloud"])
		if err != nil {
			return nil, err
		}
		return map[string]any{"tagCloud": tagCloud}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *cincopaExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, path string, query url.Values) (map[string]any, error) {
	if query == nil {
		query = url.Values{}
	}
	query.Set("api_token", auth.QueryValue)
	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	body, _ := payload.(map[string]any)
	if status < 200 || status >= 300 {
		message := ""
		if body != nil {
			message = cincopaFirstString(body["message"], body["error"])
		}
		if message == "" {
			message = "Cincopa request failed with status " + http.StatusText(status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if body == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Cincopa returned a non-object JSON response.")
	}

	return body, nil
}

// cincopaListQuery maps camelCase action inputs onto Cincopa's query names.
func cincopaListQuery(input map[string]any, fields ...string) (url.Values, error) {
	query := url.Values{}
	for _, field := range fields {
		switch field {
		case "page", "itemsPerPage":
			value, ok, err := providers.ProviderOptionalInt(input, field)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
			if value <= 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
			}
			query.Set(cincopaWireName(field), strconv.Itoa(value))
		case "filterTags", "types", "details":
			joined, err := cincopaJoinStringArray(input, field)
			if err != nil {
				return nil, err
			}
			if joined != "" {
				query.Set(cincopaWireName(field), joined)
			}
		default:
			if value := providers.ProviderOptionalString(input, field); value != "" {
				query.Set(cincopaWireName(field), value)
			}
		}
	}

	return query, nil
}

func cincopaWireName(field string) string {
	switch field {
	case "itemsPerPage":
		return "items_per_page"
	case "filterTags":
		return "filter_tags"
	case "types":
		return "type"
	case "referenceId":
		return "reference_id"
	default:
		return field
	}
}

func cincopaJoinStringArray(input map[string]any, name string) (string, error) {
	value, ok := input[name]
	if !ok || value == nil {
		return "", nil
	}
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array.", name)
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s values must be non-empty strings.", name)
		}
		parts = append(parts, strings.TrimSpace(text))
	}

	return strings.Join(parts, ","), nil
}

func cincopaRequiredRecord(value any, field string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Cincopa returned invalid %s.", field)
	}

	return record, nil
}

func cincopaRequiredString(value any, field string) (string, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Cincopa returned invalid %s.", field)
	}

	return strings.TrimSpace(text), nil
}

func cincopaStringValue(value any, field string) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "Cincopa returned invalid %s.", field)
	}

	return text, nil
}

func cincopaArrayRecords(value any, field, itemName string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Cincopa returned invalid %s.", field)
	}
	output := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Cincopa returned invalid %s.", itemName)
		}
		output = append(output, record)
	}

	return output, nil
}

func cincopaTagCloud(value any) (map[string]any, error) {
	record, err := cincopaRequiredRecord(value, "tag_cloud")
	if err != nil {
		return nil, err
	}
	output := make(map[string]any, len(record))
	for name, child := range record {
		count, ok := cincopaInteger(child)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Cincopa returned invalid tag_cloud.%s.", name)
		}
		output[name] = count
	}

	return output, nil
}

func cincopaPagination(value any, pageCountField string) (map[string]any, error) {
	record, err := cincopaRequiredRecord(value, "pagination")
	if err != nil {
		return nil, err
	}
	output := map[string]any{}
	for _, field := range []string{"page", "items_per_page", "items_count", pageCountField} {
		count, ok := cincopaInteger(record[field])
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Cincopa returned invalid %s.", field)
		}
		switch field {
		case "items_per_page":
			output["itemsPerPage"] = count
		case "items_count":
			output["itemsCount"] = count
		case "page_count", "pages_count":
			output["pageCount"] = count
		default:
			output[field] = count
		}
	}

	return output, nil
}

func cincopaInteger(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		if typed != float64(int(typed)) {
			return 0, false
		}
		return int(typed), true
	case int:
		return typed, true
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(typed))
		if err != nil {
			return 0, false
		}
		return parsed, true
	default:
		return 0, false
	}
}

func cincopaFirstString(values ...any) string {
	for _, value := range values {
		if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}

func cincopaCamel(field string) string {
	parts := strings.Split(field, "_")
	for index := 1; index < len(parts); index++ {
		parts[index] = strings.ToUpper(parts[index][:1]) + parts[index][1:]
	}

	return strings.Join(parts, "")
}
