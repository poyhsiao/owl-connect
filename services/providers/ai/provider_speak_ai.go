package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const speakAIAPIBaseURL = "https://api.speakai.co/v1"

type speakAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSpeakAIExecutor() *speakAIExecutor {
	return &speakAIExecutor{client: http.DefaultClient, baseURL: speakAIAPIBaseURL}
}

func (e *speakAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ProviderAPIKey(req.Credentials, "Speak AI", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	path := ""
	query := url.Values{}
	body := map[string]any{}
	hasBody := false
	switch req.ActionID {
	case "speak_ai.upload_media":
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		mediaURL, err := providers.ProviderInputString(input, "mediaUrl")
		if err != nil {
			return nil, err
		}
		method, path, hasBody = http.MethodPost, "/media/upload", true
		body = map[string]any{"name": name, "url": mediaURL}
		for _, field := range []string{"mediaType", "description", "sourceLanguage", "tags", "folderId"} {
			if value := providers.ProviderOptionalString(input, field); value != "" {
				body[field] = value
			}
		}
	case "speak_ai.list_media":
		path = "/media"
		for _, field := range []string{"mediaType", "page", "pageSize", "sortBy", "filterMedia", "filterName", "folderId"} {
			if value := providers.ProviderStringValue(input[field]); value != "" {
				query.Set(field, value)
			}
		}
	case "speak_ai.list_folders":
		path = "/folder"
		for _, field := range []string{"page", "pageSize", "sortBy"} {
			if value := providers.ProviderStringValue(input[field]); value != "" {
				query.Set(field, value)
			}
		}
	case "speak_ai.get_media_status", "speak_ai.get_transcript", "speak_ai.get_media_insights":
		mediaID, err := providers.ProviderInputString(input, "mediaId")
		if err != nil {
			return nil, err
		}
		family := map[string]string{
			"speak_ai.get_media_status":   "status",
			"speak_ai.get_transcript":     "transcript",
			"speak_ai.get_media_insights": "insight",
		}[req.ActionID]
		path = "/media/" + family + "/" + url.PathEscape(mediaID)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	data, err := e.request(ctx, apiKey, method, path, query, body, hasBody)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	switch req.ActionID {
	case "speak_ai.upload_media":
		return map[string]any{"mediaId": speakAIResponseString(data, "mediaId")}, nil
	case "speak_ai.get_media_status":
		return map[string]any{
			"mediaId": speakAIResponseString(data, "mediaId"),
			"state":   speakAIResponseString(data, "state"),
			"media":   data,
		}, nil
	case "speak_ai.get_transcript":
		return map[string]any{"mediaId": speakAIResponseString(data, "mediaId"), "transcript": data}, nil
	case "speak_ai.get_media_insights":
		return map[string]any{"mediaId": speakAIResponseString(data, "mediaId"), "insights": data}, nil
	case "speak_ai.list_media":
		return map[string]any{
			"totalCount": speakAIResponseInt(data, "totalCount"),
			"pages":      speakAIResponseInt(data, "pages"),
			"media":      speakAIArray(data["mediaList"]),
		}, nil
	case "speak_ai.list_folders":
		pages := any(nil)
		if data["pages"] != nil {
			pages = speakAIResponseInt(data, "pages")
		}
		return map[string]any{
			"totalCount": speakAIResponseInt(data, "totalCount"),
			"pages":      pages,
			"folders":    speakAIArray(data["folders"]),
		}, nil
	}
	return data, nil
}

func (e *speakAIExecutor) request(ctx context.Context, apiKey, method, path string, query url.Values, body map[string]any, hasBody bool) (map[string]any, error) {
	token, err := e.authenticate(ctx, apiKey)
	if err != nil {
		return nil, err
	}
	endpoint := e.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	call := func(accessToken string) ([]byte, int, error) {
		headers := map[string]string{"x-speakai-key": apiKey, "x-access-token": accessToken}
		var payload any
		if hasBody {
			payload = body
		}
		return providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method: method, URL: endpoint, Headers: headers, Body: payload,
		})
	}
	raw, status, err := call(token)
	if err != nil {
		return nil, err
	}
	if status == http.StatusUnauthorized {
		token, err = e.authenticate(ctx, apiKey)
		if err != nil {
			return nil, err
		}
		raw, status, err = call(token)
		if err != nil {
			return nil, err
		}
	}
	if status < 200 || status >= 300 {
		return nil, speakAIStatusError(raw, status)
	}
	envelope, err := providers.ProviderJSONObject(raw, "Speak AI response")
	if err != nil {
		return nil, err
	}
	if envelope["state"] == "notUploaded" && envelope["data"] == nil {
		return envelope, nil
	}
	rawData, _ := json.Marshal(envelope["data"])
	return providers.ProviderJSONObject(rawData, "Speak AI response data")
}

func (e *speakAIExecutor) authenticate(ctx context.Context, apiKey string) (string, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + "/auth/accessToken",
		Headers: map[string]string{"x-speakai-key": apiKey},
		Body:    map[string]any{},
	})
	if err != nil {
		return "", err
	}
	if status < 200 || status >= 300 {
		return "", speakAIStatusError(raw, status)
	}
	envelope, err := providers.ProviderJSONObject(raw, "Speak AI authentication response")
	if err != nil {
		return "", err
	}
	data, ok := envelope["data"].(map[string]any)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "Speak AI returned an invalid authentication payload.")
	}
	token := speakAIResponseString(data, "accessToken")
	return token, nil
}

func speakAIStatusError(raw []byte, status int) error {
	message := providers.ProviderExtractErrorMessage(raw)
	if message == "" {
		message = "Speak AI request failed"
	}
	if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s.", message)
	}
	return providers.ProviderStatusError(status, message)
}

func speakAIResponseString(data map[string]any, key string) string {
	value, ok := data[key].(string)
	if !ok || value == "" {
		return ""
	}
	return value
}

func speakAIResponseInt(data map[string]any, key string) int {
	value, ok := providers.ProviderInteger(data[key])
	if !ok {
		return 0
	}
	return value
}

func speakAIArray(value any) []any {
	items, _ := value.([]any)
	if items == nil {
		return []any{}
	}
	return items
}
