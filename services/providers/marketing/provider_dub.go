package marketing

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const dubBaseURL = "https://api.dub.co"

// DubExecutor implements Dub link, tag, folder and analytics actions.
type DubExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewDubExecutor() *DubExecutor { return &DubExecutor{} }

func (e *DubExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return dubBaseURL
}

func (e *DubExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *DubExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "dub.create_link", "dub.list_links", "dub.retrieve_link", "dub.update_link", "dub.delete_link",
		"dub.count_links", "dub.list_tags", "dub.create_tag", "dub.update_tag", "dub.delete_tag",
		"dub.list_folders", "dub.create_folder", "dub.update_folder", "dub.delete_folder", "dub.retrieve_analytics":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Dub", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "dub.create_link":
		if err := dubRequireString(req.Input, "url"); err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, "/links", http.MethodPost, nil, dubCompact(req.Input))
		if err != nil {
			return nil, err
		}
		link, err := dubNormalizeLink(payload)
		if err != nil {
			return nil, err
		}

		return map[string]any{"link": link}, nil
	case "dub.list_links":
		payload, err := e.request(ctx, auth, secret, "/links", http.MethodGet, dubQuery(req.Input), nil)
		if err != nil {
			return nil, err
		}
		items, err := dubArray(payload, "links")
		if err != nil {
			return nil, err
		}
		links := make([]any, 0, len(items))
		for _, item := range items {
			link, err := dubNormalizeLink(item)
			if err != nil {
				return nil, err
			}
			links = append(links, link)
		}

		return map[string]any{"links": links}, nil
	case "dub.retrieve_link":
		query := url.Values{}
		for _, name := range []string{"linkId", "domain", "key", "externalId"} {
			if value := providers.ProviderOptionalString(req.Input, name); value != "" {
				query.Set(name, value)
			}
		}
		if len(query) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "retrieve_link requires linkId, externalId, or both domain and key")
		}
		if query.Get("linkId") == "" && query.Get("externalId") == "" && (query.Get("domain") == "" || query.Get("key") == "") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "retrieve_link domain lookup requires both domain and key")
		}
		payload, err := e.request(ctx, auth, secret, "/links/info", http.MethodGet, query, nil)
		if err != nil {
			return nil, err
		}
		link, err := dubNormalizeLink(payload)
		if err != nil {
			return nil, err
		}

		return map[string]any{"link": link}, nil
	case "dub.update_link":
		id, err := providers.ProviderInputString(req.Input, "linkId")
		if err != nil {
			return nil, err
		}
		patch := dubCompact(dubWithout(req.Input, "linkId"))
		if len(patch) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "update_link requires at least one field to update")
		}
		payload, err := e.request(ctx, auth, secret, "/links/"+url.PathEscape(id), http.MethodPatch, nil, patch)
		if err != nil {
			return nil, err
		}
		link, err := dubNormalizeLink(payload)
		if err != nil {
			return nil, err
		}

		return map[string]any{"link": link}, nil
	case "dub.delete_link":
		id, err := providers.ProviderInputString(req.Input, "linkId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, "/links/"+url.PathEscape(id), http.MethodDelete, nil, nil)
		if err != nil {
			return nil, err
		}

		return map[string]any{"deleted": true, "raw": payload}, nil
	case "dub.count_links":
		payload, err := e.request(ctx, auth, secret, "/links/count", http.MethodGet, dubQuery(req.Input), nil)
		if err != nil {
			return nil, err
		}
		count, err := dubExtractCount(payload)
		if err != nil {
			return nil, err
		}

		return map[string]any{"count": count, "raw": payload}, nil
	case "dub.list_tags", "dub.create_tag", "dub.update_tag", "dub.delete_tag":
		return e.tagAction(ctx, auth, secret, req)
	case "dub.list_folders", "dub.create_folder", "dub.update_folder", "dub.delete_folder":
		return e.folderAction(ctx, auth, secret, req)
	default:
		payload, err := e.request(ctx, auth, secret, "/analytics", http.MethodGet, dubQuery(req.Input), nil)
		if err != nil {
			return nil, err
		}

		return map[string]any{"data": payload}, nil
	}
}

func (e *DubExecutor) tagAction(ctx context.Context, auth providers.APIKeyAuth, secret string, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "dub.list_tags":
		payload, err := e.request(ctx, auth, secret, "/tags", http.MethodGet, dubQuery(req.Input), nil)
		if err != nil {
			return nil, err
		}
		items, err := dubArray(payload, "tags")
		if err != nil {
			return nil, err
		}
		tags := make([]any, 0, len(items))
		for _, item := range items {
			tag, err := dubNormalizeTag(item)
			if err != nil {
				return nil, err
			}
			tags = append(tags, tag)
		}

		return map[string]any{"tags": tags}, nil
	case "dub.create_tag":
		if err := dubRequireString(req.Input, "name"); err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, "/tags", http.MethodPost, nil, dubCompact(req.Input))
		if err != nil {
			return nil, err
		}
		tag, err := dubNormalizeTag(payload)
		if err != nil {
			return nil, err
		}

		return map[string]any{"tag": tag}, nil
	case "dub.update_tag":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		patch := dubCompact(dubWithout(req.Input, "id"))
		if len(patch) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "update_tag requires at least one field to update")
		}
		payload, err := e.request(ctx, auth, secret, "/tags/"+url.PathEscape(id), http.MethodPatch, nil, patch)
		if err != nil {
			return nil, err
		}
		tag, err := dubNormalizeTag(payload)
		if err != nil {
			return nil, err
		}

		return map[string]any{"tag": tag}, nil
	default:
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, "/tags/"+url.PathEscape(id), http.MethodDelete, nil, nil)
		if err != nil {
			return nil, err
		}

		return map[string]any{"deleted": true, "raw": payload}, nil
	}
}

func (e *DubExecutor) folderAction(ctx context.Context, auth providers.APIKeyAuth, secret string, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "dub.list_folders":
		payload, err := e.request(ctx, auth, secret, "/folders", http.MethodGet, dubQuery(req.Input), nil)
		if err != nil {
			return nil, err
		}
		items, err := dubArray(payload, "folders")
		if err != nil {
			return nil, err
		}
		folders := make([]any, 0, len(items))
		for _, item := range items {
			folder, err := dubNormalizeFolder(item)
			if err != nil {
				return nil, err
			}
			folders = append(folders, folder)
		}

		return map[string]any{"folders": folders}, nil
	case "dub.create_folder":
		payload, err := e.request(ctx, auth, secret, "/folders", http.MethodPost, nil, dubCompact(req.Input))
		if err != nil {
			return nil, err
		}
		folder, err := dubNormalizeFolder(payload)
		if err != nil {
			return nil, err
		}

		return map[string]any{"folder": folder}, nil
	case "dub.update_folder":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		patch := dubCompact(dubWithout(req.Input, "id"))
		if len(patch) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "update_folder requires at least one field to update")
		}
		payload, err := e.request(ctx, auth, secret, "/folders/"+url.PathEscape(id), http.MethodPatch, nil, patch)
		if err != nil {
			return nil, err
		}
		folder, err := dubNormalizeFolder(payload)
		if err != nil {
			return nil, err
		}

		return map[string]any{"folder": folder}, nil
	default:
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, "/folders/"+url.PathEscape(id), http.MethodDelete, nil, nil)
		if err != nil {
			return nil, err
		}

		return map[string]any{"deleted": true, "raw": payload}, nil
	}
}

func (e *DubExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, path, method string, query url.Values, body any) (any, error) {
	endpoint := e.baseURL() + path
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: method, URL: endpoint, Body: body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := dubErrorMessage(payload)
		if message == "" {
			message = fmt.Sprintf("dub request failed with HTTP %d", status)
		}

		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	return payload, nil
}

func dubCompact(input map[string]any) map[string]any {
	out := make(map[string]any, len(input))
	for key, value := range input {
		if value == nil || value == "" {
			continue
		}
		out[key] = value
	}

	return out
}

func dubWithout(input map[string]any, key string) map[string]any {
	out := make(map[string]any, len(input))
	for name, value := range input {
		if name != key {
			out[name] = value
		}
	}

	return out
}

func dubQuery(input map[string]any) url.Values {
	query := url.Values{}
	for key, value := range dubCompact(input) {
		switch typed := value.(type) {
		case []any:
			items := make([]string, 0, len(typed))
			for _, item := range typed {
				items = append(items, providers.ProviderStringValue(item))
			}
			query.Set(key, strings.Join(items, ","))
		case bool:
			query.Set(key, strconv.FormatBool(typed))
		case float64:
			query.Set(key, strconv.FormatFloat(typed, 'f', -1, 64))
		case int:
			query.Set(key, strconv.Itoa(typed))
		case string:
			query.Set(key, typed)
		}
	}

	return query
}

func dubRequireString(input map[string]any, key string) error {
	_, err := providers.ProviderInputString(input, key)

	return err
}

func dubErrorMessage(payload any) string {
	switch value := payload.(type) {
	case string:
		return strings.TrimSpace(value)
	case map[string]any:
		if nested, ok := value["error"].(map[string]any); ok {
			if text, ok := nested["message"].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
		for _, key := range []string{"message", "error"} {
			if text, ok := value[key].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}

	return ""
}

func dubArray(payload any, label string) ([]any, error) {
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "dub %s response was not an array", label)
	}

	return items, nil
}

func dubObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "dub %s response must be an object", label)
	}

	return record, nil
}

func dubRequiredString(record map[string]any, key string) (string, error) {
	text, ok := record[key].(string)
	if !ok || text == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "dub response missing %s", key)
	}

	return text, nil
}

func dubNullableString(record map[string]any, key string) any {
	if text, ok := record[key].(string); ok {
		return text
	}

	return nil
}

func dubNullableBool(record map[string]any, key string) any {
	if boolean, ok := record[key].(bool); ok {
		return boolean
	}

	return nil
}

func dubNullableNumber(record map[string]any, key string) any {
	if number, ok := record[key].(float64); ok {
		return number
	}

	return nil
}

func dubNormalizeLink(payload any) (map[string]any, error) {
	record, err := dubObject(payload, "link")
	if err != nil {
		return nil, err
	}
	id, err := dubRequiredString(record, "id")
	if err != nil {
		return nil, err
	}
	domain, err := dubRequiredString(record, "domain")
	if err != nil {
		return nil, err
	}
	key, err := dubRequiredString(record, "key")
	if err != nil {
		return nil, err
	}
	linkURL, err := dubRequiredString(record, "url")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id": id, "domain": domain, "key": key, "url": linkURL,
		"shortLink": dubNullableString(record, "shortLink"), "qrCode": dubNullableString(record, "qrCode"),
		"title": dubNullableString(record, "title"), "archived": dubNullableBool(record, "archived"),
		"clicks": dubNullableNumber(record, "clicks"), "leads": dubNullableNumber(record, "leads"),
		"sales": dubNullableNumber(record, "sales"), "saleAmount": dubNullableNumber(record, "saleAmount"),
		"createdAt": dubNullableString(record, "createdAt"), "updatedAt": dubNullableString(record, "updatedAt"),
		"raw": record,
	}, nil
}

func dubNormalizeTag(payload any) (map[string]any, error) {
	record, err := dubObject(payload, "tag")
	if err != nil {
		return nil, err
	}
	id, err := dubRequiredString(record, "id")
	if err != nil {
		return nil, err
	}
	name, err := dubRequiredString(record, "name")
	if err != nil {
		return nil, err
	}

	return map[string]any{"id": id, "name": name, "color": dubNullableString(record, "color"), "raw": record}, nil
}

func dubNormalizeFolder(payload any) (map[string]any, error) {
	record, err := dubObject(payload, "folder")
	if err != nil {
		return nil, err
	}
	id, err := dubRequiredString(record, "id")
	if err != nil {
		return nil, err
	}
	name, err := dubRequiredString(record, "name")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id": id, "name": name, "accessLevel": dubNullableString(record, "accessLevel"), "raw": record,
	}, nil
}

func dubExtractCount(payload any) (any, error) {
	switch value := payload.(type) {
	case float64:
		return value, nil
	case int:
		return value, nil
	case map[string]any:
		if count, ok := value["count"].(float64); ok {
			return count, nil
		}
		if links, ok := value["links"].(float64); ok {
			return links, nil
		}
	}

	return nil, contract.Errorf(contract.ErrProviderRequest, "dub count response did not include count")
}
