package marketing

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const mailchimpAPIBaseURL = "https://us1.api.mailchimp.com/3.0"

type MailchimpRoute struct {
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

var mailchimpRequiredFields = map[string][]string{
	"mailchimp.archive_member":            []string{"list_id"},
	"mailchimp.delete_member_permanently": []string{"list_id"},
	"mailchimp.get_list":                  []string{"list_id"},
	"mailchimp.get_member":                []string{"list_id"},
	"mailchimp.list_lists":                nil,
	"mailchimp.list_member_tags":          []string{"list_id"},
	"mailchimp.list_members":              []string{"list_id"},
	"mailchimp.list_merge_fields":         []string{"list_id"},
	"mailchimp.update_member":             []string{"list_id"},
	"mailchimp.update_member_tags":        []string{"list_id", "tags"},
	"mailchimp.upsert_member":             []string{"list_id", "email_address"},
}

var mailchimpRoutes = map[string]MailchimpRoute{
	"mailchimp.archive_member": {
		Method: "DELETE",
		Path:   "/lists/{list_id}/members/{memberHash}",
		PathMap: map[string]string{
			"{list_id}": "list_id",
		},
	},
	"mailchimp.delete_member_permanently": {
		Method: "POST",
		Path:   "/lists/{list_id}/members/{memberHash}/actions/delete-permanent",
		PathMap: map[string]string{
			"{list_id}": "list_id",
		},
	},
	"mailchimp.get_list": {
		Method: "GET",
		Path:   "/lists/{list_id}",
		PathMap: map[string]string{
			"{list_id}": "list_id",
		},
	},
	"mailchimp.get_member": {
		Method: "GET",
		Path:   "/lists/{list_id}/members/{memberHash}",
		PathMap: map[string]string{
			"{list_id}": "list_id",
		},
	},
	"mailchimp.list_lists": {
		Method: "GET",
		Path:   "/lists",
		Query:  []string{"count", "offset"},
	},
	"mailchimp.list_member_tags": {
		Method: "GET",
		Path:   "/lists/{list_id}/members/{memberHash}/tags",
		PathMap: map[string]string{
			"{list_id}": "list_id",
		},
	},
	"mailchimp.list_members": {
		Method: "GET",
		Path:   "/lists/{list_id}/members",
		PathMap: map[string]string{
			"{list_id}": "list_id",
		},
		Query: []string{"count", "offset", "status"},
	},
	"mailchimp.list_merge_fields": {
		Method: "GET",
		Path:   "/lists/{list_id}/merge-fields",
		PathMap: map[string]string{
			"{list_id}": "list_id",
		},
		Query: []string{"count", "offset"},
	},
	"mailchimp.update_member": {
		Method: "PATCH",
		Path:   "/lists/{list_id}/members/{memberHash}",
		PathMap: map[string]string{
			"{list_id}": "list_id",
		},
		Query: []string{"skip_merge_validation"},
		Body:  []string{"status", "merge_fields", "vip", "language", "email_type"},
	},
	"mailchimp.update_member_tags": {
		Method: "POST",
		Path:   "/lists/{list_id}/members/{memberHash}/tags",
		PathMap: map[string]string{
			"{list_id}": "list_id",
		},
		Body: []string{"tags"},
	},
	"mailchimp.upsert_member": {
		Method: "PUT",
		Path:   "/lists/{list_id}/members/{memberHash}",
		PathMap: map[string]string{
			"{list_id}": "list_id",
		},
		Query: []string{"skip_merge_validation"},
		Body:  []string{"email_address", "status_if_new", "status", "merge_fields", "vip", "language", "email_type"},
	},
}

type MailchimpExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMailchimpExecutor() *MailchimpExecutor {
	return &MailchimpExecutor{client: http.DefaultClient, baseURL: mailchimpAPIBaseURL}
}

func (e *MailchimpExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := mailchimpRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "Mailchimp")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range mailchimpRequiredFields[req.ActionID] {
		if err := mailchimpRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := mailchimpRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path
	if strings.Contains(path, "{memberHash}") {
		hash := strings.TrimSpace(providers.ProviderStringValue(input["subscriber_hash"]))
		if hash == "" {
			email := strings.ToLower(strings.TrimSpace(providers.ProviderStringValue(input["email_address"])))
			if email == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "subscriber_hash or email_address is required.")
			}
			digest := md5.Sum([]byte(email))
			hash = hex.EncodeToString(digest[:])
		}
		path = strings.ReplaceAll(path, "{memberHash}", url.QueryEscape(hash))
	}

	for _, key := range route.PathKeys {
		value, err := mailchimpPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := mailchimpPathValue(input, key)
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

	target := strings.TrimRight(mailchimpBaseURL(oauthValues, e.baseURL), "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}

	body, err := mailchimpBuildBody(input, route, secret)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(mailchimpStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Mailchimp"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Mailchimp"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func mailchimpBuildBody(input map[string]any, route MailchimpRoute, secret string) (any, error) {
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

func mailchimpRequireField(input map[string]any, name string) error {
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

func mailchimpPathValue(input map[string]any, name string) (string, error) {
	if err := mailchimpRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func mailchimpStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func mailchimpBaseURL(values map[string]string, fallback string) string {
	if fallback != mailchimpAPIBaseURL {
		return fallback
	}
	dc := strings.TrimSpace(values["dataCenter"])
	if dc == "" {
		dc = strings.TrimSpace(values["dc"])
	}
	if dc == "" {
		dc = "us1"
	}
	return "https://" + dc + ".api.mailchimp.com/3.0"
}
