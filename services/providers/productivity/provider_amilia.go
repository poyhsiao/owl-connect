package productivity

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

const amiliaAPIOrigin = "https://app.amilia.com"

// amiliaExecutor implements the Amilia program and activity read actions.
type amiliaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAmiliaExecutor() *amiliaExecutor {
	return &amiliaExecutor{client: http.DefaultClient, baseURL: amiliaAPIOrigin}
}

func (e *amiliaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Amilia", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	organization, err := amiliaOrganization(req.Credentials)
	if err != nil {
		return nil, err
	}
	base := strings.TrimRight(e.baseURL, "/") + "/api/v3/en/org/" + providers.JSEncode(organization)

	switch req.ActionID {
	case "amilia.list_programs":
		query, err := amiliaQuery(req.Input, "showHidden", "showArchived", "page", "perPage")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, base+"/programs", query, false)
		if err != nil {
			return nil, err
		}
		programs, paging, err := amiliaList(payload, "program")
		if err != nil {
			return nil, err
		}

		return map[string]any{"programs": programs, "paging": paging}, nil
	case "amilia.get_program":
		programID, err := amiliaRequiredPositiveInt(req.Input, "programId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, base+"/programs/"+strconv.Itoa(programID), nil, true)
		if err != nil {
			return nil, err
		}
		program, err := amiliaRecord(payload, "program")
		if err != nil {
			return nil, err
		}

		return map[string]any{"program": program}, nil
	case "amilia.list_program_activities":
		programID, err := amiliaRequiredPositiveInt(req.Input, "programId")
		if err != nil {
			return nil, err
		}
		query, err := amiliaQuery(req.Input, "showHidden", "showCancelled", "showOccurrences", "showTaxes", "page", "perPage")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, base+"/programs/"+strconv.Itoa(programID)+"/activities", query, false)
		if err != nil {
			return nil, err
		}
		activities, paging, err := amiliaList(payload, "activity")
		if err != nil {
			return nil, err
		}

		return map[string]any{"activities": activities, "paging": paging}, nil
	case "amilia.get_activity":
		activityID, err := amiliaRequiredPositiveInt(req.Input, "activityId")
		if err != nil {
			return nil, err
		}
		query, err := amiliaQuery(req.Input, "showTaxes")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, base+"/activities/"+strconv.Itoa(activityID), query, true)
		if err != nil {
			return nil, err
		}
		activity, err := amiliaRecord(payload, "activity")
		if err != nil {
			return nil, err
		}

		return map[string]any{"activity": activity}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *amiliaExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, target string, query url.Values, notFoundAsInvalidInput bool) (any, error) {
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"accept": "application/json", auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload := amiliaPayload(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(amiliaErrorMessage(payload, status), secret)
		if status == http.StatusNotFound && notFoundAsInvalidInput {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}

		return nil, providers.ProviderStatusError(status, message)
	}

	return payload, nil
}

// amiliaPayload mirrors the reference: an empty body is an empty object and a
// non-JSON body is returned as text.
func amiliaPayload(raw []byte) any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return map[string]any{}
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return text
	}

	return payload
}

func amiliaErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"Message", "message", "Error", "error", "detail", "title"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return "Amilia API request failed with status " + strconv.Itoa(status)
}

// amiliaList normalizes either a bare array or an object with Items and Paging.
func amiliaList(payload any, resource string) ([]any, map[string]any, error) {
	paging := map[string]any{"totalCount": nil, "next": nil}
	if items, ok := payload.([]any); ok {
		records, err := amiliaRecords(items, resource)
		if err != nil {
			return nil, nil, err
		}

		return records, paging, nil
	}

	object, _ := payload.(map[string]any)
	rawItems, exists := object["Items"]
	if !exists {
		rawItems = object["items"]
	}
	items, ok := rawItems.([]any)
	if !ok {
		return nil, nil, contract.Errorf(contract.ErrProviderRequest, "Amilia returned an invalid %s list response", resource)
	}
	records, err := amiliaRecords(items, resource)
	if err != nil {
		return nil, nil, err
	}
	rawPaging, exists := object["Paging"]
	if !exists {
		rawPaging = object["paging"]
	}
	pagingObject, _ := rawPaging.(map[string]any)
	paging["totalCount"] = amiliaNonNegativeInteger(amiliaFirst(pagingObject, "TotalCount", "totalCount"))
	paging["next"] = amiliaNullableString(amiliaFirst(pagingObject, "Next", "next"))

	return records, paging, nil
}

func amiliaRecords(items []any, resource string) ([]any, error) {
	records := make([]any, 0, len(items))
	for _, item := range items {
		record, err := amiliaRecord(item, resource)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}

	return records, nil
}

func amiliaRecord(payload any, resource string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Amilia returned an invalid response: %s must be an object", resource)
	}

	return record, nil
}

func amiliaFirst(record map[string]any, keys ...string) any {
	for _, key := range keys {
		if value, ok := record[key]; ok && value != nil {
			return value
		}
	}

	return nil
}

func amiliaNonNegativeInteger(value any) any {
	switch typed := value.(type) {
	case float64:
		if typed >= 0 && typed == float64(int64(typed)) {
			return typed
		}
	case int:
		if typed >= 0 {
			return typed
		}
	}

	return nil
}

func amiliaNullableString(value any) any {
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}

	return nil
}

// amiliaQuery forwards the named input fields as query parameters, keeping the
// reference's omit-when-absent behavior.
func amiliaQuery(input map[string]any, names ...string) (url.Values, error) {
	query := url.Values{}
	for _, name := range names {
		value, ok := input[name]
		if !ok || value == nil {
			continue
		}
		switch name {
		case "page", "perPage":
			number, err := amiliaPositiveInt(value, name)
			if err != nil {
				return nil, err
			}
			query.Set(name, strconv.Itoa(number))
		default:
			if boolean, ok := value.(bool); ok {
				query.Set(name, strconv.FormatBool(boolean))
			}
		}
	}

	return query, nil
}

func amiliaRequiredPositiveInt(input map[string]any, name string) (int, error) {
	value, ok := input[name]
	if !ok {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}

	return amiliaPositiveInt(value, name)
}

func amiliaPositiveInt(value any, name string) (int, error) {
	number, ok, err := providers.ProviderOptionalInt(map[string]any{name: value}, name)
	if err != nil {
		return 0, err
	}
	if !ok || number < 1 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return number, nil
}

// amiliaOrganization reads the non-secret organization field stored beside the
// apiKey in the Connection credential.
func amiliaOrganization(credentials string) (string, error) {
	var credential struct {
		Organization string `json:"organization"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Amilia Connection credential must be JSON with an apiKey.")
	}
	organization := strings.TrimSpace(credential.Organization)
	if organization == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Amilia Connection credential needs an organization.")
	}
	if len(organization) > 200 {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "organization must be 200 characters or fewer.")
	}

	return organization, nil
}
