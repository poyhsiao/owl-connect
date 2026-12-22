package services

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

const lingvanexTranslationAPIBaseURL = "https://api-gl.lingvanex.com"

// lingvanexTranslationAPIExecutor implements the Lingvanex translation actions.
type lingvanexTranslationAPIExecutor struct {
	client  *http.Client
	baseURL string
}

func newLingvanexTranslationAPIExecutor() *lingvanexTranslationAPIExecutor {
	return &lingvanexTranslationAPIExecutor{client: http.DefaultClient, baseURL: lingvanexTranslationAPIBaseURL}
}

func (e *lingvanexTranslationAPIExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	auth, err := resolveAPIKey(req.Credentials, "Lingvanex Translation API", apiKeyQuery("key"))
	if err != nil {
		return nil, err
	}

	const translationPath = "/language/translate/v2"
	path := translationPath
	method := http.MethodGet
	params := url.Values{}
	switch req.ActionID {
	case "lingvanex_translation_api.translate_text":
		method = http.MethodPost
		texts, err := lingvanexTextInput(req.Input["q"], "q")
		if err != nil {
			return nil, err
		}
		target, err := providerInputString(req.Input, "target")
		if err != nil {
			return nil, err
		}
		for _, text := range texts {
			params.Add("q", text)
		}
		params.Set("target", target)
		for _, name := range []string{"source", "format", "model"} {
			if value := providerOptionalString(req.Input, name); value != "" {
				params.Set(name, value)
			}
		}
	case "lingvanex_translation_api.detect_language":
		method = http.MethodPost
		path = translationPath + "/detect"
		texts, err := lingvanexTextInput(req.Input["q"], "q")
		if err != nil {
			return nil, err
		}
		for _, text := range texts {
			params.Add("q", text)
		}
	case "lingvanex_translation_api.list_languages":
		path = translationPath + "/languages"
		for _, name := range []string{"target", "model"} {
			if value := providerOptionalString(req.Input, name); value != "" {
				params.Set(name, value)
			}
		}
	default:
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	params.Set(auth.QueryName, auth.QueryValue)
	raw, status, err := doProviderCall(ctx, e.client, providerCall{
		Method: method,
		URL:    e.baseURL + path + "?" + params.Encode(),
	})
	if err != nil {
		return nil, providerRedactError(err, auth.QueryValue)
	}
	payload, decodeErr := providerJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, lingvanexResponseError(payload, raw, status)
	}
	if decodeErr != nil {
		return nil, decodeErr
	}
	root, ok := payload.(map[string]any)
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "Lingvanex returned an invalid response.")
	}
	data, ok := root["data"].(map[string]any)
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "Lingvanex returned an invalid response.")
	}

	switch req.ActionID {
	case "lingvanex_translation_api.translate_text":
		return map[string]any{"translations": lingvanexTranslations(data["translations"]), "raw": root}, nil
	case "lingvanex_translation_api.detect_language":
		return map[string]any{"detections": lingvanexDetections(data["detections"]), "raw": root}, nil
	default:
		return map[string]any{"languages": lingvanexLanguages(data["languages"]), "raw": root}, nil
	}
}

func lingvanexTextInput(value any, field string) ([]string, error) {
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return nil, runtimeErr(ErrInvalidInput, "%s must be a non-empty string.", field)
		}

		return []string{typed}, nil
	case []any:
		if len(typed) == 0 {
			return nil, runtimeErr(ErrInvalidInput, "%s must not be empty.", field)
		}
		texts := make([]string, 0, len(typed))
		for index, item := range typed {
			text, ok := item.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return nil, runtimeErr(ErrInvalidInput, "%s[%d] must be a non-empty string.", field, index)
			}
			texts = append(texts, text)
		}

		return texts, nil
	default:
		return nil, runtimeErr(ErrInvalidInput, "%s must be a non-empty string or string array.", field)
	}
}

func lingvanexResponseError(payload any, raw []byte, status int) error {
	message := ""
	if object, ok := payload.(map[string]any); ok {
		message = stringOrEmpty(object["message"])
		if message == "" {
			message = stringOrEmpty(object["error"])
		}
	} else if text, ok := payload.(string); ok {
		message = strings.TrimSpace(text)
	}
	if message == "" && len(raw) > 0 && raw[0] != '{' {
		message = strings.TrimSpace(string(raw))
	}

	return providerStatusError(status, message)
}

func lingvanexTranslations(value any) []any {
	items, _ := value.([]any)
	translations := make([]any, 0, len(items))
	for _, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			continue
		}
		translations = append(translations, map[string]any{
			"translatedText":         stringOrEmpty(object["translatedText"]),
			"detectedSourceLanguage": nullableString(object["detectedSourceLanguage"]),
			"model":                  nullableString(object["model"]),
			"raw":                    object,
		})
	}

	return translations
}

func lingvanexDetections(value any) []any {
	groups, _ := value.([]any)
	detections := make([]any, 0, len(groups))
	for _, group := range groups {
		items, _ := group.([]any)
		candidates := make([]any, 0, len(items))
		for _, item := range items {
			object, ok := item.(map[string]any)
			if !ok {
				continue
			}
			candidates = append(candidates, map[string]any{
				"language":   stringOrEmpty(object["language"]),
				"isReliable": nullableBool(object["isReliable"]),
				"confidence": nullableNumber(object["confidence"]),
				"raw":        object,
			})
		}
		detections = append(detections, candidates)
	}

	return detections
}

func lingvanexLanguages(value any) []any {
	items, _ := value.([]any)
	languages := make([]any, 0, len(items))
	for _, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			continue
		}
		languages = append(languages, map[string]any{
			"language": stringOrEmpty(object["language"]),
			"name":     nullableString(object["name"]),
			"raw":      object,
		})
	}

	return languages
}
