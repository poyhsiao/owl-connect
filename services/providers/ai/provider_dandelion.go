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

const dandelionAPIBaseURL = "https://api.dandelion.eu"

// dandelionExecutor implements the Dandelion text analysis actions.
type dandelionExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDandelionExecutor() *dandelionExecutor {
	return &dandelionExecutor{client: http.DefaultClient, baseURL: dandelionAPIBaseURL}
}

var dandelionActionNames = map[string]bool{
	"dandelion.extract_entities":        true,
	"dandelion.analyze_sentiment":       true,
	"dandelion.detect_language":         true,
	"dandelion.compare_text_similarity": true,
}

func (e *dandelionExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !dandelionActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Dandelion API", providers.APIKeyFormBody("token"))
	if err != nil {
		return nil, err
	}

	var path string
	form := url.Values{}
	switch req.ActionID {
	case "dandelion.extract_entities":
		text, err := providers.ProviderInputString(req.Input, "text")
		if err != nil {
			return nil, err
		}
		include, err := dandelionStringList(req.Input, "include")
		if err != nil {
			return nil, err
		}
		path = "/datatxt/nex/v1/"
		form.Set("text", text)
		dandelionSetOptional(&form, req.Input, "language", "lang")
		if err := dandelionSetOptionalNumber(&form, req.Input, "minimumConfidence", "min_confidence"); err != nil {
			return nil, err
		}
		if err := dandelionSetOptionalNumber(&form, req.Input, "maximumEntities", "top_entities"); err != nil {
			return nil, err
		}
		if include != "" {
			form.Set("include", include)
		}
		dandelionSetOptional(&form, req.Input, "country", "country")
	case "dandelion.analyze_sentiment":
		text, err := providers.ProviderInputString(req.Input, "text")
		if err != nil {
			return nil, err
		}
		path = "/datatxt/sent/v1/"
		form.Set("text", text)
		dandelionSetOptional(&form, req.Input, "language", "lang")
	case "dandelion.detect_language":
		text, err := providers.ProviderInputString(req.Input, "text")
		if err != nil {
			return nil, err
		}
		path = "/datatxt/li/v1/"
		form.Set("text", text)
		if clean, ok := req.Input["clean"]; ok && clean != nil {
			form.Set("clean", dandelionScalar(clean))
		}
	case "dandelion.compare_text_similarity":
		first, err := providers.ProviderInputString(req.Input, "firstText")
		if err != nil {
			return nil, err
		}
		second, err := providers.ProviderInputString(req.Input, "secondText")
		if err != nil {
			return nil, err
		}
		path = "/datatxt/sim/v1/"
		form.Set("text1", first)
		form.Set("text2", second)
		dandelionSetOptional(&form, req.Input, "language", "lang")
		if bow, ok := req.Input["bagOfWords"]; ok && bow != nil {
			form.Set("bow", dandelionScalar(bow))
		}
	}
	form.Set(auth.BodyName, auth.BodyValue)

	payload, err := e.request(ctx, secret, path, form)
	if err != nil {
		return nil, err
	}
	if req.ActionID == "dandelion.detect_language" {
		return dandelionLanguageResult(payload), nil
	}

	return payload, nil
}

func (e *dandelionExecutor) request(ctx context.Context, secret, path string, form url.Values) (any, error) {
	call := providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + path,
		Form:    form,
		Headers: map[string]string{"accept": "application/json"},
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(status, providers.ProviderRedactKey(strings.TrimSpace(string(raw)), secret)),
			secret,
		)
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	return payload, nil
}

func dandelionLanguageResult(payload any) any {
	record, ok := payload.(map[string]any)
	if !ok {
		return payload
	}
	detected, ok := record["detectedLangs"].([]any)
	if !ok {
		return payload
	}
	languages := make([]any, 0, len(detected))
	for _, item := range detected {
		lang, _ := item.(map[string]any)
		languages = append(languages, map[string]any{"language": lang["lang"], "confidence": lang["confidence"]})
	}

	return map[string]any{
		"timestamp":         record["timestamp"],
		"time":              record["time"],
		"detectedLanguages": languages,
	}
}

func dandelionSetOptional(form *url.Values, input map[string]any, inputName, formName string) {
	if value := providers.ProviderOptionalString(input, inputName); value != "" {
		form.Set(formName, value)
	}
}

func dandelionSetOptionalNumber(form *url.Values, input map[string]any, inputName, formName string) error {
	value, ok, err := providers.ProviderOptionalNumber(input, inputName)
	if err != nil {
		return err
	}
	if ok {
		form.Set(formName, dandelionNumber(value))
	}

	return nil
}

func dandelionStringList(input map[string]any, name string) (string, error) {
	value, ok := input[name]
	if !ok || value == nil {
		return "", nil
	}
	items, ok := value.([]any)
	if !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be an array of strings.", name)
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must be an array of strings.", name)
		}
		parts = append(parts, text)
	}

	return strings.Join(parts, ","), nil
}

func dandelionNumber(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func dandelionScalar(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		if typed {
			return "true"
		}
		return "false"
	case float64:
		return dandelionNumber(typed)
	case int:
		return dandelionNumber(float64(typed))
	default:
		return ""
	}
}
