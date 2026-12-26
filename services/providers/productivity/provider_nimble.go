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

const nimbleAPIBaseURL = "https://app.nimble.com/api/v1"

type nimbleExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNimbleExecutor() *nimbleExecutor {
	return &nimbleExecutor{client: http.DefaultClient, baseURL: nimbleAPIBaseURL}
}

var nimbleActionNames = map[string]bool{
	"nimble.list_contacts":  true,
	"nimble.get_contact":    true,
	"nimble.create_contact": true,
	"nimble.update_contact": true,
}

func (e *nimbleExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !nimbleActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Nimble", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, "/contacts"
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "nimble.list_contacts":
		nimbleStringQuery(query, req.Input, "keyword", "recordType:record_type", "includeTags:tags")
		nimbleIntQuery(query, req.Input, "page", "perPage:per_page")
		if fields := providers.ProviderStringListQuery(req.Input["fields"]); fields != "" {
			query.Set("fields", fields)
		}
	case "nimble.get_contact":
		contactID, err := providers.ProviderInputString(req.Input, "contactId")
		if err != nil {
			return nil, err
		}
		path = "/contact/" + providers.JSEncode(contactID)
		if fields := providers.ProviderStringListQuery(req.Input["fields"]); fields != "" {
			query.Set("fields", fields)
		}
		if tags := providers.ProviderOptionalString(req.Input, "includeTags"); tags != "" {
			query.Set("tags", tags)
		}
	case "nimble.create_contact", "nimble.update_contact":
		isUpdate := req.ActionID == "nimble.update_contact"
		if isUpdate {
			method = http.MethodPut
			contactID, err := providers.ProviderInputString(req.Input, "contactId")
			if err != nil {
				return nil, err
			}
			path = "/contact/" + providers.JSEncode(contactID)
			if replace, ok := req.Input["replaceFields"].(bool); ok {
				if replace {
					query.Set("type", "1")
				} else {
					query.Set("type", "0")
				}
			}
		} else {
			method, path = http.MethodPost, "/contact"
		}
		payload := nimbleCompact(map[string]any{
			"fields":       req.Input["fields"],
			"owner_id":     req.Input["ownerId"],
			"avatar_url":   req.Input["avatarUrl"],
			"is_important": req.Input["isImportant"],
		})
		if isUpdate {
			_, hasFields := payload["fields"]
			_, hasAvatar := payload["avatar_url"]
			_, hasImportant := payload["is_important"]
			if !hasFields && !hasAvatar && !hasImportant {
				return nil, contract.Errorf(contract.ErrInvalidInput, "update_contact requires fields, avatarUrl, or isImportant.")
			}
		}
		if fields, ok := payload["fields"].(map[string]any); ok && len(fields) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "fields requires at least one field.")
		}
		body = payload
	}

	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"Authorization": auth.HeaderValue, "accept": "application/json"},
	}

	return providers.ProviderRequestJSON(ctx, e.client, call, secret)
}

func nimbleCompact(values map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range values {
		switch typed := value.(type) {
		case nil:
		case string:
			if strings.TrimSpace(typed) != "" {
				out[key] = typed
			}
		case bool:
			out[key] = typed
		case map[string]any:
			if len(typed) > 0 {
				out[key] = typed
			}
		default:
			out[key] = value
		}
	}

	return out
}

func nimbleStringQuery(query url.Values, input map[string]any, specs ...string) {
	for _, spec := range specs {
		inputKey, queryKey, found := strings.Cut(spec, ":")
		if !found {
			queryKey = inputKey
		}
		if value := providers.ProviderOptionalString(input, inputKey); value != "" {
			query.Set(queryKey, value)
		}
	}
}

func nimbleIntQuery(query url.Values, input map[string]any, specs ...string) {
	for _, spec := range specs {
		inputKey, queryKey, found := strings.Cut(spec, ":")
		if !found {
			queryKey = inputKey
		}
		if value, ok, err := providers.ProviderOptionalInt(input, inputKey); err == nil && ok {
			query.Set(queryKey, strconv.Itoa(value))
		}
	}
}
