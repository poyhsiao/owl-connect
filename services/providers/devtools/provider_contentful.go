package devtools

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
	contentfulAPIBaseURL      = "https://api.contentful.com"
	contentfulJSONContentType = "application/vnd.contentful.management.v1+json"
)

type contentfulExecutor struct {
	client  *http.Client
	baseURL string
}

func NewContentfulExecutor() *contentfulExecutor {
	return &contentfulExecutor{client: http.DefaultClient, baseURL: contentfulAPIBaseURL}
}

func (e *contentfulExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "contentful.get_current_user", "contentful.list_spaces", "contentful.list_environments",
		"contentful.list_content_types", "contentful.list_entries", "contentful.get_entry",
		"contentful.create_entry", "contentful.update_entry":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Contentful", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	var path string
	query := url.Values{}
	headers := map[string]string{
		auth.HeaderName: auth.HeaderValue,
		"accept":        contentfulJSONContentType,
	}
	var body map[string]any
	notFoundMessage := ""
	switch req.ActionID {
	case "contentful.get_current_user":
		path = "/users/me"
	case "contentful.list_spaces":
		path = "/spaces"
		query, err = contentfulQuery(req.Input, "skip", "limit", "order")
	case "contentful.list_environments":
		var spaceID string
		spaceID, err = providers.ProviderInputString(req.Input, "spaceId")
		path = "/spaces/" + providers.JSEncode(spaceID) + "/environments"
	case "contentful.list_content_types":
		var spaceID, environmentID string
		spaceID, err = providers.ProviderInputString(req.Input, "spaceId")
		if err == nil {
			environmentID, err = providers.ProviderInputString(req.Input, "environmentId")
		}
		path = "/spaces/" + providers.JSEncode(spaceID) + "/environments/" + providers.JSEncode(environmentID) + "/content_types"
		if err == nil {
			query, err = contentfulQuery(req.Input, "skip", "limit", "order")
		}
	case "contentful.list_entries":
		var spaceID, environmentID string
		spaceID, err = providers.ProviderInputString(req.Input, "spaceId")
		if err == nil {
			environmentID, err = providers.ProviderInputString(req.Input, "environmentId")
		}
		path = "/spaces/" + providers.JSEncode(spaceID) + "/environments/" + providers.JSEncode(environmentID) + "/entries"
		if err == nil {
			query, err = contentfulQuery(req.Input, "content_type", "query", "locale", "select", "include", "skip", "limit", "order")
			if err == nil {
				query.Del("contentType")
				if contentType := providers.ProviderOptionalString(req.Input, "contentType"); contentType != "" {
					query.Set("content_type", contentType)
				}
			}
		}
	case "contentful.get_entry":
		var spaceID, environmentID, entryID string
		spaceID, err = providers.ProviderInputString(req.Input, "spaceId")
		if err == nil {
			environmentID, err = providers.ProviderInputString(req.Input, "environmentId")
		}
		if err == nil {
			entryID, err = providers.ProviderInputString(req.Input, "entryId")
		}
		path = "/spaces/" + providers.JSEncode(spaceID) + "/environments/" + providers.JSEncode(environmentID) + "/entries/" + providers.JSEncode(entryID)
		notFoundMessage = "Contentful entry not found: " + entryID
	case "contentful.create_entry":
		method = http.MethodPost
		var spaceID, environmentID, contentType string
		spaceID, err = providers.ProviderInputString(req.Input, "spaceId")
		if err == nil {
			environmentID, err = providers.ProviderInputString(req.Input, "environmentId")
		}
		if err == nil {
			contentType, err = providers.ProviderInputString(req.Input, "contentType")
		}
		path = "/spaces/" + providers.JSEncode(spaceID) + "/environments/" + providers.JSEncode(environmentID) + "/entries"
		if err == nil {
			body, err = contentfulEntryBody(req.Input)
		}
		headers["x-contentful-content-type"] = contentType
	case "contentful.update_entry":
		method = http.MethodPut
		var spaceID, environmentID, entryID, contentType string
		spaceID, err = providers.ProviderInputString(req.Input, "spaceId")
		if err == nil {
			environmentID, err = providers.ProviderInputString(req.Input, "environmentId")
		}
		if err == nil {
			entryID, err = providers.ProviderInputString(req.Input, "entryId")
		}
		if err == nil {
			contentType, err = providers.ProviderInputString(req.Input, "contentType")
		}
		version, versionOK, versionErr := providers.ProviderOptionalInt(req.Input, "version")
		if err == nil {
			if versionErr != nil || !versionOK || version <= 0 {
				err = contract.Errorf(contract.ErrInvalidInput, "version must be a positive integer.")
			}
		}
		path = "/spaces/" + providers.JSEncode(spaceID) + "/environments/" + providers.JSEncode(environmentID) + "/entries/" + providers.JSEncode(entryID)
		if err == nil {
			body, err = contentfulEntryBody(req.Input)
		}
		headers["x-contentful-content-type"] = contentType
		headers["x-contentful-version"] = strconv.Itoa(version)
	}
	if err != nil {
		return nil, err
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	if body != nil {
		headers["content-type"] = contentfulJSONContentType
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, message := contentfulDecode(raw)
	if status < 200 || status >= 300 {
		message = providers.ProviderRedactKey(message, secret)
		if status == http.StatusBadRequest || status == http.StatusUnauthorized || status == http.StatusForbidden ||
			(status == http.StatusNotFound && notFoundMessage != "") {
			if status == http.StatusNotFound {
				message = notFoundMessage
			} else if status == http.StatusUnauthorized || status == http.StatusForbidden {
				message = "invalid Contentful personal access token"
			} else if message == "" {
				message = "invalid Contentful request"
			}
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}

	switch req.ActionID {
	case "contentful.get_current_user":
		return map[string]any{"user": payload}, nil
	case "contentful.get_entry", "contentful.create_entry", "contentful.update_entry":
		return map[string]any{"entry": payload}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Contentful response must be a JSON object.")
	}
	items, ok := record["items"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Contentful response must include an items array.")
	}
	total, _, _ := providers.ProviderOptionalNumber(record, "total")
	if !contentfulHasKey(record, "total") {
		total = float64(len(items))
	}
	skip, _, _ := providers.ProviderOptionalNumber(record, "skip")
	limit, _, _ := providers.ProviderOptionalNumber(record, "limit")
	if !contentfulHasKey(record, "limit") {
		limit = float64(len(items))
	}
	out := map[string]any{
		map[string]string{
			"contentful.list_spaces":        "spaces",
			"contentful.list_environments":  "environments",
			"contentful.list_content_types": "contentTypes",
			"contentful.list_entries":       "entries",
		}[req.ActionID]: items,
		"total": total,
		"skip":  skip,
		"limit": limit,
	}
	if includes, exists := record["includes"]; exists {
		out["includes"] = includes
	}
	return out, nil
}

func contentfulHasKey(record map[string]any, key string) bool {
	_, exists := record[key]
	return exists
}

func contentfulQuery(input map[string]any, names ...string) (url.Values, error) {
	query := url.Values{}
	for _, name := range names {
		switch value := input[name].(type) {
		case nil:
		case string:
			query.Set(name, value)
		case float64:
			query.Set(name, providers.ProviderStringValue(value))
		case int:
			query.Set(name, providers.ProviderStringValue(value))
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a scalar.", name)
		}
	}
	return query, nil
}

func contentfulEntryBody(input map[string]any) (map[string]any, error) {
	fields, ok := input["fields"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "fields must be an object.")
	}
	body := map[string]any{"fields": fields}
	if metadata, ok := input["metadata"].(map[string]any); ok {
		body["metadata"] = metadata
	}
	return body, nil
}

func contentfulDecode(raw []byte) (any, string) {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, strings.TrimSpace(string(raw))
	}
	if record, ok := value.(map[string]any); ok {
		if message, ok := record["message"].(string); ok {
			return value, message
		}
	}
	return value, ""
}
