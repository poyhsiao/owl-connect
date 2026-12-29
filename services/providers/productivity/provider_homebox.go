package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const homeboxDefaultBaseURL = "https://homebox.software"

type homeboxExecutor struct {
	client  *http.Client
	baseURL string // test override
}

func NewHomeboxExecutor() *homeboxExecutor {
	return &homeboxExecutor{client: http.DefaultClient}
}

func (e *homeboxExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, baseURL, err := homeboxCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	if e.baseURL != "" {
		baseURL = e.baseURL
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "HomeBox", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	redact := func(err error) error { return providers.ProviderRedactError(err, secret) }
	_ = apiKey

	action := strings.TrimPrefix(req.ActionID, "homebox.")
	method, path := http.MethodGet, ""
	query := url.Values{}
	var body any
	var multipart *providers.MultipartBody

	switch action {
	case "get_status":
		path = "status"
	case "list_entities":
		path = "entities"
		providers.SetQueryString(query, "q", providers.ProviderOptionalString(req.Input, "q"))
		if page, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil {
			return nil, err
		} else if ok {
			query.Set("page", strconv.Itoa(page))
		}
		if size, ok, err := providers.ProviderOptionalInt(req.Input, "pageSize"); err != nil {
			return nil, err
		} else if ok {
			query.Set("pageSize", strconv.Itoa(size))
		}
		for _, key := range []string{"tagIds", "parentIds"} {
			if items, ok, err := providers.OptionalStringSlice(req.Input, key); err != nil {
				return nil, err
			} else if ok {
				queryKey := map[string]string{"tagIds": "tags", "parentIds": "parentIds"}[key]
				for _, item := range items {
					query.Add(queryKey, item)
				}
			}
		}
	case "get_entity":
		id, err := providers.ProviderInputString(req.Input, "entityId")
		if err != nil {
			return nil, err
		}
		path = "entities/" + providers.JSEncode(id)
	case "create_entity":
		method, path = http.MethodPost, "entities"
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		payload := map[string]any{"name": name}
		homeboxCopyFields(req.Input, payload, "entityTypeId", "parentId", "description", "quantity", "tagIds")
		body = payload
	case "update_entity":
		id, err := providers.ProviderInputString(req.Input, "entityId")
		if err != nil {
			return nil, err
		}
		patchFields := map[string]bool{"quantity": true, "parentId": true, "tagIds": true, "entityTypeId": true}
		patchOnly := true
		for key := range req.Input {
			if key != "entityId" && !patchFields[key] {
				patchOnly = false
			}
		}
		if patchOnly {
			method, path = http.MethodPatch, "entities/"+providers.JSEncode(id)
			payload := map[string]any{}
			homeboxCopyFields(req.Input, payload, "quantity", "parentId", "tagIds", "entityTypeId")
			body = payload
		} else {
			current, err := homeboxRequest(ctx, e.client, baseURL, auth, secret, http.MethodGet, "entities/"+providers.JSEncode(id), nil, nil, nil)
			if err != nil {
				return nil, err
			}
			currentObject, _ := current.(map[string]any)
			payload := homeboxMergeEntity(currentObject, req.Input)
			method, path = http.MethodPut, "entities/"+providers.JSEncode(id)
			body = payload
		}
	case "delete_entity":
		id, err := providers.ProviderInputString(req.Input, "entityId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "entities/"+providers.JSEncode(id)
	case "list_entity_types":
		path = "entity-types"
	case "create_entity_type":
		method, path = http.MethodPost, "entity-types"
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		payload := map[string]any{"name": name}
		homeboxCopyFields(req.Input, payload, "description", "icon", "isLocation")
		body = payload
	case "delete_entity_type":
		id, err := providers.ProviderInputString(req.Input, "entityTypeId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "entity-types/"+providers.JSEncode(id)
	case "list_tags":
		path = "tags"
	case "create_tag":
		method, path = http.MethodPost, "tags"
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		payload := map[string]any{"name": name}
		homeboxCopyFields(req.Input, payload, "description", "color", "icon", "parentId")
		body = payload
	case "delete_tag":
		id, err := providers.ProviderInputString(req.Input, "tagId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "tags/"+providers.JSEncode(id)
	case "get_group_statistics":
		path = "groups/statistics"
	case "add_entity_attachment":
		id, err := providers.ProviderInputString(req.Input, "entityId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "entities/"+providers.JSEncode(id)+"/attachments"
		fileRef, err := providers.RequiredObject(req.Input, "file")
		if err != nil {
			return nil, err
		}
		content, _ := fileRef["contentBase64"].(string)
		if content == "" {
			if text, ok := fileRef["content"].(string); ok {
				content = text
			}
		}
		if content == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "file.contentBase64 is required for the attachment.")
		}
		bytes, err := base64.StdEncoding.DecodeString(content)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "file.contentBase64 is not valid base64.")
		}
		name := providers.ProviderOptionalString(fileRef, "name")
		if value := providers.ProviderOptionalString(req.Input, "name"); value != "" {
			name = value
		}
		if name == "" {
			name = "attachment"
		}
		mimeType := providers.ProviderOptionalString(fileRef, "mimeType")
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		parts := []providers.MultipartPart{{
			Name: "file", FileName: name, ContentType: mimeType, Content: bytes,
		}, {Name: "name", Content: []byte(name)}}
		if value := providers.ProviderOptionalString(req.Input, "type"); value != "" {
			parts = append(parts, providers.MultipartPart{Name: "type", Content: []byte(value)})
		}
		if value, ok, err := providers.OptionalBool(req.Input, "primary"); err != nil {
			return nil, err
		} else if ok {
			parts = append(parts, providers.MultipartPart{Name: "primary", Content: []byte(strconv.FormatBool(value))})
		}
		multipart = &providers.MultipartBody{Parts: parts}
	case "get_maintenance_log":
		id, err := providers.ProviderInputString(req.Input, "entityId")
		if err != nil {
			return nil, err
		}
		path = "entities/" + providers.JSEncode(id) + "/maintenance"
		providers.SetQueryString(query, "status", providers.ProviderOptionalString(req.Input, "status"))
	case "add_maintenance_entry":
		id, err := providers.ProviderInputString(req.Input, "entityId")
		if err != nil {
			return nil, err
		}
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "entities/"+providers.JSEncode(id)+"/maintenance"
		payload := map[string]any{"name": name}
		homeboxCopyFields(req.Input, payload, "completedDate", "scheduledDate", "description", "cost")
		body = payload
	case "list_custom_field_names":
		path = "entities/fields"
	case "list_custom_field_values":
		field, err := providers.ProviderInputString(req.Input, "field")
		if err != nil {
			return nil, err
		}
		path = "entities/fields/values"
		query.Set("field", field)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	payload, err := homeboxRequest(ctx, e.client, baseURL, auth, secret, method, path, query, body, multipart)
	if err != nil {
		return nil, redact(err)
	}
	return homeboxNormalize(action, payload)
}

func homeboxCredential(credentials string) (string, string, error) {
	var raw struct {
		Base   string            `json:"baseUrl"`
		Values map[string]string `json:"values"`
	}
	if err := json.Unmarshal([]byte(credentials), &raw); err != nil {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The HomeBox Connection credential must be JSON with an apiKey.")
	}
	base := raw.Base
	if base == "" {
		base = raw.Values["baseUrl"]
	}
	if strings.TrimSpace(base) == "" {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The HomeBox Connection credential needs a baseUrl.")
	}
	parsed, err := url.Parse(strings.TrimSpace(base))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The HomeBox Connection baseUrl must be a clean HTTP(S) instance root URL.")
	}
	if !providers.AllowPrivateNetwork() {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The HomeBox Connection baseUrl host is not allowed.")
		}
	}
	path := strings.TrimRight(parsed.Path, "/")
	for _, suffix := range []string{"/api/v1", "/api"} {
		if strings.HasSuffix(strings.ToLower(path), suffix) {
			path = path[:len(path)-len(suffix)]
			break
		}
	}
	parsed.Path, parsed.RawPath = path, ""
	return "", strings.TrimRight(parsed.String(), "/"), nil
}

func homeboxRequest(ctx context.Context, client *http.Client, baseURL string, auth providers.APIKeyAuth, secret, method, path string, query url.Values, body any, multipart *providers.MultipartBody) (any, error) {
	target := strings.TrimRight(baseURL, "/") + "/api/v1/" + strings.TrimPrefix(path, "/")
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	call := providers.ProviderCall{Method: method, URL: target, Body: body, Multipart: multipart, Headers: headers}
	raw, status, err := providers.DoProviderCall(ctx, client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.APIKeyErrorMessage(raw, status)), secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	return value, nil
}

func homeboxCopyFields(input, payload map[string]any, keys ...string) {
	for _, key := range keys {
		if value, exists := input[key]; exists && value != nil {
			payload[key] = value
		}
	}
}

func homeboxMergeEntity(current map[string]any, input map[string]any) map[string]any {
	record := current
	if record == nil {
		record = map[string]any{}
	}
	body := map[string]any{
		"name":            homeboxString(input, current, "name"),
		"assetId":         homeboxString(nil, current, "assetId"),
		"description":     homeboxString(input, current, "description"),
		"quantity":        homeboxInt(input, current, "quantity"),
		"serialNumber":    homeboxString(input, current, "serialNumber"),
		"modelNumber":     homeboxString(input, current, "modelNumber"),
		"manufacturer":    homeboxString(input, current, "manufacturer"),
		"warrantyExpires": homeboxString(input, current, "warrantyExpires"),
		"warrantyDetails": homeboxString(input, current, "warrantyDetails"),
		"purchaseDate":    homeboxString(input, current, "purchaseDate"),
		"purchaseFrom":    homeboxString(input, current, "purchaseFrom"),
		"purchasePrice":   homeboxNumber(input, current, "purchasePrice"),
		"soldDate":        homeboxString(input, current, "soldDate"),
		"soldTo":          homeboxString(input, current, "soldTo"),
		"soldPrice":       homeboxNumber(input, current, "soldPrice"),
		"soldNotes":       homeboxString(input, current, "soldNotes"),
		"notes":           homeboxString(input, current, "notes"),
	}
	for _, key := range []string{"insured", "archived", "lifetimeWarranty", "syncChildEntityLocations"} {
		body[key] = homeboxBool(input, current, key)
	}
	if tags, ok := input["tagIds"].([]any); ok {
		body["tagIds"] = tags
	} else if list, ok := current["tags"].([]any); ok {
		ids := []string{}
		for _, item := range list {
			if tag, ok := item.(map[string]any); ok {
				if id, ok := tag["id"].(string); ok {
					ids = append(ids, id)
				}
			}
		}
		body["tagIds"] = ids
	} else {
		body["tagIds"] = []string{}
	}
	if fields, ok := input["fields"].([]any); ok {
		body["fields"] = fields
	} else if fields, ok := record["fields"].([]any); ok {
		body["fields"] = fields
	} else {
		body["fields"] = []any{}
	}
	if id := homeboxString(input, record, "entityTypeId"); id != "" {
		body["entityTypeId"] = id
	}
	if input["parentId"] == nil {
		if id := homeboxString(nil, record, "parent.id"); id != "" {
			body["parentId"] = id
		}
	} else if id := homeboxString(input, nil, "parentId"); id != "" {
		body["parentId"] = id
	}

	return body
}

func homeboxString(input, current map[string]any, key string) string {
	if input != nil {
		switch typed := input[key].(type) {
		case string:
			return typed
		case nil:
		default:
			return ""
		}
	}
	if current != nil {
		if value, ok := current[key].(string); ok {
			return value
		}
		if key == "parent.id" {
			if parent, ok := current["parent"].(map[string]any); ok {
				if id, ok := parent["id"].(string); ok {
					return id
				}
			}
		}
	}

	return ""
}

func homeboxInt(input, current map[string]any, key string) float64 {
	if input != nil {
		if value, _, err := providers.ProviderOptionalInt(input, key); err == nil {
			return float64(value)
		}
	}
	if current != nil {
		if value, ok := current[key].(float64); ok {
			return value
		}
	}

	return 0
}

func homeboxNumber(input, current map[string]any, key string) float64 {
	if input != nil {
		if value, ok, _ := providers.ProviderOptionalNumber(input, key); ok {
			return value
		}
	}
	if current != nil {
		if value, ok := current[key].(float64); ok {
			return value
		}
	}

	return 0
}

func homeboxBool(input, current map[string]any, key string) bool {
	if input != nil {
		if value, ok, err := providers.OptionalBool(input, key); err == nil && ok {
			return value
		}
	}
	if current != nil {
		if value, ok := current[key].(bool); ok {
			return value
		}
	}

	return false
}

func homeboxNormalize(action string, payload any) (any, error) {
	switch action {
	case "get_status":
		object, _ := payload.(map[string]any)
		if object == nil {
			object = map[string]any{}
		}
		return map[string]any{"summary": object}, nil
	case "list_entities":
		object, _ := payload.(map[string]any)
		if object == nil {
			object = map[string]any{}
		}
		items, _ := object["items"].([]any)
		if items == nil {
			items = []any{}
		}
		page := 1
		if value, ok := providers.ProviderInteger(object["page"]); ok && value > 0 {
			page = value
		}
		return map[string]any{
			"items": items, "page": page,
			"pageSize": homeboxFieldInt(object, "pageSize"), "total": homeboxFieldInt(object, "total"),
		}, nil
	case "get_entity", "create_entity", "update_entity", "add_entity_attachment":
		object, _ := payload.(map[string]any)
		if object == nil {
			object = map[string]any{}
		}
		return map[string]any{"entity": object}, nil
	case "list_entity_types", "list_tags", "get_maintenance_log":
		items, _ := payload.([]any)
		if items == nil {
			items = []any{}
		}
		key := map[string]string{
			"list_entity_types": "entityTypes", "list_tags": "tags", "get_maintenance_log": "entries",
		}[action]
		return map[string]any{key: items}, nil
	case "create_entity_type", "create_tag", "add_maintenance_entry":
		object, _ := payload.(map[string]any)
		if object == nil {
			object = map[string]any{}
		}
		key := map[string]string{"create_entity_type": "entityType", "create_tag": "tag", "add_maintenance_entry": "entry"}[action]
		return map[string]any{key: object}, nil
	case "get_group_statistics":
		object, _ := payload.(map[string]any)
		if object == nil {
			object = map[string]any{}
		}
		return map[string]any{"statistics": object}, nil
	case "list_custom_field_names", "list_custom_field_values":
		items, _ := payload.([]any)
		if items == nil {
			items = []any{}
		}
		key := map[string]string{"list_custom_field_names": "names", "list_custom_field_values": "values"}[action]
		return map[string]any{key: items}, nil
	default:
		return map[string]any{"deleted": true}, nil
	}
}

func homeboxFieldInt(object map[string]any, key string) int {
	value, _ := providers.ProviderInteger(object[key])
	return value
}
