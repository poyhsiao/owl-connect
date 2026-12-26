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

const pandadocAPIBaseURL = "https://api.pandadoc.com"

type pandadocExecutor struct {
	client      *http.Client
	baseURL     string
	readTransit providers.TransitReader
}

func NewPandadocExecutor(readTransit providers.TransitReader) *pandadocExecutor {
	return &pandadocExecutor{client: http.DefaultClient, baseURL: pandadocAPIBaseURL, readTransit: readTransit}
}

type pandadocRoute struct {
	method   string
	path     string
	pathKey  string
	suffix   string
	rawQuery string
	query    []string
	arrays   []string
	bodyKeys []string
	required []string
}

var pandadocRoutes = map[string]pandadocRoute{
	"pandadoc.list_contacts": {
		path: "/public/v1/contacts", query: []string{"email"},
	},
	"pandadoc.create_or_update_contact": {
		path: "/public/v1/contacts", required: []string{"email"},
		bodyKeys: []string{"email", "first_name", "last_name", "company", "phone", "job_title", "state", "city", "country", "postal_code", "street_address"},
	},
	"pandadoc.delete_contact": {
		method: http.MethodDelete, path: "/public/v1/contacts/", pathKey: "contact_id", required: []string{"contact_id"},
	},
	"pandadoc.list_templates": {
		path: "/public/v1/templates", query: []string{"q", "id", "page", "count", "shared", "deleted", "folder_uuid"},
		arrays: []string{"fields", "tag"},
	},
	"pandadoc.get_template_details": {
		path: "/public/v1/templates/", pathKey: "template_id", suffix: "/details", required: []string{"template_id"},
	},
	"pandadoc.create_template": {
		method: http.MethodPost, path: "/public/v1/templates", required: []string{"name"},
		bodyKeys: []string{"name", "description", "tags", "content"},
	},
	"pandadoc.delete_template": {
		method: http.MethodDelete, path: "/public/v1/templates/", pathKey: "template_id", required: []string{"template_id"},
	},
	"pandadoc.list_document_folders": {
		path: "/public/v1/documents/folders", query: []string{"page", "count", "parent_uuid"},
	},
	"pandadoc.create_folder": {
		method: http.MethodPost, path: "/public/v1/documents/folders", required: []string{"name"},
		bodyKeys: []string{"name", "parent_uuid"},
	},
	"pandadoc.create_document_from_file": {
		method: http.MethodPost, path: "/public/v1/documents", rawQuery: "upload", required: []string{"name", "file"},
	},
	"pandadoc.get_document_details": {
		path: "/public/v1/documents/", pathKey: "document_id", suffix: "/details", required: []string{"document_id"},
	},
	"pandadoc.create_webhook": {
		method: http.MethodPost, path: "/public/v1/webhook-subscriptions",
		bodyKeys: []string{"name", "url", "triggers"},
	},
	"pandadoc.create_document_attachment": {
		method: http.MethodPost, path: "/public/v1/documents/", pathKey: "document_id", suffix: "/attachments",
		required: []string{"document_id", "file"},
	},
}

func (e *pandadocExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := pandadocRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "PandaDoc", providers.APIKeyHeader("Authorization", "API-Key "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, name := range route.required {
		if name == "file" {
			if _, ok := input["file"].(map[string]any); !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "file must be an object with a fileId.")
			}
			continue
		}
		if _, err := providers.ProviderInputString(input, name); err != nil {
			return nil, err
		}
	}
	path := route.path
	if route.pathKey != "" {
		id, err := providers.ProviderInputString(input, route.pathKey)
		if err != nil {
			return nil, err
		}
		path += providers.JSEncode(id)
	}
	path += route.suffix
	var call providers.ProviderCall
	call.Method = route.method
	if call.Method == "" {
		call.Method = http.MethodGet
	}
	call.URL = e.baseURL + path
	call.Headers = map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"}
	if route.rawQuery != "" {
		call.URL += "?" + route.rawQuery
	}
	query := url.Values{}
	for _, key := range route.query {
		if value, present := input[key]; present && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.arrays {
		if items, _, err := providers.ProviderStringList(input, key); err == nil {
			for _, item := range items {
				query.Add(key, item)
			}
		}
	}
	if len(query) > 0 && route.rawQuery == "" {
		call.URL += "?" + query.Encode()
	}
	switch req.ActionID {
	case "pandadoc.create_or_update_contact":
		email := providers.ProviderOptionalString(input, "email")
		existingID, err := e.findContactID(ctx, call, secret, email)
		if err != nil {
			return nil, err
		}
		if existingID != "" {
			call.Method = http.MethodPatch
			call.URL = e.baseURL + "/public/v1/contacts/" + providers.JSEncode(existingID)
		} else {
			call.Method = http.MethodPost
		}
		call.Body = pandadocBody(input, route.bodyKeys)
		call.Headers["content-type"] = "application/json"
	case "pandadoc.create_template":
		_, hasContent := input["content"]
		file, hasFile := input["file"].(map[string]any)
		if hasContent == hasFile {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Exactly one of content or file is required.")
		}
		if hasFile {
			part, err := e.readFilePart(ctx, req, file)
			if err != nil {
				return nil, err
			}
			call.URL += "?upload"
			call.Multipart = &providers.MultipartBody{Parts: []providers.MultipartPart{
				part,
				{Name: "data", Content: []byte(pandadocJSONData(map[string]any{
					"name": input["name"], "description": input["description"], "tags": input["tags"],
				}))},
			}}
		} else {
			call.Body = pandadocBody(input, route.bodyKeys)
			call.Headers["content-type"] = "application/json"
		}
	case "pandadoc.create_document_from_file":
		file, _ := input["file"].(map[string]any)
		part, err := e.readFilePart(ctx, req, file)
		if err != nil {
			return nil, err
		}
		call.Multipart = &providers.MultipartBody{Parts: []providers.MultipartPart{
			part,
			{Name: "data", Content: []byte(pandadocJSONData(map[string]any{
				"name": input["name"], "recipients": input["recipients"], "tokens": input["tokens"],
				"fields": input["fields"], "metadata": input["metadata"], "tags": input["tags"],
				"folder_uuid": input["folder_uuid"],
			}))},
		}}
	case "pandadoc.create_document_attachment":
		file, _ := input["file"].(map[string]any)
		part, err := e.readFilePart(ctx, req, file)
		if err != nil {
			return nil, err
		}
		call.Multipart = &providers.MultipartBody{Parts: []providers.MultipartPart{part}}
	case "pandadoc.delete_contact", "pandadoc.delete_template", "pandadoc.create_folder", "pandadoc.create_webhook":
		call.Body = pandadocBody(input, route.bodyKeys)
		if call.Body != nil {
			call.Headers["content-type"] = "application/json"
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(pandadocStatusError(status, providers.ProviderErrorMessage(payload)), secret)
	}
	record, _ := payload.(map[string]any)
	switch req.ActionID {
	case "pandadoc.list_contacts":
		if record == nil {
			record = map[string]any{}
		}
		results, _ := record["results"].([]any)
		if results == nil {
			results = []any{}
		}
		return map[string]any{"results": results}, nil
	case "pandadoc.delete_contact":
		return map[string]any{"success": true}, nil
	case "pandadoc.delete_template":
		statusText := "deleted"
		message := "Template deleted successfully."
		if record != nil {
			if text := providers.ProviderOptionalString(record, "status"); text != "" {
				statusText = text
			}
			if text := providers.ProviderOptionalString(record, "message"); text != "" {
				message = text
			}
		}
		return map[string]any{"status": statusText, "message": message}, nil
	case "pandadoc.list_templates", "pandadoc.list_document_folders":
		if record == nil {
			record = map[string]any{}
		}
		result := map[string]any{"results": providers.ProviderNullableArray(record["results"])}
		for _, key := range []string{"count", "next", "previous"} {
			result[key] = record[key]
		}
		return result, nil
	}
	if record == nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "PandaDoc returned an invalid JSON payload."), secret)
	}

	return record, nil
}

func (e *pandadocExecutor) findContactID(ctx context.Context, call providers.ProviderCall, secret, email string) (string, error) {
	target := e.baseURL + "/public/v1/contacts"
	if email != "" {
		target += "?email=" + url.QueryEscape(email)
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target, Headers: call.Headers,
	})
	if err != nil {
		return "", providers.ProviderRedactAll(err, secret)
	}
	if status < 200 || status >= 300 {
		return "", providers.ProviderRedactError(pandadocStatusError(status, providers.ProviderErrorMessage(raw)), secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	record, _ := payload.(map[string]any)
	if record == nil {
		return "", nil
	}
	results, _ := record["results"].([]any)
	for _, item := range results {
		contact, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if strings.EqualFold(providers.ProviderOptionalString(contact, "email"), email) {
			id := providers.ProviderOptionalString(contact, "id")
			if id != "" {
				return id, nil
			}
		}
	}

	return "", nil
}

func (e *pandadocExecutor) readFilePart(ctx context.Context, req contract.ExecuteRequest, file map[string]any) (providers.MultipartPart, error) {
	if e.readTransit == nil {
		return providers.MultipartPart{}, contract.Errorf(contract.ErrInvalidInput, "Transit file storage is not enabled.")
	}
	if req.Token == nil {
		return providers.MultipartPart{}, contract.Errorf(contract.ErrInvalidInput, "file uploads require an execution token.")
	}
	fileID := providers.ProviderOptionalString(file, "fileId")
	if fileID == "" {
		fileID = providers.ProviderStringValue(file["fileId"])
	}
	id, err := strconv.ParseInt(strings.TrimSpace(fileID), 10, 64)
	if err != nil || id < 1 {
		return providers.MultipartPart{}, contract.Errorf(contract.ErrInvalidInput, "file.fileId must be a positive integer.")
	}
	record, content, err := e.readTransit(ctx, req.Token, id)
	if err != nil {
		return providers.MultipartPart{}, err
	}
	filename := providers.ProviderOptionalString(file, "name")
	if filename == "" && record != nil {
		filename = record.Filename
	}
	if filename == "" {
		filename = "upload"
	}
	mimeType := providers.ProviderOptionalString(file, "mimeType")
	if mimeType == "" && record != nil && record.Mime != nil {
		mimeType = *record.Mime
	}

	return providers.MultipartPart{Name: "file", FileName: filename, ContentType: mimeType, Content: content}, nil
}

func pandadocBody(input map[string]any, keys []string) map[string]any {
	body := map[string]any{}
	for _, key := range keys {
		if value, present := input[key]; present && value != nil {
			body[key] = value
		}
	}
	if len(body) == 0 {
		return nil
	}

	return body
}

func pandadocJSONData(values map[string]any) string {
	compact := map[string]any{}
	for key, value := range values {
		if value != nil {
			compact[key] = value
		}
	}
	raw, _ := json.Marshal(compact)

	return string(raw)
}

func pandadocStatusError(status int, message string) error {
	if status == http.StatusBadRequest || status == http.StatusNotFound {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}
