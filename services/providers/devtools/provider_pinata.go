package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const pinataDefaultBaseURL = "https://api.pinata.cloud"

type pinataExecutor struct {
	client    *http.Client
	baseURL   string
	v3BaseURL string
}

func NewPinataExecutor() *pinataExecutor {
	return &pinataExecutor{
		client:    http.DefaultClient,
		baseURL:   pinataDefaultBaseURL,
		v3BaseURL: pinataDefaultBaseURL + "/v3",
	}
}

func (e *pinataExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ProviderAPIKey(req.Credentials, "Pinata", true)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Pinata Connection credential needs an apiKey.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var method, path string
	var query url.Values
	var body map[string]any
	switch req.ActionID {
	case "pinata.list_files":
		network, err := providers.ProviderInputString(input, "network")
		if err != nil {
			return nil, err
		}
		path = "/files/" + url.PathEscape(network)
		query = pinataListFilesQuery(input)
	case "pinata.get_file", "pinata.update_file", "pinata.delete_file":
		network, err := providers.ProviderInputString(input, "network")
		if err != nil {
			return nil, err
		}
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		path = "/files/" + url.PathEscape(network) + "/" + url.PathEscape(id)
		switch req.ActionID {
		case "pinata.update_file":
			method = http.MethodPut
			body = map[string]any{}
			pinataSetOptional(body, "name", providers.ProviderOptionalString(input, "name"))
			if obj, ok, err := providers.ProviderObject(input, "keyvalues"); err != nil {
				return nil, err
			} else if ok {
				body["keyvalues"] = obj
			}
		case "pinata.delete_file":
			method = http.MethodDelete
		}
	case "pinata.pin_by_cid":
		method = http.MethodPost
		path = "/files/public/pin_by_cid"
		cid, err := providers.ProviderInputString(input, "cid")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"cid": cid}
		pinataSetOptional(body, "name", providers.ProviderOptionalString(input, "name"))
		pinataSetOptional(body, "group_id", providers.ProviderOptionalString(input, "groupId"))
		if obj, ok, err := providers.ProviderObject(input, "keyvalues"); err != nil {
			return nil, err
		} else if ok {
			body["keyvalues"] = obj
		}
		if list, ok, err := providers.ProviderStringList(input, "hostNodes"); err != nil {
			return nil, err
		} else if ok {
			body["host_nodes"] = list
		}
	case "pinata.query_pin_requests":
		path = "/files/public/pin_by_cid"
		query = pinataQuery(input, nil)
	case "pinata.list_groups":
		network, err := providers.ProviderInputString(input, "network")
		if err != nil {
			return nil, err
		}
		path = "/groups/" + url.PathEscape(network)
		query = pinataQuery(input, map[string]string{"isPublic": "isPublic"})
	case "pinata.get_group", "pinata.update_group", "pinata.add_file_to_group", "pinata.remove_file_from_group":
		network, err := providers.ProviderInputString(input, "network")
		if err != nil {
			return nil, err
		}
		id, ok := input["groupId"]
		if !ok || id == nil {
			id = input["id"]
		}
		groupID, err := providers.ProviderInputString(map[string]any{"groupId": id}, "groupId")
		if err != nil {
			return nil, err
		}
		path = "/groups/" + url.PathEscape(network) + "/" + url.PathEscape(groupID)
		switch req.ActionID {
		case "pinata.update_group":
			method = http.MethodPut
			body = map[string]any{}
			pinataSetOptional(body, "name", providers.ProviderOptionalString(input, "name"))
			if value, ok, err := providers.ProviderOptionalBool(input, "isPublic"); err != nil {
				return nil, err
			} else if ok {
				body["is_public"] = value
			}
		case "pinata.add_file_to_group", "pinata.remove_file_from_group":
			fileID, err := providers.ProviderInputString(input, "fileId")
			if err != nil {
				return nil, err
			}
			path += "/ids/" + url.PathEscape(fileID)
			if req.ActionID == "pinata.add_file_to_group" {
				method = http.MethodPut
			} else {
				method = http.MethodDelete
			}
		}
	case "pinata.create_group":
		network, err := providers.ProviderInputString(input, "network")
		if err != nil {
			return nil, err
		}
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		path = "/groups/" + url.PathEscape(network)
		method = http.MethodPost
		body = map[string]any{"name": name}
		if value, ok, err := providers.ProviderOptionalBool(input, "isPublic"); err != nil {
			return nil, err
		} else if ok {
			body["is_public"] = value
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if method == "" {
		method = http.MethodGet
	}

	base := e.v3BaseURL
	if base == "" {
		base = strings.TrimRight(e.baseURL, "/") + "/v3"
	}
	target := providers.ProviderURL(strings.TrimRight(base, "/"), "/"+strings.TrimPrefix(path, "/"), query)
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + secret}
	var bodyBytes []byte
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Pinata request body is invalid.")
		}
		bodyBytes = encoded
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: headers,
		RawBody: string(bodyBytes),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error", "reason")
		if message == "" {
			message = fmt.Sprintf("Pinata request failed with HTTP %d.", status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Pinata returned invalid JSON.")
	}
	message := providers.ProviderExtractErrorMessage(raw)
	if message != "" && strings.Contains(strings.ToLower(message), "error") {
		if status >= 200 && status < 300 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s", providers.ProviderRedactKey(message, secret))
		}
	}
	object, _ := payload.(map[string]any)
	if object == nil {
		object = map[string]any{}
	}
	data := object
	if inner, ok := object["data"].(map[string]any); ok {
		data = inner
	}
	switch req.ActionID {
	case "pinata.list_files":
		files := pinataObjects(data["files"])
		out := make([]any, 0, len(files))
		for _, item := range files {
			out = append(out, pinataNormalizeFile(item))
		}
		return map[string]any{"files": out, "nextPageToken": providers.ProviderNullableString(data["next_page_token"]), "raw": data}, nil
	case "pinata.get_file", "pinata.update_file":
		return map[string]any{"file": pinataNormalizeFile(data)}, nil
	case "pinata.delete_file", "pinata.add_file_to_group", "pinata.remove_file_from_group":
		return map[string]any{"ok": true, "raw": object}, nil
	case "pinata.pin_by_cid":
		return map[string]any{"pinRequest": pinataNormalizePinRequest(data)}, nil
	case "pinata.query_pin_requests":
		jobs := pinataObjects(data["jobs"])
		out := make([]any, 0, len(jobs))
		for _, item := range jobs {
			out = append(out, pinataNormalizePinRequest(item))
		}
		return map[string]any{"pinRequests": out, "nextPageToken": providers.ProviderNullableString(data["next_page_token"]), "raw": data}, nil
	case "pinata.list_groups":
		groups := pinataObjects(data["groups"])
		out := make([]any, 0, len(groups))
		for _, item := range groups {
			out = append(out, pinataNormalizeGroup(item))
		}
		return map[string]any{"groups": out, "nextPageToken": providers.ProviderNullableString(data["next_page_token"]), "raw": data}, nil
	default:
		return map[string]any{"group": pinataNormalizeGroup(data)}, nil
	}
}

func pinataSetOptional(body map[string]any, key, value string) {
	if value != "" {
		body[key] = value
	}
}

func pinataQuery(input map[string]any, aliases map[string]string) url.Values {
	query := url.Values{}
	keys := []string{"order", "status", "cid", "limit", "pageToken", "name", "isPublic"}
	for _, key := range keys {
		value, exists := input[key]
		if !exists || value == nil {
			continue
		}
		name := key
		if alias, ok := aliases[key]; ok {
			name = alias
		}
		switch typed := value.(type) {
		case string:
			if typed != "" {
				query.Set(name, typed)
			}
		case float64:
			query.Set(name, providers.ProviderStringValue(typed))
		case bool:
			query.Set(name, providers.ProviderStringValue(typed))
		}
	}
	return query
}

func pinataListFilesQuery(input map[string]any) url.Values {
	query := url.Values{}
	for key, name := range map[string]string{
		"name": "name", "group": "group", "mimeType": "mimeType", "cid": "cid",
		"cidPending": "cidPending", "limit": "limit", "order": "order", "pageToken": "pageToken",
	} {
		value, exists := input[key]
		if !exists || value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			if typed != "" {
				query.Set(name, typed)
			}
		case float64:
			query.Set(name, providers.ProviderStringValue(typed))
		case bool:
			query.Set(name, providers.ProviderStringValue(typed))
		}
	}
	if metadata, ok := input["metadata"].(map[string]any); ok {
		for key, value := range metadata {
			if text, ok := value.(string); ok {
				query.Set("metadata["+key+"]", text)
			}
		}
	}
	return query
}

func pinataObjects(value any) []map[string]any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			out = append(out, record)
		}
	}
	return out
}

func pinataRequiredString(record map[string]any, key string) string {
	text, _ := record[key].(string)
	return text
}

func pinataNullableString(record map[string]any, key string) any {
	if text, ok := record[key].(string); ok && text != "" {
		return text
	}
	return nil
}

func pinataNullableNumber(record map[string]any, key string) any {
	if n, ok := record[key].(float64); ok {
		return n
	}
	return nil
}

func pinataNullableBool(record map[string]any, key string) any {
	if b, ok := record[key].(bool); ok {
		return b
	}
	return nil
}

func pinataNormalizeFile(record map[string]any) map[string]any {
	return map[string]any{
		"id":            pinataRequiredString(record, "id"),
		"name":          pinataRequiredString(record, "name"),
		"cid":           pinataNullableString(record, "cid"),
		"size":          pinataNullableNumber(record, "size"),
		"numberOfFiles": pinataNullableNumber(record, "number_of_files"),
		"mimeType":      pinataNullableString(record, "mime_type"),
		"groupId":       pinataNullableString(record, "group_id"),
		"keyvalues":     providers.ProviderNullableObject(record["keyvalues"]),
		"createdAt":     pinataNullableString(record, "created_at"),
		"raw":           record,
	}
}

func pinataNormalizeGroup(record map[string]any) map[string]any {
	isPublic := pinataNullableBool(record, "is_public")
	if isPublic == nil {
		isPublic = pinataNullableBool(record, "public")
	}
	return map[string]any{
		"id":        pinataRequiredString(record, "id"),
		"name":      pinataRequiredString(record, "name"),
		"isPublic":  isPublic,
		"createdAt": pinataNullableString(record, "created_at"),
		"raw":       record,
	}
}

func pinataNormalizePinRequest(record map[string]any) map[string]any {
	hostNodes, _ := record["host_nodes"].([]any)
	if hostNodes == nil {
		hostNodes, _ = record["hose_nodes"].([]any)
	}
	nodes := make([]any, 0, len(hostNodes))
	for _, item := range hostNodes {
		if text, ok := item.(string); ok {
			nodes = append(nodes, text)
		}
	}
	return map[string]any{
		"id":         pinataRequiredString(record, "id"),
		"cid":        pinataRequiredString(record, "cid"),
		"name":       pinataNullableString(record, "name"),
		"status":     pinataNullableString(record, "status"),
		"keyvalues":  providers.ProviderNullableObject(record["keyvalues"]),
		"groupId":    pinataNullableString(record, "group_id"),
		"hostNodes":  nodes,
		"dateQueued": pinataNullableString(record, "date_queued"),
		"raw":        record,
	}
}
