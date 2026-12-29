package ai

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
	needleAPIBaseURL    = "https://needle.app"
	needleSearchBaseURL = "https://search.needle.app"
)

var needleActionNames = map[string]bool{
	"needle.add_files_to_collection": true,
	"needle.create_collection":       true,
	"needle.get_collection":          true,
	"needle.get_collection_stats":    true,
	"needle.list_collection_files":   true,
	"needle.list_collections":        true,
	"needle.search_collection":       true,
}

type needleExecutor struct {
	client        *http.Client
	baseURL       string
	searchBaseURL string
}

func NewNeedleExecutor() *needleExecutor {
	return &needleExecutor{
		client:        http.DefaultClient,
		baseURL:       needleAPIBaseURL,
		searchBaseURL: needleSearchBaseURL,
	}
}

func (e *needleExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !needleActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Needle", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	method, path, body, err := needleRequestSpec(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	baseURL := e.baseURL
	if req.ActionID == "needle.search_collection" {
		baseURL = e.searchBaseURL
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     baseURL + path,
		Headers: map[string]string{"x-api-key": auth.HeaderValue},
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	record, _ := payload.(map[string]any)
	if status < 200 || status >= 300 {
		message := needleErrorMessage(record, status)
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret)), secret)
	}
	if record == nil && len(strings.TrimSpace(string(raw))) > 0 {
		return nil, providers.ProviderRedactError(
			contract.Errorf(contract.ErrProviderRequest, "Needle returned a non-object JSON response."), secret)
	}
	if record == nil {
		record = map[string]any{}
	}

	result := record["result"]
	switch req.ActionID {
	case "needle.list_collections":
		return needleResultArray(result, "collections", "result")
	case "needle.create_collection", "needle.get_collection":
		return map[string]any{"collection": result}, nil
	case "needle.list_collection_files", "needle.add_files_to_collection":
		return needleResultArray(result, "files", "result")
	case "needle.search_collection":
		return needleResultArray(result, "results", "result")
	case "needle.get_collection_stats":
		stats, ok := result.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Needle response missing stats result object.")
		}
		out := map[string]any{}
		for _, key := range []string{"data_stats", "chunks_count", "characters", "users"} {
			if value, present := stats[key]; present && value != nil {
				out[key] = value
			}
		}
		return out, nil
	}
	return record, nil
}

func needleRequestSpec(action string, input map[string]any) (method, path string, body any, err error) {
	switch action {
	case "needle.list_collections":
		return http.MethodGet, "/api/v1/collections", nil, nil
	case "needle.create_collection":
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return "", "", nil, err
		}
		payload := map[string]any{"name": name}
		if rawIDs, ok := input["file_ids"]; ok && rawIDs != nil {
			ids, ok := rawIDs.([]any)
			if !ok {
				return "", "", nil, contract.Errorf(contract.ErrInvalidInput, "file_ids must be an array of strings.")
			}
			converted := make([]string, 0, len(ids))
			for _, item := range ids {
				id, ok := item.(string)
				if !ok || strings.TrimSpace(id) == "" {
					return "", "", nil, contract.Errorf(contract.ErrInvalidInput, "file_ids entries must be non-empty strings.")
				}
				converted = append(converted, id)
			}
			payload["file_ids"] = converted
		}
		return http.MethodPost, "/api/v1/collections", payload, nil
	case "needle.get_collection", "needle.get_collection_stats", "needle.list_collection_files", "needle.add_files_to_collection":
		collectionID, err := providers.ProviderInputString(input, "collection_id")
		if err != nil {
			return "", "", nil, err
		}
		prefix := "/api/v1/collections/" + providers.JSEncode(collectionID)
		switch action {
		case "needle.get_collection":
			return http.MethodGet, prefix, nil, nil
		case "needle.get_collection_stats":
			return http.MethodGet, prefix + "/stats", nil, nil
		case "needle.list_collection_files":
			return http.MethodGet, prefix + "/files", nil, nil
		case "needle.add_files_to_collection":
			rawFiles, ok := input["files"].([]any)
			if !ok || len(rawFiles) == 0 {
				return "", "", nil, contract.Errorf(contract.ErrInvalidInput, "files must contain at least one item.")
			}
			files := make([]map[string]any, 0, len(rawFiles))
			for _, item := range rawFiles {
				file, ok := item.(map[string]any)
				if !ok {
					return "", "", nil, contract.Errorf(contract.ErrInvalidInput, "files[] must be an object.")
				}
				name, err := providers.ProviderInputString(file, "name")
				if err != nil {
					return "", "", nil, contract.Errorf(contract.ErrInvalidInput, "files[].name must be a non-empty string.")
				}
				fileURL, err := providers.ProviderInputString(file, "url")
				if err != nil {
					return "", "", nil, contract.Errorf(contract.ErrInvalidInput, "files[].url must be a non-empty string.")
				}
				parsed, err := url.Parse(fileURL)
				if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
					return "", "", nil, contract.Errorf(contract.ErrInvalidInput, "files[].url must be an http(s) URL.")
				}
				if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
					return "", "", nil, contract.Errorf(contract.ErrInvalidInput, "files[].url must point to a public host.")
				}
				files = append(files, map[string]any{"name": name, "url": parsed.String()})
			}
			return http.MethodPost, prefix + "/files", map[string]any{"files": files}, nil
		}
	case "needle.search_collection":
		collectionID, err := providers.ProviderInputString(input, "collection_id")
		if err != nil {
			return "", "", nil, err
		}
		text, err := providers.ProviderInputString(input, "text")
		if err != nil {
			return "", "", nil, err
		}
		payload := map[string]any{"text": text}
		if n, ok, err := providers.ProviderOptionalInt(input, "top_k"); err != nil {
			return "", "", nil, err
		} else if ok {
			if n < 1 {
				return "", "", nil, contract.Errorf(contract.ErrInvalidInput, "top_k must be at least 1.")
			}
			payload["top_k"] = n
		}
		if n, ok, err := providers.ProviderOptionalInt(input, "offset"); err != nil {
			return "", "", nil, err
		} else if ok {
			if n < 0 {
				return "", "", nil, contract.Errorf(contract.ErrInvalidInput, "offset must be non-negative.")
			}
			payload["offset"] = n
		}
		return http.MethodPost, "/api/v1/collections/" + providers.JSEncode(collectionID) + "/search", payload, nil
	}
	return "", "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
}

func needleResultArray(result any, field, label string) (any, error) {
	items, ok := result.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Needle response missing %s array.", label)
	}
	return map[string]any{field: items}, nil
}

func needleErrorMessage(record map[string]any, status int) string {
	if record != nil {
		if errorRecord, ok := record["error"].(map[string]any); ok {
			if message, ok := errorRecord["message"].(string); ok && strings.TrimSpace(message) != "" {
				return message
			}
		}
		if message, ok := record["message"].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
	}
	return "Needle request failed with " + strconv.Itoa(status)
}
