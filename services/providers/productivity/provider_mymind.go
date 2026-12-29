package productivity

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	mymindAPIBaseURL = "https://api.mymind.com"
	mymindTokenTTL   = 300
	mymindMarkdown   = "text/markdown"
)

type mymindCredential struct {
	KeyID     string `json:"keyId"`
	KeySecret string `json:"keySecret"`
}

type mymindRoute struct {
	Method      string
	Path        string
	PathKeys    []string
	Query       map[string]string
	QueryArray  string
	QueryFlags  []string
	JSONFields  []string
	TextKey     string
	OutputKey   string
	OutputArray bool
	Acknowledge bool
}

var mymindRoutes = map[string]mymindRoute{
	"mymind.search_objects":           {Method: http.MethodGet, Path: "/search", Query: map[string]string{"q": "query", "limit": "limit", "semanticBoost": "semanticBoost", "similarTo": "similarTo"}, QueryFlags: []string{"semantic", "rerank"}},
	"mymind.list_objects":             {Method: http.MethodGet, Path: "/objects", Query: map[string]string{"q": "query", "spaceId": "spaceId", "similarTo": "similarTo", "limit": "limit"}, QueryArray: "objectIds", OutputKey: "objects", OutputArray: true},
	"mymind.get_object":               {Method: http.MethodGet, Path: "/objects/{objectId}", PathKeys: []string{"objectId"}},
	"mymind.get_object_content":       {Method: http.MethodGet, Path: "/objects/{objectId}/content", PathKeys: []string{"objectId"}},
	"mymind.save_url":                 {Method: http.MethodPost, Path: "/objects"},
	"mymind.create_note":              {Method: http.MethodPost, Path: "/objects"},
	"mymind.update_object":            {Method: http.MethodPatch, Path: "/objects/{objectId}", PathKeys: []string{"objectId"}, JSONFields: []string{"title", "summary", "completed"}, OutputKey: "objectId", Acknowledge: true},
	"mymind.update_object_content":    {Method: http.MethodPut, Path: "/objects/{objectId}/content", PathKeys: []string{"objectId"}, TextKey: "content", OutputKey: "objectId", Acknowledge: true},
	"mymind.delete_object":            {Method: http.MethodDelete, Path: "/objects/{objectId}", PathKeys: []string{"objectId"}, OutputKey: "objectId", Acknowledge: true},
	"mymind.restore_object":           {Method: http.MethodPost, Path: "/objects/{objectId}/restore", PathKeys: []string{"objectId"}, OutputKey: "objectId", Acknowledge: true},
	"mymind.pin_object":               {Method: http.MethodPost, Path: "/objects/{objectId}/pin", PathKeys: []string{"objectId"}, JSONFields: []string{"position"}, OutputKey: "objectId", Acknowledge: true},
	"mymind.unpin_object":             {Method: http.MethodDelete, Path: "/objects/{objectId}/pin", PathKeys: []string{"objectId"}, OutputKey: "objectId", Acknowledge: true},
	"mymind.create_object_note":       {Method: http.MethodPost, Path: "/objects/{objectId}/notes", PathKeys: []string{"objectId"}, TextKey: "content"},
	"mymind.update_object_note":       {Method: http.MethodPut, Path: "/objects/{objectId}/notes/{noteId}", PathKeys: []string{"objectId", "noteId"}, TextKey: "content", OutputKey: "noteId", Acknowledge: true},
	"mymind.delete_object_note":       {Method: http.MethodDelete, Path: "/objects/{objectId}/notes/{noteId}", PathKeys: []string{"objectId", "noteId"}, OutputKey: "noteId", Acknowledge: true},
	"mymind.list_tags":                {Method: http.MethodGet, Path: "/tags", Query: map[string]string{"limit": "limit"}, OutputKey: "tags", OutputArray: true},
	"mymind.add_object_tags":          {Method: http.MethodPost, Path: "/objects/{objectId}/tags", PathKeys: []string{"objectId"}, JSONFields: []string{"tags"}, OutputKey: "objectId", Acknowledge: true},
	"mymind.remove_object_tags":       {Method: http.MethodDelete, Path: "/objects/{objectId}/tags", PathKeys: []string{"objectId"}, JSONFields: []string{"tags"}, OutputKey: "objectId", Acknowledge: true},
	"mymind.list_spaces":              {Method: http.MethodGet, Path: "/spaces", OutputKey: "spaces", OutputArray: true},
	"mymind.get_space":                {Method: http.MethodGet, Path: "/spaces/{spaceId}", PathKeys: []string{"spaceId"}},
	"mymind.create_space":             {Method: http.MethodPost, Path: "/spaces", JSONFields: []string{"name", "color", "objectIds"}},
	"mymind.update_space":             {Method: http.MethodPatch, Path: "/spaces/{spaceId}", PathKeys: []string{"spaceId"}, JSONFields: []string{"name", "color"}},
	"mymind.delete_space":             {Method: http.MethodDelete, Path: "/spaces/{spaceId}", PathKeys: []string{"spaceId"}, OutputKey: "spaceId", Acknowledge: true},
	"mymind.add_object_to_space":      {Method: http.MethodPut, Path: "/spaces/{spaceId}/objects/{objectId}", PathKeys: []string{"spaceId", "objectId"}, OutputKey: "spaceId", Acknowledge: true},
	"mymind.remove_object_from_space": {Method: http.MethodDelete, Path: "/spaces/{spaceId}/objects/{objectId}", PathKeys: []string{"spaceId", "objectId"}, OutputKey: "spaceId", Acknowledge: true},
	"mymind.list_links":               {Method: http.MethodGet, Path: "/links", OutputKey: "links", OutputArray: true},
	"mymind.create_link":              {Method: http.MethodPost, Path: "/links", JSONFields: []string{"sourceId", "targetId"}},
	"mymind.delete_link":              {Method: http.MethodDelete, Path: "/links/{linkId}", PathKeys: []string{"linkId"}, OutputKey: "linkId", Acknowledge: true},
}

type mymindExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMymindExecutor() *mymindExecutor {
	return &mymindExecutor{client: http.DefaultClient, baseURL: mymindAPIBaseURL}
}

func (e *mymindExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := mymindRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var cred mymindCredential
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The mymind Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &cred); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The mymind Connection credential must be a JSON object.")
	}
	cred.KeyID = strings.TrimSpace(cred.KeyID)
	cred.KeySecret = strings.TrimSpace(cred.KeySecret)
	if cred.KeyID == "" || cred.KeySecret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "mymind needs keyId and keySecret.")
	}
	secretBytes, err := base64.StdEncoding.DecodeString(cred.KeySecret)
	if err != nil {
		secretBytes, err = base64.RawStdEncoding.DecodeString(cred.KeySecret)
		if err != nil {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "mymind keySecret must be base64 encoded.")
		}
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.Path
	for _, key := range route.PathKeys {
		value, err := providers.ProviderInputString(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", url.PathEscape(value))
	}
	query := url.Values{}
	for param, field := range route.Query {
		if value, ok := input[field]; ok && value != nil {
			query.Set(param, providers.ProviderStringValue(value))
		}
	}
	if route.QueryArray != "" {
		ids, _, err := providers.ProviderStringList(input, route.QueryArray)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			query.Add("id", id)
		}
	}
	for _, field := range route.QueryFlags {
		if value, ok := input[field].(bool); ok && value {
			query.Set(field, "true")
		}
	}

	var body any
	rawBody := ""
	contentType := ""
	accept := "application/json"
	if route.TextKey != "" {
		text, err := providers.ProviderInputString(input, route.TextKey)
		if err != nil {
			return nil, err
		}
		rawBody = text
		contentType = mymindMarkdown
	} else if len(route.JSONFields) > 0 {
		payload := map[string]any{}
		for _, field := range route.JSONFields {
			if value, ok := input[field]; ok && value != nil {
				payload[field] = value
			}
		}
		if (req.ActionID == "mymind.add_object_tags" || req.ActionID == "mymind.remove_object_tags") && payload["tags"] == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "tags must contain at least one tag name.")
		}
		if len(payload) > 0 {
			body = payload
		}
	} else if req.ActionID == "mymind.save_url" || req.ActionID == "mymind.create_note" || req.ActionID == "mymind.create_space" {
		payload := map[string]any{}
		if req.ActionID == "mymind.save_url" {
			link, err := providers.ProviderInputString(input, "url")
			if err != nil {
				return nil, err
			}
			parsed, err := url.Parse(link)
			if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
				return nil, contract.Errorf(contract.ErrInvalidInput, "url must be an absolute http(s) URL.")
			}
			payload["url"] = parsed.String()
			if value, ok := input["title"]; ok && value != nil {
				payload["title"] = value
			}
		} else if req.ActionID == "mymind.create_note" {
			content, err := providers.ProviderInputString(input, "content")
			if err != nil {
				return nil, err
			}
			payload["content"] = map[string]any{"type": mymindMarkdown, "body": content}
			if value, ok := input["title"]; ok && value != nil {
				payload["title"] = value
			}
		} else {
			name, err := providers.ProviderInputString(input, "name")
			if err != nil {
				return nil, err
			}
			payload["name"] = name
			if value, ok := input["color"]; ok && value != nil {
				payload["color"] = value
			}
		}
		if tags, _, err := providers.ProviderStringList(input, "tags"); err != nil {
			return nil, err
		} else if len(tags) > 0 {
			items := make([]map[string]any, 0, len(tags))
			for _, tag := range tags {
				items = append(items, map[string]any{"name": tag})
			}
			payload["tags"] = items
		}
		if ids, _, err := providers.ProviderStringList(input, "spaceIds"); err != nil {
			return nil, err
		} else if len(ids) > 0 {
			items := make([]map[string]any, 0, len(ids))
			for _, id := range ids {
				items = append(items, map[string]any{"id": id})
			}
			payload["spaces"] = items
		}
		if req.ActionID == "mymind.create_space" {
			if ids, _, err := providers.ProviderStringList(input, "objectIds"); err != nil {
				return nil, err
			} else if len(ids) > 0 {
				items := make([]map[string]any, 0, len(ids))
				for _, id := range ids {
					items = append(items, map[string]any{"id": id})
				}
				payload["objects"] = items
			}
		}
		body = payload
	}
	if req.ActionID == "mymind.get_object_content" {
		accept = mymindMarkdown
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"accept":        accept,
		"authorization": "Bearer " + mymindSignToken(cred.KeyID, secretBytes, path, route.Method),
	}
	if contentType != "" {
		headers["content-type"] = contentType
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  route.Method,
		URL:     target,
		Headers: headers,
		Body:    body,
		RawBody: rawBody,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, cred.KeySecret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status == http.StatusUnprocessableEntity && req.ActionID == "mymind.get_object_content" &&
		strings.Contains(strings.ToLower(providers.ProviderJSONErrorMessage(raw, "detail", "title", "message")), "does not have content") {
		objectID, _ := providers.ProviderInputString(input, "objectId")
		return map[string]any{"objectId": objectID, "markdown": "", "hasContent": false}, nil
	}
	if status < 200 || status >= 300 || (parseErr != nil && accept != mymindMarkdown) {
		message := providers.ProviderJSONErrorMessage(raw, "detail", "title", "message")
		if message == "" {
			var problem map[string]any
			if json.Unmarshal(raw, &problem) == nil {
				if entries, ok := problem["errors"].([]any); ok {
					parts := []string{}
					for _, entry := range entries {
						if record, ok := entry.(map[string]any); ok {
							if text := providers.ProviderStringOrEmpty(record["message"]); text != "" {
								parts = append(parts, text)
							}
						}
					}
					message = strings.Join(parts, "; ")
				}
			}
		}
		if message == "" {
			message = "mymind request failed with HTTP " + http.StatusText(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), cred.KeySecret)
	}
	if accept == mymindMarkdown {
		objectID, _ := providers.ProviderInputString(input, "objectId")
		return map[string]any{"objectId": objectID, "markdown": string(raw), "hasContent": true}, nil
	}

	switch req.ActionID {
	case "mymind.search_objects":
		record, _ := payload.(map[string]any)
		matches, _ := record["matches"].([]any)
		ids := make([]string, 0, len(matches))
		for _, match := range matches {
			if item, ok := match.(map[string]any); ok {
				if id := providers.ProviderStringOrEmpty(item["id"]); id != "" {
					ids = append(ids, id)
				}
			}
		}
		byID := map[string]any{}
		if len(ids) > 0 {
			q := url.Values{}
			for _, id := range ids {
				q.Add("id", id)
			}
			q.Set("limit", strconv.Itoa(len(ids)))
			objectsRaw, _, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
				Method: http.MethodGet,
				URL:    strings.TrimRight(e.baseURL, "/") + "/objects?" + q.Encode(),
				Headers: map[string]string{
					"accept":        "application/json",
					"authorization": "Bearer " + mymindSignToken(cred.KeyID, secretBytes, "/objects", http.MethodGet),
				},
			})
			if err != nil {
				return nil, providers.ProviderRedactError(err, cred.KeySecret)
			}
			objectsValue, _ := providers.ProviderJSONValue(objectsRaw)
			if objects, ok := objectsValue.([]any); ok {
				for _, object := range objects {
					if item, ok := object.(map[string]any); ok {
						if id := providers.ProviderStringOrEmpty(item["id"]); id != "" {
							byID[id] = item
						}
					}
				}
			}
		}
		hydrated := make([]map[string]any, 0, len(matches))
		for _, match := range matches {
			item, _ := match.(map[string]any)
			id := providers.ProviderStringOrEmpty(item["id"])
			hydrated = append(hydrated, map[string]any{
				"id":            id,
				"score":         item["score"],
				"semanticScore": item["semanticScore"],
				"object":        byID[id],
			})
		}
		return map[string]any{"matches": hydrated}, nil
	case "mymind.save_url", "mymind.create_note":
		return map[string]any{"object": payload, "created": status == http.StatusCreated}, nil
	case "mymind.create_link":
		return map[string]any{"link": payload, "created": status == http.StatusCreated}, nil
	case "mymind.create_object_note":
		record, _ := payload.(map[string]any)
		objectID, _ := providers.ProviderInputString(input, "objectId")
		noteID := providers.ProviderStringOrEmpty(record["id"])
		if noteID == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "mymind did not return an id for the new note.")
		}
		return map[string]any{"objectId": objectID, "noteId": noteID}, nil
	}
	if route.OutputArray {
		items, _ := payload.([]any)
		return map[string]any{route.OutputKey: items}, nil
	}
	if route.Acknowledge {
		return map[string]any{route.OutputKey: input[route.OutputKey], "acknowledged": true}, nil
	}
	return payload, nil
}

func mymindSignToken(keyID string, secret []byte, path, method string) string {
	header, _ := json.Marshal(map[string]string{"alg": "HS256", "kid": keyID})
	now := time.Now().Unix()
	claims, _ := json.Marshal(map[string]any{
		"path": path, "method": method, "iat": now, "exp": now + mymindTokenTTL,
	})
	signingInput := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(claims)
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(signingInput))
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
