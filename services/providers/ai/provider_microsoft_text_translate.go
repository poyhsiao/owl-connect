package ai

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

const (
	microsoftTextTranslateAPIBaseURL = "https://api.cognitive.microsofttranslator.com"
	microsoftTextTranslateAPIVersion = "3.0"
)

type microsoftTextTranslateExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMicrosoftTextTranslateExecutor() *microsoftTextTranslateExecutor {
	return &microsoftTextTranslateExecutor{client: http.DefaultClient, baseURL: microsoftTextTranslateAPIBaseURL}
}

func (e *microsoftTextTranslateExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "microsoft_text_translate.translate_text", "microsoft_text_translate.detect_language",
		"microsoft_text_translate.transliterate_text", "microsoft_text_translate.break_sentences",
		"microsoft_text_translate.dictionary_lookup", "microsoft_text_translate.dictionary_examples",
		"microsoft_text_translate.get_languages":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Microsoft Text Translate",
		providers.APIKeyHeader("Ocp-Apim-Subscription-Key", ""))
	if err != nil {
		return nil, err
	}
	var credential struct {
		Region string `json:"region"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Microsoft Text Translate Connection credential must be JSON with an apiKey.")
	}

	var path string
	query := url.Values{"api-version": {microsoftTextTranslateAPIVersion}}
	var body any
	acceptLanguage := ""
	maxChars := 0
	wrapResults := true

	switch req.ActionID {
	case "microsoft_text_translate.translate_text":
		path = "/translate"
		maxChars = 5_000
		to, err := microsoftTrimStringSlice(req.Input, "to", true)
		if err != nil {
			return nil, err
		}
		query["to"] = to
		microsoftAddQuery(query, req.Input, map[string]string{
			"from": "from", "textType": "textType", "category": "category",
			"profanityAction": "profanityAction", "profanityMarker": "profanityMarker",
			"fromScript": "fromScript", "includeAlignment": "includeAlignment",
			"includeSentenceLength": "includeSentenceLength",
		})
		if toScripts, err := microsoftTrimStringSlice(req.Input, "toScript", false); err != nil {
			return nil, err
		} else if len(toScripts) > 0 {
			query["toScript"] = toScripts
		}
		texts, err := microsoftTextBody(req.Input, maxChars)
		if err != nil {
			return nil, err
		}
		body = texts
	case "microsoft_text_translate.detect_language":
		path = "/detect"
		maxChars = 50_000
		texts, err := microsoftTextBody(req.Input, maxChars)
		if err != nil {
			return nil, err
		}
		body = texts
	case "microsoft_text_translate.transliterate_text":
		path = "/transliterate"
		maxChars = 5_000
		for inputName, queryName := range map[string]string{"language": "language", "fromScript": "fromScript", "toScript": "toScript"} {
			value, err := providers.ProviderInputString(req.Input, inputName)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", inputName)
			}
			query.Set(queryName, strings.TrimSpace(value))
		}
		texts, err := microsoftTextBody(req.Input, maxChars)
		if err != nil {
			return nil, err
		}
		body = texts
	case "microsoft_text_translate.break_sentences":
		path = "/breaksentence"
		maxChars = 50_000
		microsoftAddQuery(query, req.Input, map[string]string{"language": "language", "script": "script"})
		texts, err := microsoftTextBody(req.Input, maxChars)
		if err != nil {
			return nil, err
		}
		body = texts
	case "microsoft_text_translate.dictionary_lookup":
		path = "/dictionary/lookup"
		for inputName, queryName := range map[string]string{"from": "from", "to": "to"} {
			value, err := providers.ProviderInputString(req.Input, inputName)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", inputName)
			}
			query.Set(queryName, strings.TrimSpace(value))
		}
		texts, err := microsoftTextBody(req.Input, 0)
		if err != nil {
			return nil, err
		}
		body = texts
	case "microsoft_text_translate.dictionary_examples":
		path = "/dictionary/examples"
		for inputName, queryName := range map[string]string{"from": "from", "to": "to"} {
			value, err := providers.ProviderInputString(req.Input, inputName)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", inputName)
			}
			query.Set(queryName, strings.TrimSpace(value))
		}
		items, ok := req.Input["entries"].([]any)
		if !ok {
			items = []any{}
		}
		entries := []any{}
		for _, item := range items {
			object, _ := item.(map[string]any)
			if object == nil {
				object = map[string]any{}
			}
			entries = append(entries, map[string]any{"Text": object["sourceText"], "Translation": object["translationText"]})
		}
		body = entries
	default:
		path = "/languages"
		wrapResults = false
		if scopes, err := microsoftTrimStringSlice(req.Input, "scopes", false); err != nil {
			return nil, err
		} else if len(scopes) > 0 {
			query.Set("scope", strings.Join(scopes, ","))
		}
		acceptLanguage = providers.ProviderOptionalString(req.Input, "acceptLanguage")
	}

	headers := map[string]string{"Ocp-Apim-Subscription-Key": secret}
	if strings.TrimSpace(credential.Region) != "" {
		headers["Ocp-Apim-Subscription-Region"] = strings.TrimSpace(credential.Region)
	}
	if acceptLanguage != "" {
		headers["Accept-Language"] = acceptLanguage
	}
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode(),
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, err.Error()), secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(status, microsoftTranslateErrorMessage(payload, status)), secret)
	}
	if wrapResults {
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Azure Translator returned a non-array result.")
		}
		return map[string]any{"results": items}, nil
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Azure Translator returned invalid languages data.")
	}
	return map[string]any{"languages": object}, nil
}

func microsoftTrimStringSlice(input map[string]any, name string, required bool) ([]string, error) {
	items, ok := input[name].([]any)
	if !ok {
		if required {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
		return nil, nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s entries must be non-empty strings.", name)
		}
		out = append(out, strings.TrimSpace(text))
	}
	if required && len(out) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	return out, nil
}

func microsoftTextBody(input map[string]any, maxChars int) ([]any, error) {
	items, ok := input["texts"].([]any)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "texts must be a non-empty array of strings.")
	}
	total := 0
	body := make([]any, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "texts entries must be strings.")
		}
		total += len([]rune(text))
		body = append(body, map[string]any{"Text": text})
	}
	if maxChars > 0 && total > maxChars {
		return nil, contract.Errorf(contract.ErrInvalidInput, "texts cannot exceed %d characters in total.", maxChars)
	}
	return body, nil
}

func microsoftAddQuery(query url.Values, input map[string]any, fields map[string]string) {
	for inputName, queryName := range fields {
		value, ok := input[inputName]
		if !ok || value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			if typed != "" {
				query.Set(queryName, typed)
			}
		case bool:
			query.Set(queryName, microsoftBoolString(typed))
		case float64:
			query.Set(queryName, microsoftNumberString(typed))
		case int:
			query.Set(queryName, strconv.Itoa(typed))
		}
	}
}

func microsoftBoolString(value bool) string {
	return strconv.FormatBool(value)
}

func microsoftNumberString(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func microsoftTranslateErrorMessage(payload any, status int) string {
	object, ok := payload.(map[string]any)
	if ok {
		if nested, ok := object["error"].(map[string]any); ok {
			if text, ok := nested["message"].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
		if text, ok := object["message"].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	return "Azure Translator request failed with status " + strconv.Itoa(status)
}
