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

const (
	omnisendDefaultBaseURL = "https://api.omnisend.com/api"
	omnisendAPIVersion     = "2026-03-15"
)

type omnisendExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOmnisendExecutor() *omnisendExecutor {
	return &omnisendExecutor{client: http.DefaultClient}
}

var omnisendContactBodyKeys = []string{
	"address", "birthdate", "city", "country", "countryCode", "createdAt", "customProperties",
	"firstName", "gender", "identifiers", "lastName", "postalCode", "state", "tags",
}

var omnisendDirections = map[string]bool{"asc": true, "desc": true}

func (e *omnisendExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Omnisend", providers.APIKeyHeader("authorization", "Omnisend-API-Key "))
	if err != nil {
		return nil, err
	}
	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = omnisendDefaultBaseURL
	}
	input := req.Input
	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body any

	switch req.ActionID {
	case "omnisend.list_contacts":
		path = "/contacts"
		if err := omnisendCursorQuery(input, query); err != nil {
			return nil, err
		}
		if err := omnisendListContactsQuery(input, query); err != nil {
			return nil, err
		}
	case "omnisend.get_contact":
		id, err := providers.ProviderInputString(input, "contactID")
		if err != nil {
			return nil, err
		}
		path = "/contacts/" + providers.JSEncode(id)
	case "omnisend.upsert_contact":
		if !omnisendHasArray(input, "identifiers") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "identifiers must be a non-empty array.")
		}
		method, path = http.MethodPost, "/contacts"
		body = omnisendPick(input)
	case "omnisend.update_contact_by_id":
		id, err := providers.ProviderInputString(input, "contactID")
		if err != nil {
			return nil, err
		}
		if err := omnisendRequireContactField(input); err != nil {
			return nil, err
		}
		method, path = http.MethodPatch, "/contacts/"+providers.JSEncode(id)
		body = omnisendPick(input)
	case "omnisend.update_contact_by_email":
		email, err := providers.ProviderInputString(input, "email")
		if err != nil {
			return nil, err
		}
		if err := omnisendRequireContactField(input); err != nil {
			return nil, err
		}
		method, path = http.MethodPatch, "/contacts"
		query.Set("email", email)
		body = omnisendPick(input)
	case "omnisend.add_tags", "omnisend.remove_tags":
		if !omnisendHasArray(input, "contactIDs") || !omnisendHasArray(input, "tags") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "contactIDs and tags must be non-empty arrays.")
		}
		method, path = http.MethodPost, "/contacts/tags"
		if req.ActionID == "omnisend.remove_tags" {
			method = http.MethodDelete
		}
		body = map[string]any{"contactIDs": input["contactIDs"], "tags": input["tags"]}
	case "omnisend.list_segments":
		path = "/segments"
		if err := omnisendCursorQuery(input, query); err != nil {
			return nil, err
		}
		if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil || ok && (limit < 1 || limit > 50) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 50.")
		} else if ok {
			query.Set("limit", strconv.Itoa(limit))
		}
		for _, key := range []string{"sort", "direction"} {
			if value := providers.ProviderOptionalString(input, key); value != "" {
				if key == "direction" && !omnisendDirections[value] {
					return nil, contract.Errorf(contract.ErrInvalidInput, "direction must be asc or desc.")
				}
				query.Set(key, value)
			}
		}
	case "omnisend.get_segment":
		id, err := providers.ProviderInputString(input, "segmentID")
		if err != nil {
			return nil, err
		}
		path = "/segments/" + providers.JSEncode(id)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"authorization":    auth.HeaderValue,
		"omnisend-version": omnisendAPIVersion,
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		object, _ := value.(map[string]any)
		message := omnisendErrorMessage(object)
		if message == "" {
			message = "Omnisend request failed."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if req.ActionID == "omnisend.add_tags" || req.ActionID == "omnisend.remove_tags" {
		return map[string]any{"success": true}, nil
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Omnisend returned a non-object JSON payload."), secret)
	}
	return object, nil
}

func omnisendCursorQuery(input map[string]any, query url.Values) error {
	after := providers.ProviderOptionalString(input, "after")
	before := providers.ProviderOptionalString(input, "before")
	if after != "" && before != "" {
		return contract.Errorf(contract.ErrInvalidInput, "after and before cannot be used together.")
	}
	if after != "" {
		query.Set("after", after)
	}
	if before != "" {
		query.Set("before", before)
	}
	return nil
}

func omnisendListContactsQuery(input map[string]any, query url.Values) error {
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil || ok && (limit < 1 || limit > 250) {
		return contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 250.")
	} else if ok {
		query.Set("limit", strconv.Itoa(limit))
	}
	tag := providers.ProviderOptionalString(input, "tag")
	status := providers.ProviderOptionalString(input, "status")
	if tag != "" && status != "" {
		return contract.Errorf(contract.ErrInvalidInput, "tag and status cannot be used together.")
	}
	updatedAtFrom := providers.ProviderOptionalString(input, "updatedAtFrom")
	if updatedAtFrom != "" {
		for _, key := range []string{"email", "phone", "status", "segmentID", "tag"} {
			if providers.ProviderOptionalString(input, key) != "" {
				return contract.Errorf(contract.ErrInvalidInput, "updatedAtFrom cannot be combined with email, phone, status, segmentID, or tag.")
			}
		}
		query.Set("updatedAtFrom", updatedAtFrom)
	}
	for _, pair := range [][2]string{
		{"sort", "sort"}, {"direction", "direction"}, {"email", "email"}, {"phone", "phone"},
		{"status", "status"}, {"segmentID", "segmentID"}, {"tag", "tag"},
	} {
		value := providers.ProviderOptionalString(input, pair[0])
		if value == "" {
			continue
		}
		if pair[0] == "direction" && !omnisendDirections[value] {
			return contract.Errorf(contract.ErrInvalidInput, "direction must be asc or desc.")
		}
		if pair[0] == "status" && !map[string]bool{"subscribed": true, "unsubscribed": true, "nonSubscribed": true}[value] {
			return contract.Errorf(contract.ErrInvalidInput, "status is not supported.")
		}
		query.Set(pair[1], value)
	}
	return nil
}

func omnisendPick(input map[string]any) map[string]any {
	body := make(map[string]any, len(omnisendContactBodyKeys))
	for _, key := range omnisendContactBodyKeys {
		if value, ok := input[key]; ok && value != nil {
			if key == "gender" {
				if text, ok := value.(string); ok && text != "m" && text != "f" {
					continue
				}
			}
			body[key] = value
		}
	}
	return body
}

func omnisendRequireContactField(input map[string]any) error {
	if gender, ok := input["gender"].(string); ok && gender != "" && gender != "m" && gender != "f" {
		return contract.Errorf(contract.ErrInvalidInput, "gender must be m or f.")
	}
	if len(omnisendPick(input)) == 0 {
		return contract.Errorf(contract.ErrInvalidInput, "at least one contact field is required.")
	}
	return nil
}

func omnisendHasArray(input map[string]any, key string) bool {
	items, ok := input[key].([]any)
	return ok && len(items) > 0
}

func omnisendErrorMessage(object map[string]any) string {
	for _, key := range []string{"detail", "title", "message"} {
		if text := providers.ProviderOptionalString(object, key); text != "" {
			return text
		}
	}
	if items, ok := object["errors"].([]any); ok {
		for _, item := range items {
			if entry, ok := item.(map[string]any); ok {
				if text := providers.ProviderOptionalString(entry, "message"); text != "" {
					return text
				}
			}
		}
	}
	if errorsObject, ok := object["errors"].(map[string]any); ok {
		for _, value := range errorsObject {
			if items, ok := value.([]any); ok && len(items) > 0 {
				if text := providers.ProviderStringValue(items[0]); text != "" {
					return text
				}
				if entry, ok := items[0].(map[string]any); ok {
					if text := providers.ProviderOptionalString(entry, "message"); text != "" {
						return text
					}
				}
			}
		}
	}
	return ""
}
