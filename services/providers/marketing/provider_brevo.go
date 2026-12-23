package marketing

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

const brevoAPIBaseURL = "https://api.brevo.com"

// brevoExecutor implements the Brevo contact, list and folder actions.
type brevoExecutor struct {
	client *http.Client
	// baseURL overrides the official API origin; tests set it.
	baseURL string
}

func NewBrevoExecutor() *brevoExecutor {
	return &brevoExecutor{client: http.DefaultClient, baseURL: brevoAPIBaseURL}
}

type brevoCall struct {
	method    string
	path      string
	query     url.Values
	body      any
	noContent bool
}

func (e *brevoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Brevo", providers.APIKeyHeader("api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input

	switch req.ActionID {
	case "brevo.get_account":
		return e.call(ctx, auth, secret, brevoCall{method: http.MethodGet, path: "/v3/account"})
	case "brevo.list_contacts":
		query := url.Values{}
		if err := brevoSetInt(query, input, "limit", "limit"); err != nil {
			return nil, err
		}
		if err := brevoSetInt(query, input, "offset", "offset"); err != nil {
			return nil, err
		}
		brevoSetString(query, input, "sort", "sort")
		brevoSetString(query, input, "modifiedSince", "modifiedSince")
		brevoSetString(query, input, "createdSince", "createdSince")
		return e.call(ctx, auth, secret, brevoCall{method: http.MethodGet, path: "/v3/contacts", query: query})
	case "brevo.get_contact":
		return e.getContact(ctx, auth, secret, input)
	case "brevo.delete_contact":
		return e.deleteContact(ctx, auth, secret, input)
	case "brevo.create_contact":
		return e.createContact(ctx, auth, secret, input)
	case "brevo.list_contact_folders":
		query, err := brevoPaginationQuery(input)
		if err != nil {
			return nil, err
		}
		return e.call(ctx, auth, secret, brevoCall{method: http.MethodGet, path: "/v3/contacts/folders", query: query})
	case "brevo.list_contact_lists":
		query, err := brevoPaginationQuery(input)
		if err != nil {
			return nil, err
		}
		return e.call(ctx, auth, secret, brevoCall{method: http.MethodGet, path: "/v3/contacts/lists", query: query})
	case "brevo.create_contact_list":
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		folderID, err := brevoRequiredInt(input, "folderId")
		if err != nil {
			return nil, err
		}
		return e.call(ctx, auth, secret, brevoCall{
			method: http.MethodPost,
			path:   "/v3/contacts/lists",
			body:   map[string]any{"name": name, "folderId": folderID},
		})
	case "brevo.update_contact_list":
		listID, err := brevoRequiredInt(input, "listId")
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		if name := providers.ProviderOptionalString(input, "name"); name != "" {
			body["name"] = name
		}
		if folderID, ok, err := providers.ProviderOptionalInt(input, "folderId"); err != nil {
			return nil, err
		} else if ok {
			body["folderId"] = folderID
		}
		_, err = e.call(ctx, auth, secret, brevoCall{
			method:    http.MethodPut,
			path:      "/v3/contacts/lists/" + strconv.Itoa(listID),
			body:      body,
			noContent: true,
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"success": true}, nil
	case "brevo.list_contacts_in_list":
		listID, err := brevoRequiredInt(input, "listId")
		if err != nil {
			return nil, err
		}
		query, err := brevoPaginationQuery(input)
		if err != nil {
			return nil, err
		}
		brevoSetString(query, input, "modifiedSince", "modifiedSince")
		return e.call(ctx, auth, secret, brevoCall{
			method: http.MethodGet,
			path:   "/v3/contacts/lists/" + strconv.Itoa(listID) + "/contacts",
			query:  query,
		})
	case "brevo.add_contacts_to_list", "brevo.remove_contacts_from_list":
		mode := "add"
		if req.ActionID == "brevo.remove_contacts_from_list" {
			mode = "remove"
		}
		listID, err := brevoRequiredInt(input, "listId")
		if err != nil {
			return nil, err
		}
		body, err := brevoListSelectorPayload(input)
		if err != nil {
			return nil, err
		}
		return e.call(ctx, auth, secret, brevoCall{
			method: http.MethodPost,
			path:   "/v3/contacts/lists/" + strconv.Itoa(listID) + "/contacts/" + mode,
			body:   body,
		})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *brevoExecutor) getContact(ctx context.Context, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	identifier, err := providers.ProviderInputString(input, "identifier")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	brevoSetString(query, input, "identifierType", "identifierType")

	return e.call(ctx, auth, secret, brevoCall{
		method: http.MethodGet,
		path:   "/v3/contacts/" + url.PathEscape(identifier),
		query:  query,
	})
}

func (e *brevoExecutor) deleteContact(ctx context.Context, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	identifier, err := providers.ProviderInputString(input, "identifier")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	brevoSetString(query, input, "identifierType", "identifierType")
	if _, err := e.call(ctx, auth, secret, brevoCall{
		method:    http.MethodDelete,
		path:      "/v3/contacts/" + url.PathEscape(identifier),
		query:     query,
		noContent: true,
	}); err != nil {
		return nil, err
	}

	return map[string]any{"success": true}, nil
}

func (e *brevoExecutor) createContact(ctx context.Context, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	email, err := providers.ProviderInputString(input, "email")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"email": email}
	if extID := providers.ProviderOptionalString(input, "extId"); extID != "" {
		body["ext_id"] = extID
	}
	if ids := brevoOptionalIntegerArray(input["listIds"]); ids != nil {
		body["listIds"] = ids
	}
	if blacklisted, ok := input["emailBlacklisted"].(bool); ok {
		body["emailBlacklisted"] = blacklisted
	}
	if blacklisted, ok := input["smsBlacklisted"].(bool); ok {
		body["smsBlacklisted"] = blacklisted
	}
	if attributes, ok := input["attributes"].(map[string]any); ok {
		body["attributes"] = attributes
	}

	return e.call(ctx, auth, secret, brevoCall{method: http.MethodPost, path: "/v3/contacts", body: body})
}

func (e *brevoExecutor) call(ctx context.Context, auth providers.APIKeyAuth, secret string, call brevoCall) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + call.path
	if encoded := call.query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	headers := map[string]string{"accept": "application/json", auth.HeaderName: auth.HeaderValue}
	if call.body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  call.method,
		URL:     target,
		Body:    call.body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := brevoPayload(raw)
	if status < 200 || status >= 300 {
		return nil, brevoStatusError(status, payload)
	}
	if call.noContent {
		return nil, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Brevo response must be an object")
	}

	return record, nil
}

func brevoPayload(raw []byte) any {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return string(raw)
	}

	return payload
}

func brevoStatusError(status int, payload any) error {
	message := ""
	if record, ok := payload.(map[string]any); ok {
		for _, name := range []string{"message", "code"} {
			if text, ok := record[name].(string); ok && strings.TrimSpace(text) != "" {
				message = strings.TrimSpace(text)
				break
			}
		}
	}
	if message == "" {
		message = http.StatusText(status)
	}
	if message == "" {
		message = "Brevo request failed with " + strconv.Itoa(status)
	}
	if status == 0 {
		status = http.StatusInternalServerError
	}
	switch status {
	case http.StatusBadRequest, http.StatusNotFound:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func brevoPaginationQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	if err := brevoSetInt(query, input, "limit", "limit"); err != nil {
		return nil, err
	}
	if err := brevoSetInt(query, input, "offset", "offset"); err != nil {
		return nil, err
	}
	brevoSetString(query, input, "sort", "sort")

	return query, nil
}

func brevoSetInt(query url.Values, input map[string]any, field, name string) error {
	value, ok, err := providers.ProviderOptionalInt(input, field)
	if err != nil {
		return err
	}
	if ok {
		query.Set(name, strconv.Itoa(value))
	}

	return nil
}

func brevoSetString(query url.Values, input map[string]any, field, name string) {
	if value := providers.ProviderOptionalString(input, field); value != "" {
		query.Set(name, value)
	}
}

func brevoRequiredInt(input map[string]any, field string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, field)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", field)
	}

	return value, nil
}

// brevoListSelectorPayload applies Brevo's emails, ids, extIds precedence.
func brevoListSelectorPayload(input map[string]any) (map[string]any, error) {
	if emails := brevoOptionalStringArray(input["emails"]); emails != nil {
		return map[string]any{"emails": emails}, nil
	}
	if ids := brevoOptionalIntegerArray(input["ids"]); ids != nil {
		return map[string]any{"ids": ids}, nil
	}
	if extIDs := brevoOptionalStringArray(input["extIds"]); extIDs != nil {
		return map[string]any{"extIds": extIDs}, nil
	}

	return nil, contract.Errorf(contract.ErrInvalidInput, "exactly one of emails, ids, or extIds is required")
}

func brevoOptionalStringArray(value any) []string {
	array, ok := value.([]any)
	if !ok || len(array) == 0 {
		return nil
	}
	parsed := make([]string, 0, len(array))
	for _, item := range array {
		if text, ok := item.(string); ok {
			if trimmed := strings.TrimSpace(text); trimmed != "" {
				parsed = append(parsed, trimmed)
			}
		}
	}
	if len(parsed) == 0 {
		return nil
	}

	return parsed
}

func brevoOptionalIntegerArray(value any) []int {
	array, ok := value.([]any)
	if !ok || len(array) == 0 {
		return nil
	}
	parsed := make([]int, 0, len(array))
	for _, item := range array {
		switch number := item.(type) {
		case int:
			parsed = append(parsed, number)
		case float64:
			if number == float64(int(number)) {
				parsed = append(parsed, int(number))
			}
		}
	}
	if len(parsed) == 0 {
		return nil
	}

	return parsed
}
