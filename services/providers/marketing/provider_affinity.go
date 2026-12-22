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

const affinityBaseURL = "https://api.affinity.co"

// AffinityExecutor implements the Affinity CRM read actions.
type AffinityExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewAffinityExecutor() *AffinityExecutor {
	return &AffinityExecutor{}
}

func (e *AffinityExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return affinityBaseURL
}

func (e *AffinityExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *AffinityExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Affinity", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	path := ""
	query := url.Values{}
	reader := ""
	switch req.ActionID {
	case "affinity.get_current_user":
		path, reader = "/v2/auth/whoami", "whoami"
	case "affinity.list_persons":
		path, reader = "/v2/persons", "persons"
		if err := affinityEntityQuery(query, req.Input); err != nil {
			return nil, err
		}
	case "affinity.get_person":
		id, err := affinityPositiveInt(req.Input, "personId")
		if err != nil {
			return nil, err
		}
		path, reader = "/v2/persons/"+strconv.Itoa(id), "person"
		if err := affinityFieldSelectorQuery(query, req.Input); err != nil {
			return nil, err
		}
	case "affinity.list_person_fields":
		path, reader = "/v2/persons/fields", "fields"
		if err := affinityPageQuery(query, req.Input); err != nil {
			return nil, err
		}
	case "affinity.list_person_lists", "affinity.list_person_list_entries":
		id, err := affinityPositiveInt(req.Input, "personId")
		if err != nil {
			return nil, err
		}
		path, reader = "/v2/persons/"+strconv.Itoa(id), "lists"
		if req.ActionID == "affinity.list_person_list_entries" {
			path, reader = path+"/list-entries", "entityListEntries"
		} else {
			path += "/lists"
		}
		if err := affinityPageQuery(query, req.Input); err != nil {
			return nil, err
		}
	case "affinity.list_companies":
		path, reader = "/v2/companies", "companies"
		if err := affinityEntityQuery(query, req.Input); err != nil {
			return nil, err
		}
	case "affinity.get_company":
		id, err := affinityPositiveInt(req.Input, "companyId")
		if err != nil {
			return nil, err
		}
		path, reader = "/v2/companies/"+strconv.Itoa(id), "company"
		if err := affinityFieldSelectorQuery(query, req.Input); err != nil {
			return nil, err
		}
	case "affinity.list_company_fields":
		path, reader = "/v2/companies/fields", "fields"
		if err := affinityPageQuery(query, req.Input); err != nil {
			return nil, err
		}
	case "affinity.list_company_lists", "affinity.list_company_list_entries":
		id, err := affinityPositiveInt(req.Input, "companyId")
		if err != nil {
			return nil, err
		}
		path, reader = "/v2/companies/"+strconv.Itoa(id), "lists"
		if req.ActionID == "affinity.list_company_list_entries" {
			path, reader = path+"/list-entries", "entityListEntries"
		} else {
			path += "/lists"
		}
		if err := affinityPageQuery(query, req.Input); err != nil {
			return nil, err
		}
	case "affinity.list_opportunities":
		path, reader = "/v2/opportunities", "opportunities"
		if err := affinityPageQuery(query, req.Input); err != nil {
			return nil, err
		}
		if err := affinityIDsQuery(query, req.Input); err != nil {
			return nil, err
		}
	case "affinity.get_opportunity":
		id, err := affinityPositiveInt(req.Input, "opportunityId")
		if err != nil {
			return nil, err
		}
		path, reader = "/v2/opportunities/"+strconv.Itoa(id), "opportunity"
	case "affinity.list_lists":
		path, reader = "/v2/lists", "lists"
		if err := affinityPageQuery(query, req.Input); err != nil {
			return nil, err
		}
	case "affinity.get_list":
		id, err := affinityPositiveInt(req.Input, "listId")
		if err != nil {
			return nil, err
		}
		path, reader = "/v2/lists/"+strconv.Itoa(id), "list"
	case "affinity.list_list_fields":
		id, err := affinityPositiveInt(req.Input, "listId")
		if err != nil {
			return nil, err
		}
		path, reader = "/v2/lists/"+strconv.Itoa(id)+"/fields", "fields"
		if err := affinityPageQuery(query, req.Input); err != nil {
			return nil, err
		}
	case "affinity.list_list_entries":
		id, err := affinityPositiveInt(req.Input, "listId")
		if err != nil {
			return nil, err
		}
		path, reader = "/v2/lists/"+strconv.Itoa(id)+"/list-entries", "savedViewListEntries"
		if err := affinityPageQuery(query, req.Input); err != nil {
			return nil, err
		}
		if err := affinityFieldSelectorQuery(query, req.Input); err != nil {
			return nil, err
		}
	case "affinity.list_saved_views":
		id, err := affinityPositiveInt(req.Input, "listId")
		if err != nil {
			return nil, err
		}
		path, reader = "/v2/lists/"+strconv.Itoa(id)+"/saved-views", "savedViews"
		if err := affinityPageQuery(query, req.Input); err != nil {
			return nil, err
		}
	case "affinity.get_saved_view":
		listID, err := affinityPositiveInt(req.Input, "listId")
		if err != nil {
			return nil, err
		}
		viewID, err := affinityPositiveInt(req.Input, "viewId")
		if err != nil {
			return nil, err
		}
		path, reader = "/v2/lists/"+strconv.Itoa(listID)+"/saved-views/"+strconv.Itoa(viewID), "savedView"
	case "affinity.list_saved_view_list_entries":
		listID, err := affinityPositiveInt(req.Input, "listId")
		if err != nil {
			return nil, err
		}
		viewID, err := affinityPositiveInt(req.Input, "viewId")
		if err != nil {
			return nil, err
		}
		path, reader = "/v2/lists/"+strconv.Itoa(listID)+"/saved-views/"+strconv.Itoa(viewID)+"/list-entries", "savedViewListEntries"
		if err := affinityPageQuery(query, req.Input); err != nil {
			return nil, err
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := e.baseURL() + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload, err := affinityPayload(raw, status)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, affinityStatusError(status, payload, secret)
	}

	return affinityRead(reader, payload)
}

func affinityPageQuery(query url.Values, input map[string]any) error {
	if cursor, ok := input["cursor"].(string); ok && strings.TrimSpace(cursor) != "" {
		query.Set("cursor", strings.TrimSpace(cursor))
	}
	limit, ok, err := providers.ProviderOptionalInt(input, "limit")
	if err != nil {
		return err
	}
	if ok {
		if limit <= 0 {
			return contract.Errorf(contract.ErrInvalidInput, "limit must be a positive integer.")
		}
		query.Set("limit", strconv.Itoa(limit))
	}

	return nil
}

func affinityIDsQuery(query url.Values, input map[string]any) error {
	value, ok := input["ids"]
	if !ok || value == nil {
		return nil
	}
	items, ok := value.([]any)
	if !ok {
		return contract.Errorf(contract.ErrInvalidInput, "ids must be an array.")
	}
	for index, item := range items {
		id, err := affinityPositiveIntValue(item, "ids["+strconv.Itoa(index)+"]")
		if err != nil {
			return err
		}
		query.Add("ids", strconv.Itoa(id))
	}

	return nil
}

func affinityFieldSelectorQuery(query url.Values, input map[string]any) error {
	for _, field := range []string{"fieldIds", "fieldTypes"} {
		values, present, err := affinityStringArray(input, field)
		if err != nil {
			return err
		}
		if !present {
			continue
		}
		for _, value := range values {
			query.Add(field, value)
		}
	}

	return nil
}

func affinityEntityQuery(query url.Values, input map[string]any) error {
	if err := affinityPageQuery(query, input); err != nil {
		return err
	}
	if err := affinityIDsQuery(query, input); err != nil {
		return err
	}

	return affinityFieldSelectorQuery(query, input)
}

func affinityPositiveInt(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}
	if value <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return value, nil
}

func affinityPositiveIntValue(value any, name string) (int, error) {
	parsed, ok, err := providers.ProviderOptionalInt(map[string]any{"value": value}, "value")
	if err != nil {
		return 0, err
	}
	if !ok || parsed <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return parsed, nil
}

func affinityStringArray(input map[string]any, name string) ([]string, bool, error) {
	value, ok := input[name]
	if !ok || value == nil {
		return nil, false, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", name)
	}
	values := make([]string, 0, len(items))
	for index, item := range items {
		text, ok := item.(string)
		if !ok {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s[%d] must be a string.", name, index)
		}
		text = strings.TrimSpace(text)
		if text == "" {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s[%d] must not be empty.", name, index)
		}
		values = append(values, text)
	}

	return values, true, nil
}

func affinityPayload(raw []byte, status int) (any, error) {
	if strings.TrimSpace(string(raw)) == "" {
		return nil, nil
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		if status < 200 || status >= 300 {
			return strings.TrimSpace(string(raw)), nil
		}

		return nil, contract.Errorf(contract.ErrProviderRequest, "Affinity returned invalid JSON.")
	}

	return value, nil
}

func affinityStatusError(status int, payload any, secret string) error {
	message := affinityErrorMessage(payload)
	if message == "" {
		message = "Affinity request failed with status " + strconv.Itoa(status)
	}
	message = providers.ProviderRedactKey(message, secret)
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(status, message)
	}
	if status >= 400 && status < 500 && status != http.StatusUnauthorized && status != http.StatusForbidden {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

func affinityErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"message", "error"} {
		if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	if errors, ok := record["errors"].([]any); ok {
		for _, entry := range errors {
			if text, ok := entry.(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
			if nested, ok := entry.(map[string]any); ok {
				for _, field := range []string{"message", "error"} {
					if text, ok := nested[field].(string); ok && strings.TrimSpace(text) != "" {
						return strings.TrimSpace(text)
					}
				}
			}
		}
	}

	return ""
}

func affinityRead(reader string, payload any) (any, error) {
	switch reader {
	case "whoami":
		record, err := affinityRequiredObject(payload, "whoami")
		if err != nil {
			return nil, err
		}
		out := map[string]any{}
		for _, field := range []string{"tenant", "user", "grant"} {
			value, err := affinityRequiredObject(record[field], field)
			if err != nil {
				return nil, err
			}
			out[field] = value
		}

		return out, nil
	case "person", "company", "opportunity", "list", "savedView":
		record, err := affinityRequiredObject(payload, reader)
		if err != nil {
			return nil, err
		}

		return map[string]any{reader: record}, nil
	}

	key := map[string]string{
		"persons":              "persons",
		"companies":            "companies",
		"opportunities":        "opportunities",
		"lists":                "lists",
		"fields":               "fields",
		"savedViews":           "savedViews",
		"entityListEntries":    "listEntries",
		"savedViewListEntries": "listEntries",
	}[reader]
	page, err := affinityRequiredObject(payload, reader)
	if err != nil {
		return nil, err
	}
	pagination, err := affinityPagination(page["pagination"])
	if err != nil {
		return nil, err
	}
	if reader == "savedViewListEntries" {
		if page["data"] == nil {
			return map[string]any{key: []any{}, "pagination": pagination}, nil
		}
	}

	items, ok := page["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Affinity %s response must be an array.", reader)
	}

	return map[string]any{key: items, "pagination": pagination}, nil
}

func affinityPagination(value any) (map[string]any, error) {
	record, err := affinityRequiredObject(value, "pagination")
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, field := range []string{"nextUrl", "prevUrl"} {
		if text, ok := record[field].(string); ok {
			out[field] = text
		} else {
			out[field] = nil
		}
	}

	return out, nil
}

func affinityRequiredObject(value any, name string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Affinity %s response must be an object.", name)
	}

	return record, nil
}
