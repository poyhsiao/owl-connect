package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const triliumMaxTextBytes = 10 << 20
const triliumMaxAttachmentBytes = 20 << 20

type triliumCredential struct {
	APIKey  string `json:"apiKey"`
	BaseURL string `json:"baseUrl"`
}

type triliumExecutor struct {
	client              *http.Client
	AllowPrivateNetwork bool
}

func NewTriliumExecutor() *triliumExecutor {
	return &triliumExecutor{client: http.DefaultClient, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

func (e *triliumExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, baseURL, err := e.resolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	action := strings.TrimPrefix(req.ActionID, "trilium.")
	switch action {
	case "search_notes":
		return e.json(ctx, credential, baseURL, http.MethodGet, "notes", triliumQuery(input,
			"search", "fastSearch", "includeArchivedNotes", "ancestorNoteId", "ancestorDepth",
			"orderBy", "orderDirection", "limit", "debug"), nil, func(payload any) (any, error) {
			record, err := triliumObject(payload, "search notes")
			if err != nil {
				return nil, err
			}
			items, err := triliumObjectArray(record["results"], "search notes")
			if err != nil {
				return nil, err
			}
			debugInfo := record["debugInfo"]
			if debugInfo == nil {
				debugInfo = map[string]any{}
			}
			return map[string]any{"notes": items, "debugInfo": debugInfo}, nil
		})
	case "create_note":
		return e.json(ctx, credential, baseURL, http.MethodPost, "create-note", nil, triliumBody(input,
			"parentNoteId", "title", "type", "content", "mime", "notePosition", "prefix",
			"isExpanded", "noteId", "dateCreated", "utcDateCreated"), func(payload any) (any, error) {
			record, err := triliumObject(payload, "create note")
			if err != nil {
				return nil, err
			}
			note, err := triliumObject(record["note"], "create note")
			if err != nil {
				return nil, err
			}
			branch, err := triliumObject(record["branch"], "create note")
			if err != nil {
				return nil, err
			}
			return map[string]any{"note": note, "branch": branch}, nil
		})
	case "get_note", "update_note", "delete_note", "get_note_content", "update_note_content",
		"create_branch", "get_branch", "update_branch", "delete_branch",
		"create_attribute", "get_attribute", "update_attribute", "delete_attribute",
		"list_note_attachments", "upload_attachment", "get_attachment", "update_attachment", "delete_attachment":
		return e.entityAction(ctx, credential, baseURL, action, input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *triliumExecutor) entityAction(ctx context.Context, credential triliumCredential, baseURL, action string, input map[string]any) (any, error) {
	switch action {
	case "get_note":
		id, err := providers.ProviderInputString(input, "noteId")
		if err != nil {
			return nil, err
		}
		return e.json(ctx, credential, baseURL, http.MethodGet, triliumEntityPath("notes", id), nil, nil,
			func(payload any) (any, error) {
				note, err := triliumObject(payload, "get note")
				if err != nil {
					return nil, err
				}
				return map[string]any{"note": note}, nil
			})
	case "update_note":
		id, err := providers.ProviderInputString(input, "noteId")
		if err != nil {
			return nil, err
		}
		if err := triliumRequireAny(input, "title", "type", "mime", "dateCreated", "utcDateCreated"); err != nil {
			return nil, err
		}
		return e.json(ctx, credential, baseURL, http.MethodPatch, triliumEntityPath("notes", id), nil,
			triliumBody(input, "title", "type", "mime", "dateCreated", "utcDateCreated"),
			func(payload any) (any, error) {
				note, err := triliumObject(payload, "update note")
				if err != nil {
					return nil, err
				}
				return map[string]any{"note": note}, nil
			})
	case "delete_note":
		id, err := providers.ProviderInputString(input, "noteId")
		if err != nil {
			return nil, err
		}
		if _, _, err := e.raw(ctx, credential, baseURL, http.MethodDelete, triliumEntityPath("notes", id), nil, nil, ""); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": true, "noteId": id}, nil
	case "get_note_content":
		id, err := providers.ProviderInputString(input, "noteId")
		if err != nil {
			return nil, err
		}
		raw, header, err := e.raw(ctx, credential, baseURL, http.MethodGet, triliumEntityPath("notes", id)+"/content", nil, nil, "text/*, application/json, application/xml")
		if err != nil {
			return nil, err
		}
		mimeType := strings.TrimSpace(strings.SplitN(header.Get("content-type"), ";", 2)[0])
		if mimeType == "" {
			mimeType = "text/plain"
		}
		if !triliumIsTextMime(mimeType) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "note %s has binary content type %s; use the Trilium proxy for binary content", id, mimeType)
		}
		return map[string]any{"noteId": id, "content": string(raw), "mimeType": mimeType}, nil
	case "update_note_content":
		id, err := providers.ProviderInputString(input, "noteId")
		if err != nil {
			return nil, err
		}
		contentText, ok := input["content"].(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "content is required.")
		}
		if _, _, err := e.raw(ctx, credential, baseURL, http.MethodPut, triliumEntityPath("notes", id)+"/content", []byte(contentText),
			map[string]string{"content-type": "text/plain; charset=utf-8"}, ""); err != nil {
			return nil, err
		}
		return map[string]any{"updated": true, "noteId": id}, nil
	case "create_branch":
		return e.json(ctx, credential, baseURL, http.MethodPost, "branches", nil, triliumBody(input,
			"noteId", "parentNoteId", "notePosition", "prefix", "isExpanded"),
			func(payload any) (any, error) {
				branch, err := triliumObject(payload, "create branch")
				if err != nil {
					return nil, err
				}
				return map[string]any{"branch": branch}, nil
			})
	case "get_branch", "get_attribute", "get_attachment":
		collection, key, label := triliumEntitySpec(action)
		id, err := providers.ProviderInputString(input, key)
		if err != nil {
			return nil, err
		}
		return e.json(ctx, credential, baseURL, http.MethodGet, triliumEntityPath(collection, id), nil, nil,
			func(payload any) (any, error) {
				object, err := triliumObject(payload, label)
				if err != nil {
					return nil, err
				}
				return map[string]any{triliumSingular(collection): object}, nil
			})
	case "update_branch":
		id, err := providers.ProviderInputString(input, "branchId")
		if err != nil {
			return nil, err
		}
		if err := triliumRequireAny(input, "notePosition", "prefix", "isExpanded"); err != nil {
			return nil, err
		}
		return e.json(ctx, credential, baseURL, http.MethodPatch, triliumEntityPath("branches", id), nil,
			triliumBody(input, "notePosition", "prefix", "isExpanded"), triliumSingleObject("update branch", "branch"))
	case "delete_branch", "delete_attribute", "delete_attachment":
		collection, key, _ := triliumEntitySpec(action)
		id, err := providers.ProviderInputString(input, key)
		if err != nil {
			return nil, err
		}
		if _, _, err := e.raw(ctx, credential, baseURL, http.MethodDelete, triliumEntityPath(collection, id), nil, nil, ""); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": true, key: id}, nil
	case "create_attribute":
		if input["type"] == "relation" {
			value, _ := input["value"].(string)
			if value == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "A relation attribute requires a target note id in value.")
			}
		}
		return e.json(ctx, credential, baseURL, http.MethodPost, "attributes", nil, triliumBody(input,
			"attributeId", "noteId", "type", "name", "value", "position", "isInheritable"),
			triliumSingleObject("create attribute", "attribute"))
	case "update_attribute":
		id, err := providers.ProviderInputString(input, "attributeId")
		if err != nil {
			return nil, err
		}
		if err := triliumRequireAny(input, "value", "position"); err != nil {
			return nil, err
		}
		return e.json(ctx, credential, baseURL, http.MethodPatch, triliumEntityPath("attributes", id), nil,
			triliumBody(input, "value", "position"), triliumSingleObject("update attribute", "attribute"))
	case "list_note_attachments":
		id, err := providers.ProviderInputString(input, "noteId")
		if err != nil {
			return nil, err
		}
		return e.json(ctx, credential, baseURL, http.MethodGet, triliumEntityPath("notes", id)+"/attachments", nil, nil,
			func(payload any) (any, error) {
				items, err := triliumObjectArray(payload, "list note attachments")
				if err != nil {
					return nil, err
				}
				return map[string]any{"attachments": items}, nil
			})
	case "update_attachment":
		id, err := providers.ProviderInputString(input, "attachmentId")
		if err != nil {
			return nil, err
		}
		if err := triliumRequireAny(input, "role", "mime", "title", "position"); err != nil {
			return nil, err
		}
		return e.json(ctx, credential, baseURL, http.MethodPatch, triliumEntityPath("attachments", id), nil,
			triliumBody(input, "role", "mime", "title", "position"), triliumSingleObject("update attachment", "attachment"))
	case "upload_attachment":
		return e.uploadAttachment(ctx, credential, baseURL, input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action trilium.%s is not supported.", action)
	}
}

func (e *triliumExecutor) uploadAttachment(ctx context.Context, credential triliumCredential, baseURL string, input map[string]any) (any, error) {
	ownerID, err := providers.ProviderInputString(input, "ownerId")
	if err != nil {
		return nil, err
	}
	fileURL, err := providers.ProviderInputString(input, "fileUrl")
	if err != nil {
		return nil, err
	}
	parsed, err := url.Parse(fileURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "fileUrl must be an absolute http(s) URL.")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "fileUrl must not target a private address.")
		}
	}
	source, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: parsed.String(), MaxResponseBytes: triliumMaxAttachmentBytes,
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "failed to fetch fileUrl: %d.", status)
	}
	mimeType := providers.ProviderOptionalString(input, "mime")
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	body := triliumBody(map[string]any{
		"ownerId": ownerID, "role": input["role"], "mime": mimeType,
		"title": input["title"], "position": input["position"],
	}, "ownerId", "role", "mime", "title", "position")
	created, err := e.json(ctx, credential, baseURL, http.MethodPost, "attachments", nil, body,
		triliumSingleObject("create attachment", "attachment"))
	if err != nil {
		return nil, err
	}
	attachmentID, ok := created.(map[string]any)["attachment"].(map[string]any)["attachmentId"].(string)
	if !ok || attachmentID == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Trilium response did not include attachmentId.")
	}
	if _, _, err := e.raw(ctx, credential, baseURL, http.MethodPut, triliumEntityPath("attachments", attachmentID)+"/content",
		source, map[string]string{"content-type": mimeType}, ""); err != nil {
		_, _, _ = e.raw(ctx, credential, baseURL, http.MethodDelete, triliumEntityPath("attachments", attachmentID), nil, nil, "")
		return nil, err
	}
	return e.json(ctx, credential, baseURL, http.MethodGet, triliumEntityPath("attachments", attachmentID), nil, nil,
		triliumSingleObject("get uploaded attachment", "attachment"))
}

func (e *triliumExecutor) resolveCredential(credentials string) (triliumCredential, string, error) {
	var credential triliumCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return credential, "", contract.Errorf(contract.ErrCredentialInvalid, "The Trilium Connection credential must be JSON with an apiKey and baseUrl.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	if credential.APIKey == "" {
		return credential, "", contract.Errorf(contract.ErrCredentialInvalid, "The Trilium Connection credential requires an apiKey.")
	}
	baseURL, err := triliumNormalizeBaseURL(credential.BaseURL, e.AllowPrivateNetwork)
	if err != nil {
		return credential, "", contract.Errorf(contract.ErrCredentialInvalid, "%s", err.Error())
	}
	return credential, baseURL, nil
}

func (e *triliumExecutor) json(ctx context.Context, credential triliumCredential, baseURL, method, path string, query url.Values, body any, transform func(any) (any, error)) (any, error) {
	var encoded []byte
	if body != nil {
		var err error
		encoded, err = json.Marshal(body)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Trilium request body could not be encoded.")
		}
	}
	target := path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, _, err := e.raw(ctx, credential, baseURL, method, target, encoded, nil, "")
	if err != nil {
		return nil, err
	}
	var payload any
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Trilium %s returned invalid JSON.", path)
		}
	}
	if transform != nil {
		return transform(payload)
	}
	return payload, nil
}

func (e *triliumExecutor) raw(ctx context.Context, credential triliumCredential, baseURL, method, path string, body []byte, headers map[string]string, accept string) ([]byte, http.Header, error) {
	target := strings.TrimRight(baseURL, "/") + "/" + strings.TrimLeft(path, "/")
	callHeaders := map[string]string{
		"accept":        "application/json",
		"authorization": "Bearer " + credential.APIKey,
		"user-agent":    providers.ProviderUserAgent,
	}
	if accept != "" {
		callHeaders["accept"] = accept
	}
	for key, value := range headers {
		callHeaders[key] = value
	}
	call := providers.ProviderCall{
		Method:           method,
		URL:              target,
		Headers:          callHeaders,
		MaxResponseBytes: triliumMaxTextBytes,
	}
	if body != nil {
		call.RawBody = string(body)
		if _, ok := callHeaders["content-type"]; !ok {
			callHeaders["content-type"] = "application/json"
		}
	}
	var responseHeader http.Header
	call.ResponseHeader = &responseHeader
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	if status < 200 || status >= 300 {
		return nil, nil, providers.ProviderRedactError(triliumStatusError(status, raw), credential.APIKey)
	}
	return raw, responseHeader, nil
}

func triliumStatusError(status int, raw []byte) error {
	message := "Trilium request failed"
	var record map[string]any
	if json.Unmarshal(raw, &record) == nil {
		if text, ok := record["message"].(string); ok && strings.TrimSpace(text) != "" {
			message = strings.TrimSpace(text)
		}
	} else if text := strings.TrimSpace(string(raw)); text != "" {
		message = text
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status == http.StatusBadRequest || status == http.StatusForbidden || status == http.StatusNotFound ||
		status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func triliumNormalizeBaseURL(raw string, allowPrivate bool) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "baseUrl is required.")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must be an absolute http(s) URL.")
	}
	if parsed.User != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must not include username or password.")
	}
	if !allowPrivate {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must not target a private address.")
		}
	}
	parsed.RawQuery = ""
	parsed.Fragment = ""
	path := strings.TrimRight(parsed.Path, "/")
	if strings.HasSuffix(path, "/etapi") {
		path += "/"
	} else {
		path += "/etapi/"
	}
	parsed.Path = path
	return parsed.String(), nil
}

func triliumEntityPath(collection, id string) string {
	return collection + "/" + providers.JSEncode(id)
}

func triliumQuery(input map[string]any, keys ...string) url.Values {
	query := url.Values{}
	for _, key := range keys {
		if value := input[key]; value != nil {
			query.Set(key, providers.ProviderQueryString(value))
		}
	}
	return query
}

func triliumBody(input map[string]any, keys ...string) map[string]any {
	body := map[string]any{}
	for _, key := range keys {
		if value, ok := input[key]; ok && value != nil {
			body[key] = value
		}
	}
	return body
}

func triliumRequireAny(input map[string]any, keys ...string) error {
	for _, key := range keys {
		if _, ok := input[key]; ok {
			return nil
		}
	}
	return contract.Errorf(contract.ErrInvalidInput, "Provide at least one field to update.")
}

func triliumEntitySpec(action string) (collection, key, label string) {
	switch action {
	case "get_branch", "delete_branch":
		return "branches", "branchId", "get branch"
	case "get_attribute", "delete_attribute":
		return "attributes", "attributeId", "get attribute"
	default:
		return "attachments", "attachmentId", "get attachment"
	}
}

func triliumSingular(collection string) string {
	return strings.TrimSuffix(collection, "s")
}

func triliumSingleObject(label, key string) func(any) (any, error) {
	return func(payload any) (any, error) {
		object, err := triliumObject(payload, label)
		if err != nil {
			return nil, err
		}
		return map[string]any{key: object}, nil
	}
}

func triliumObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Trilium %s response did not include an object.", label)
	}
	return record, nil
}

func triliumObjectArray(payload any, label string) ([]any, error) {
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Trilium %s response did not include an array.", label)
	}
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Trilium %s response item must be an object.", label)
		}
	}
	return items, nil
}

func triliumIsTextMime(mimeType string) bool {
	value := strings.ToLower(mimeType)
	return strings.HasPrefix(value, "text/") || value == "application/json" || value == "application/javascript" ||
		value == "application/xml" || strings.HasSuffix(value, "+json") || strings.HasSuffix(value, "+xml")
}
