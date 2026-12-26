package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const kitBaseURL = "https://api.kit.com/v4"

// kitExecutor implements Kit v4 account, subscriber, form and tag actions.
type kitExecutor struct {
	client  *http.Client
	baseURL string
}

func NewKitExecutor() *kitExecutor {
	return &kitExecutor{client: http.DefaultClient, baseURL: kitBaseURL}
}

func (e *kitExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Kit", providers.APIKeyHeader("X-Kit-Api-Key", ""))
	if err != nil {
		return nil, err
	}

	var method, path string
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "kit.get_current_account":
		method, path = http.MethodGet, "/account"
	case "kit.list_subscribers":
		method, path = http.MethodGet, "/subscribers"
		if err := kitPagination(req.Input, query); err != nil {
			return nil, err
		}
		for _, field := range []string{"created_after", "created_before", "updated_after", "updated_before", "email_address", "sort_field", "sort_order", "status"} {
			if text := providers.ProviderOptionalString(req.Input, field); text != "" {
				query.Set(field, text)
			}
		}
		if includes, ok := req.Input["include"].([]any); ok {
			values := make([]string, 0, len(includes))
			for _, item := range includes {
				text, ok := item.(string)
				if !ok || text == "" {
					return nil, contract.Errorf(contract.ErrInvalidInput, "include must contain non-empty strings.")
				}
				values = append(values, text)
			}
			if len(values) > 0 {
				query.Set("include", strings.Join(values, ","))
			}
		}
	case "kit.get_subscriber", "kit.update_subscriber":
		id, err := kitRequiredID(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path = "/subscribers/" + strconv.Itoa(id)
		if req.ActionID == "kit.get_subscriber" {
			method = http.MethodGet
		} else {
			method = http.MethodPut
			email, err := providers.ProviderInputString(req.Input, "email_address")
			if err != nil {
				return nil, err
			}
			payload := map[string]any{"email_address": email}
			if _, exists := req.Input["first_name"]; exists {
				payload["first_name"] = req.Input["first_name"]
			}
			if fields, ok := req.Input["fields"].(map[string]any); ok {
				payload["fields"] = fields
			}
			body = payload
		}
	case "kit.create_subscriber":
		method, path = http.MethodPost, "/subscribers"
		email, err := providers.ProviderInputString(req.Input, "email_address")
		if err != nil {
			return nil, err
		}
		payload := map[string]any{"email_address": email}
		if _, exists := req.Input["first_name"]; exists {
			payload["first_name"] = req.Input["first_name"]
		}
		if state := providers.ProviderOptionalString(req.Input, "state"); state != "" {
			if !kitSubscriberState(state) {
				return nil, contract.Errorf(contract.ErrInvalidInput, "state is invalid.")
			}
			payload["state"] = state
		}
		if fields, ok := req.Input["fields"].(map[string]any); ok {
			payload["fields"] = fields
		}
		body = payload
	case "kit.list_forms":
		method, path = http.MethodGet, "/forms"
		if err := kitPagination(req.Input, query); err != nil {
			return nil, err
		}
		if status := providers.ProviderOptionalString(req.Input, "status"); status != "" {
			if status != "active" && status != "archived" && status != "trashed" && status != "all" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "status is invalid.")
			}
			query.Set("status", status)
		}
		if kind := providers.ProviderOptionalString(req.Input, "type"); kind != "" {
			if kind != "embed" && kind != "hosted" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "type must be embed or hosted.")
			}
			query.Set("type", kind)
		}
	case "kit.list_tags":
		method, path = http.MethodGet, "/tags"
		if err := kitPagination(req.Input, query); err != nil {
			return nil, err
		}
	case "kit.list_form_subscribers", "kit.list_tag_subscribers":
		method = http.MethodGet
		isForm := req.ActionID == "kit.list_form_subscribers"
		field := "tag_id"
		if isForm {
			field = "form_id"
		}
		id, err := kitRequiredID(req.Input, field)
		if err != nil {
			return nil, err
		}
		if isForm {
			path = "/forms/" + strconv.Itoa(id) + "/subscribers"
		} else {
			path = "/tags/" + strconv.Itoa(id) + "/subscribers"
		}
		if err := kitPagination(req.Input, query); err != nil {
			return nil, err
		}
		fields := []string{"created_after", "created_before", "status"}
		if isForm {
			fields = append(fields, "added_after", "added_before")
		} else {
			fields = append(fields, "tagged_after", "tagged_before")
		}
		for _, name := range fields {
			if text := providers.ProviderOptionalString(req.Input, name); text != "" {
				query.Set(name, text)
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "Accept": "application/json"}
	if body != nil {
		headers["Content-Type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, kitStatusError(raw, status, secret)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Kit response was not an object.")
	}
	if status < 200 || status >= 300 {
		return nil, kitStatusError(raw, status, secret)
	}

	switch req.ActionID {
	case "kit.get_current_account":
		return kitNormalizeAccount(object), nil
	case "kit.get_subscriber", "kit.create_subscriber", "kit.update_subscriber":
		subscriber, err := kitObject(object, "subscriber", "Kit subscriber response")
		if err != nil {
			return nil, err
		}
		return map[string]any{"subscriber": kitNormalizeSubscriber(subscriber)}, nil
	case "kit.list_forms":
		items, err := kitObjects(object, "forms", "Kit forms response")
		if err != nil {
			return nil, err
		}
		forms := make([]any, 0, len(items))
		for _, item := range items {
			forms = append(forms, item)
		}
		return map[string]any{"forms": forms, "pagination": kitNormalizePagination(object["pagination"])}, nil
	case "kit.list_tags":
		items, err := kitObjects(object, "tags", "Kit tags response")
		if err != nil {
			return nil, err
		}
		tags := make([]any, 0, len(items))
		for _, item := range items {
			tags = append(tags, item)
		}
		return map[string]any{"tags": tags, "pagination": kitNormalizePagination(object["pagination"])}, nil
	default:
		items, err := kitObjects(object, "subscribers", "Kit subscribers response")
		if err != nil {
			return nil, err
		}
		subscribers := make([]any, 0, len(items))
		for _, item := range items {
			subscribers = append(subscribers, kitNormalizeSubscriber(item))
		}
		return map[string]any{"subscribers": subscribers, "pagination": kitNormalizePagination(object["pagination"])}, nil
	}
}

func kitRequiredID(input map[string]any, name string) (int, error) {
	id, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok || id < 1 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return id, nil
}

func kitSubscriberState(state string) bool {
	switch state {
	case "active", "inactive", "bounced", "complained", "cancelled", "all":
		return true
	default:
		return false
	}
}

func kitPagination(input map[string]any, query url.Values) error {
	if after := providers.ProviderOptionalString(input, "after"); after != "" {
		query.Set("after", after)
	}
	if before := providers.ProviderOptionalString(input, "before"); before != "" {
		query.Set("before", before)
	}
	if perPage, ok, err := providers.ProviderOptionalInt(input, "per_page"); err != nil {
		return err
	} else if ok {
		if perPage < 1 || perPage > 1000 {
			return contract.Errorf(contract.ErrInvalidInput, "per_page must be between 1 and 1000.")
		}
		query.Set("per_page", strconv.Itoa(perPage))
	}
	switch typed := input["include_total_count"].(type) {
	case nil:
	case bool:
		query.Set("include_total_count", strconv.FormatBool(typed))
	default:
		return contract.Errorf(contract.ErrInvalidInput, "include_total_count must be a boolean.")
	}

	return nil
}

func kitObject(object map[string]any, key, label string) (map[string]any, error) {
	record, ok := object[key].(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, label+" is not an object.")
	}

	return record, nil
}

func kitObjects(object map[string]any, key, label string) ([]map[string]any, error) {
	items, ok := object[key].([]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, label+" is not an array.")
	}
	result := make([]map[string]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, label+" item is not an object.")
		}
		result = append(result, record)
	}

	return result, nil
}

func kitNormalizePagination(value any) map[string]any {
	record, _ := value.(map[string]any)
	if record == nil {
		record = map[string]any{}
	}
	return map[string]any{
		"has_previous_page": record["has_previous_page"],
		"has_next_page":     record["has_next_page"],
		"start_cursor":      record["start_cursor"],
		"end_cursor":        record["end_cursor"],
		"per_page":          record["per_page"],
		"total_count":       record["total_count"],
	}
}

func kitNormalizeSubscriber(record map[string]any) map[string]any {
	out := make(map[string]any, len(record))
	for k, v := range record {
		out[k] = v
	}
	if out["fields"] == nil {
		out["fields"] = map[string]any{}
	}
	return out
}

func kitNormalizeAccount(object map[string]any) map[string]any {
	account, _ := object["account"].(map[string]any)
	if account == nil {
		account = map[string]any{}
	}
	user, _ := object["user"].(map[string]any)
	if user == nil {
		user = map[string]any{}
	}
	timezone, _ := account["timezone"].(map[string]any)
	if timezone == nil {
		timezone = map[string]any{}
	}
	sending, _ := account["sending_addresses"].([]any)
	if sending == nil {
		sending = []any{}
	}
	return map[string]any{
		"user": map[string]any{"id": user["id"], "email": user["email"]},
		"account": map[string]any{
			"id":                    account["id"],
			"name":                  account["name"],
			"plan_type":             account["plan_type"],
			"primary_email_address": account["primary_email_address"],
			"created_at":            account["created_at"],
			"timezone":              timezone,
			"sending_addresses":     sending,
		},
	}
}

func kitStatusError(raw []byte, status int, secret string) error {
	message := ""
	if value, err := providers.ProviderJSONValue(raw); err == nil {
		if object, ok := value.(map[string]any); ok {
			if errors, ok := object["errors"].([]any); ok {
				parts := make([]string, 0, len(errors))
				for _, item := range errors {
					if text, ok := item.(string); ok {
						parts = append(parts, text)
					}
				}
				message = strings.Join(parts, "; ")
			}
			if message == "" {
				for _, field := range []string{"error", "message"} {
					if text, _ := object[field].(string); strings.TrimSpace(text) != "" {
						message = text
						break
					}
				}
			}
		} else if text, ok := value.(string); ok {
			message = text
		}
	}
	if message == "" {
		message = "Kit request failed with HTTP " + strconv.Itoa(status)
	}

	return providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
}
