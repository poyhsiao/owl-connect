package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const jsonbinDefaultBaseURL = "https://api.jsonbin.io/v3"

// JsonbinExecutor implements the JSONBin.io bin API actions.
type JsonbinExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewJsonbinExecutor() *JsonbinExecutor {
	return &JsonbinExecutor{Client: http.DefaultClient, BaseURL: jsonbinDefaultBaseURL}
}

func (e *JsonbinExecutor) baseURL() string {
	if strings.TrimSpace(e.BaseURL) == "" {
		return jsonbinDefaultBaseURL
	}
	return strings.TrimRight(e.BaseURL, "/")
}

func (e *JsonbinExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "JSONBin.io", providers.APIKeyHeader("X-Master-Key", ""))
	if err != nil {
		return nil, err
	}
	action := strings.TrimPrefix(req.ActionID, "jsonbin.")
	var method, path string
	var query url.Values
	var body any
	headers := map[string]string{"X-Master-Key": auth.HeaderValue}
	switch action {
	case "create_bin":
		method, path = http.MethodPost, "/b"
		body, err = jsonbinRecord(req.Input)
		if err == nil {
			headers["content-type"] = "application/json"
			if name := providers.ProviderOptionalString(req.Input, "name"); name != "" {
				headers["X-Bin-Name"] = name
			}
			if collection := providers.ProviderOptionalString(req.Input, "collectionId"); collection != "" {
				headers["X-Collection-Id"] = collection
			}
			if private, ok := req.Input["private"].(bool); ok {
				if private {
					headers["X-Bin-Private"] = "true"
				} else {
					headers["X-Bin-Private"] = "false"
				}
			}
		}
	case "read_bin":
		method = http.MethodGet
		var id string
		id, err = jsonbinBinID(req.Input)
		if err == nil {
			path = "/b/" + id
			if version := providers.ProviderOptionalString(req.Input, "version"); version != "" {
				query = url.Values{"version": {version}}
			}
		}
	case "update_bin":
		method = http.MethodPut
		var id string
		id, err = jsonbinBinID(req.Input)
		if err == nil {
			path = "/b/" + id
			body, err = jsonbinRecord(req.Input)
			headers["content-type"] = "application/json"
			if err == nil {
				if versioning, ok := req.Input["versioning"].(bool); ok {
					if versioning {
						headers["X-Bin-Versioning"] = "true"
					} else {
						headers["X-Bin-Versioning"] = "false"
					}
				}
			}
		}
	case "delete_bin":
		method = http.MethodDelete
		var id string
		id, err = jsonbinBinID(req.Input)
		if err == nil {
			path = "/b/" + id
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if err != nil {
		return nil, err
	}
	target := e.baseURL() + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	client := e.Client
	if client == nil {
		client = http.DefaultClient
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, jsonbinErrorMessage(payload)), apiKey)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "JSONBin returned a non-object response.")
	}
	if action == "delete_bin" {
		metadata := record["metadata"]
		if metadata == nil {
			metadata = record
		}
		return map[string]any{"metadata": metadata, "raw": record}, nil
	}
	binRecord := record["record"]
	if binRecord == nil {
		binRecord = map[string]any{}
	}
	metadata := record["metadata"]
	if metadata == nil {
		metadata = map[string]any{}
	}
	return map[string]any{"record": binRecord, "metadata": metadata, "raw": record}, nil
}

func jsonbinBinID(input map[string]any) (string, error) {
	id, err := providers.ProviderInputString(input, "binId")
	if err != nil {
		return "", err
	}
	if strings.ContainsAny(id, "/\\?#") || strings.Contains(id, "..") {
		return "", contract.Errorf(contract.ErrInvalidInput, "binId contains invalid path characters.")
	}
	return url.PathEscape(id), nil
}

func jsonbinRecord(input map[string]any) (map[string]any, error) {
	record, ok := input["record"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "record must be an object.")
	}
	return record, nil
}

func jsonbinErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error", "statusMessage"} {
		switch value := record[key].(type) {
		case string:
			if strings.TrimSpace(value) != "" {
				return value
			}
		case map[string]any:
			if text, ok := value["message"].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	return ""
}
