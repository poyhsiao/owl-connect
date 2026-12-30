package productivity

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"app/services/contract"
	"app/services/providers"
)

const zoteroAPIBaseURL = "https://api.zotero.org"

type zoteroExecutor struct {
	client  *http.Client
	baseURL string
}

func NewZoteroExecutor() *zoteroExecutor {
	return &zoteroExecutor{client: http.DefaultClient, baseURL: zoteroAPIBaseURL}
}

var zoteroRoutes = map[string]struct {
	method string
	path   string
}{
	"zotero.list_groups":       {http.MethodGet, "/groups"},
	"zotero.list_collections":  {http.MethodGet, "/collections"},
	"zotero.get_collection":    {http.MethodGet, "/collections/{collectionKey}"},
	"zotero.create_collection": {http.MethodPost, "/collections"},
	"zotero.update_collection": {http.MethodPut, "/collections/{collectionKey}"},
	"zotero.delete_collection": {http.MethodDelete, "/collections/{collectionKey}"},
	"zotero.list_items":        {http.MethodGet, "/items"},
	"zotero.get_item":          {http.MethodGet, "/items/{itemKey}"},
	"zotero.create_item":       {http.MethodPost, "/items"},
	"zotero.update_item":       {http.MethodPatch, "/items/{itemKey}"},
	"zotero.delete_item":       {http.MethodDelete, "/items/{itemKey}"},
}

func (e *zoteroExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := zoteroRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "Zotero", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if libraryType := providers.ProviderOptionalString(input, "libraryType"); libraryType != "" && libraryType != "user" && libraryType != "group" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "libraryType must be user or group.")
	}
	libraryID, hasLibraryID, err := providers.ProviderOptionalInt(input, "libraryId")
	if err != nil {
		return nil, err
	}
	if hasLibraryID && libraryID < 1 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "libraryId must be a positive integer.")
	}
	if providers.ProviderOptionalString(input, "libraryType") == "group" && !hasLibraryID {
		return nil, contract.Errorf(contract.ErrInvalidInput, "libraryId is required for group libraries.")
	}
	version, hasVersion, err := providers.ProviderOptionalInt(input, "version")
	if err != nil {
		return nil, err
	}
	if hasVersion && version < 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "version must be a non-negative integer.")
	}
	for _, field := range []string{"collectionKey", "itemKey"} {
		if value := providers.ProviderOptionalString(input, field); value != "" {
			if !zoteroValidKey(value) {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s is not a valid Zotero key.", field)
			}
		}
	}
	for _, field := range []string{"limit", "start"} {
		if value, present, err := providers.ProviderOptionalInt(input, field); err != nil {
			return nil, err
		} else if present && value < 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-negative integer.", field)
		}
	}
	switch req.ActionID {
	case "zotero.create_collection":
		if providers.ProviderOptionalString(input, "name") == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "name is required.")
		}
	case "zotero.update_collection":
		if providers.ProviderOptionalString(input, "name") == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "name is required.")
		}
		if providers.ProviderOptionalString(input, "collectionKey") == "" || !hasVersion {
			return nil, contract.Errorf(contract.ErrInvalidInput, "collectionKey and version are required.")
		}
	case "zotero.delete_collection":
		if providers.ProviderOptionalString(input, "collectionKey") == "" || !hasVersion {
			return nil, contract.Errorf(contract.ErrInvalidInput, "collectionKey and version are required.")
		}
	case "zotero.create_item":
		if _, ok, err := providers.ProviderObject(input, "item"); err != nil {
			return nil, err
		} else if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "item must be an object.")
		}
	case "zotero.update_item":
		changes, ok, err := providers.ProviderObject(input, "changes")
		if err != nil {
			return nil, err
		}
		if !ok || len(changes) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "changes must be a non-empty object.")
		}
		if providers.ProviderOptionalString(input, "itemKey") == "" || !hasVersion {
			return nil, contract.Errorf(contract.ErrInvalidInput, "itemKey and version are required.")
		}
	case "zotero.delete_item":
		if providers.ProviderOptionalString(input, "itemKey") == "" || !hasVersion {
			return nil, contract.Errorf(contract.ErrInvalidInput, "itemKey and version are required.")
		}
	}

	prefix, err := e.libraryPrefix(ctx, input, secret)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	path := route.path
	if strings.HasPrefix(path, "/groups") {
		path = prefix + path
	} else {
		path = prefix + path
	}
	if req.ActionID == "zotero.list_collections" && input["topLevelOnly"] == true {
		path += "/top"
	}
	if req.ActionID == "zotero.list_items" {
		if collectionKey := providers.ProviderOptionalString(input, "collectionKey"); collectionKey != "" {
			if !zoteroValidKey(collectionKey) {
				return nil, contract.Errorf(contract.ErrInvalidInput, "collectionKey is not a valid Zotero key.")
			}
			path = prefix + "/collections/" + collectionKey + "/items"
		}
		if input["topLevelOnly"] == true {
			path += "/top"
		}
	}
	path = strings.ReplaceAll(path, "{collectionKey}", providers.JSEncode(providers.ProviderOptionalString(input, "collectionKey")))
	path = strings.ReplaceAll(path, "{itemKey}", providers.JSEncode(providers.ProviderOptionalString(input, "itemKey")))

	query := url.Values{}
	for _, key := range []string{"limit", "start"} {
		if value, present, err := providers.ProviderOptionalInt(input, key); err != nil {
			return nil, err
		} else if present {
			query.Set(key, strconv.Itoa(value))
		}
	}
	if req.ActionID == "zotero.list_items" {
		for _, key := range []string{"q", "qmode", "itemType", "tag", "since", "sort", "direction"} {
			if value, ok := input[key]; ok && value != nil {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
		if value, ok := input["includeTrashed"].(bool); ok {
			if value {
				query.Set("includeTrashed", "1")
			} else {
				query.Set("includeTrashed", "0")
			}
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}

	headers := map[string]string{}
	if (req.ActionID == "zotero.update_collection" || req.ActionID == "zotero.delete_collection" ||
		req.ActionID == "zotero.update_item" || req.ActionID == "zotero.delete_item") && hasVersion {
		headers["If-Unmodified-Since-Version"] = strconv.Itoa(version)
	}
	if req.ActionID == "zotero.create_collection" || req.ActionID == "zotero.create_item" {
		headers["Zotero-Write-Token"] = strings.ReplaceAll(uuid.New().String(), "-", "")
	}

	var body any
	switch req.ActionID {
	case "zotero.create_collection":
		entry := map[string]any{"name": providers.ProviderOptionalString(input, "name")}
		if value, ok := input["parentCollection"]; ok && value != nil {
			entry["parentCollection"] = value
		}
		body = []any{entry}
	case "zotero.update_collection":
		entry := map[string]any{
			"key":     providers.ProviderOptionalString(input, "collectionKey"),
			"version": version,
			"name":    providers.ProviderOptionalString(input, "name"),
		}
		if value, ok := input["parentCollection"]; ok && value != nil {
			entry["parentCollection"] = value
		}
		body = entry
	case "zotero.create_item":
		item, _, _ := providers.ProviderObject(input, "item")
		body = []any{item}
	case "zotero.update_item":
		body, _, _ = providers.ProviderObject(input, "changes")
	}

	payload, responseHeaders, _, callErr := e.call(ctx, route.method, target, secret, headers, body)
	if callErr != nil {
		return nil, callErr
	}
	libraryVersion := zoteroHeaderInt(responseHeaders, "last-modified-version")
	result, err := zoteroOutput(req.ActionID, input, payload, responseHeaders, libraryVersion)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return result, nil
}

func (e *zoteroExecutor) libraryPrefix(ctx context.Context, input map[string]any, secret string) (string, error) {
	if providers.ProviderOptionalString(input, "libraryType") == "group" {
		libraryID, _, _ := providers.ProviderOptionalInt(input, "libraryId")
		return "/groups/" + strconv.Itoa(libraryID), nil
	}
	if libraryID, ok, err := providers.ProviderOptionalInt(input, "libraryId"); err != nil {
		return "", err
	} else if ok {
		return "/users/" + strconv.Itoa(libraryID), nil
	}
	payload, _, _, err := e.call(ctx, http.MethodGet, strings.TrimRight(e.baseURL, "/")+"/keys/current", secret, nil, nil)
	if err != nil {
		return "", err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return "", providers.ProviderStatusError(http.StatusBadGateway, "Zotero key identity is not an object.")
	}
	userID, valid := providers.ProviderInteger(record["userID"])
	if !valid || userID < 1 {
		return "", contract.Errorf(contract.ErrProviderRequest, "Zotero key identity has an invalid userID.")
	}
	return "/users/" + strconv.Itoa(userID), nil
}

func (e *zoteroExecutor) call(ctx context.Context, method, target, secret string, headers map[string]string, body any) (any, http.Header, int, error) {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, nil, 0, contract.Errorf(contract.ErrInvalidInput, "Zotero request body must be JSON-serializable.")
		}
		reader = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return nil, nil, 0, contract.Errorf(contract.ErrProviderRequest, "Invalid Zotero request URL.")
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Zotero-API-Key", secret)
	request.Header.Set("Zotero-Api-Version", "3")
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := providers.ProviderHTTPClient(ctx, e.client).Do(request)
	if err != nil {
		return nil, nil, 0, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Zotero request failed: %v", err), secret)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	if err != nil {
		return nil, nil, response.StatusCode, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Zotero response could not be read."), secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if response.StatusCode >= http.StatusBadRequest {
		message := zoteroErrorMessage(payload, raw, response.StatusCode)
		return nil, nil, response.StatusCode, providers.ProviderRedactError(zoteroStatusError(response.StatusCode, message), secret)
	}
	if parseErr != nil {
		if len(bytes.TrimSpace(raw)) == 0 {
			payload = map[string]any{}
		} else {
			payload = strings.TrimSpace(string(raw))
		}
	}
	return payload, response.Header, response.StatusCode, nil
}

func zoteroOutput(action string, input map[string]any, payload any, headers http.Header, libraryVersion *int) (any, error) {
	withVersion := func(result map[string]any) map[string]any {
		if libraryVersion != nil {
			result["libraryVersion"] = *libraryVersion
		}
		return result
	}
	switch action {
	case "zotero.list_groups":
		return zoteroPage("groups", payload, headers, false), nil
	case "zotero.list_collections":
		return zoteroPage("collections", payload, headers, true), nil
	case "zotero.list_items":
		return zoteroPage("items", payload, headers, true), nil
	case "zotero.get_collection":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Zotero collection is not an object.")
		}
		version, _ := providers.ProviderInteger(record["version"])
		return map[string]any{"collection": record, "version": version}, nil
	case "zotero.get_item":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Zotero item is not an object.")
		}
		version, _ := providers.ProviderInteger(record["version"])
		return map[string]any{"item": record, "version": version}, nil
	case "zotero.create_collection", "zotero.create_item":
		label := "item"
		if action == "zotero.create_collection" {
			label = "collection"
		}
		created, err := zoteroSuccessful(payload, label)
		if err != nil {
			return nil, err
		}
		return withVersion(map[string]any{label: created}), nil
	case "zotero.update_collection":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Zotero collection is not an object.")
		}
		return withVersion(map[string]any{"collection": record}), nil
	case "zotero.delete_collection":
		return withVersion(map[string]any{"collectionKey": providers.ProviderOptionalString(input, "collectionKey"), "deleted": true}), nil
	case "zotero.update_item":
		return withVersion(map[string]any{"itemKey": providers.ProviderOptionalString(input, "itemKey"), "updated": true}), nil
	case "zotero.delete_item":
		return withVersion(map[string]any{"itemKey": providers.ProviderOptionalString(input, "itemKey"), "deleted": true}), nil
	default:
		return payload, nil
	}
}

func zoteroPage(name string, payload any, headers http.Header, includeVersion bool) map[string]any {
	values, ok := payload.([]any)
	if !ok {
		values = []any{}
	}
	result := map[string]any{
		name:           values,
		"totalResults": len(values),
		"nextStart":    nil,
	}
	if total, err := strconv.Atoi(headers.Get("total-results")); err == nil {
		result["totalResults"] = total
	}
	if next := zoteroNextStart(headers.Get("link")); next != nil {
		result["nextStart"] = *next
	}
	if includeVersion {
		if version, err := strconv.Atoi(headers.Get("last-modified-version")); err == nil {
			result["libraryVersion"] = version
		}
	}
	return result
}

func zoteroNextStart(link string) *int {
	for _, part := range strings.Split(link, ",") {
		if !strings.Contains(part, `rel="next"`) {
			continue
		}
		start := strings.Index(part, "<")
		end := strings.Index(part, ">")
		if start < 0 || end <= start {
			continue
		}
		parsed, err := url.Parse(part[start+1 : end])
		if err != nil {
			continue
		}
		if value, err := strconv.Atoi(parsed.Query().Get("start")); err == nil {
			return &value
		}
	}
	return nil
}

func zoteroHeaderInt(headers http.Header, name string) *int {
	value, err := strconv.Atoi(headers.Get(name))
	if err != nil {
		return nil
	}
	return &value
}

func zoteroSuccessful(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Zotero "+label+" write response is not an object.")
	}
	if failed, ok := record["failed"].(map[string]any); ok {
		if first, ok := failed["0"].(map[string]any); ok {
			message := providers.ProviderOptionalString(first, "message")
			if message == "" {
				message = "Zotero failed to create " + label
			}
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
	}
	successful, ok := record["successful"].(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Zotero successful writes are not an object.")
	}
	created, ok := successful["0"].(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Zotero created "+label+" is not an object.")
	}
	return created, nil
}

func zoteroErrorMessage(payload any, raw []byte, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		if message := providers.ProviderOptionalString(record, "message"); message != "" {
			return message
		}
	}
	if message := providers.ProviderExtractErrorMessage(raw); message != "" {
		return message
	}
	return "Zotero request failed with status " + strconv.Itoa(status)
}

func zoteroStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status >= http.StatusBadRequest && status < http.StatusInternalServerError && status != http.StatusUnauthorized && status != http.StatusForbidden {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func zoteroValidKey(value string) bool {
	if len(value) != 8 {
		return false
	}
	for _, character := range value {
		if !strings.ContainsRune("23456789ABCDEFGHIJKLMNPQRSTUVWXYZ", character) {
			return false
		}
	}
	return true
}
