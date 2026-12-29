package devtools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const htmlCssToImageBaseURL = "https://hcti.io"

type htmlCssToImageCredential struct {
	APIKey string `json:"apiKey"`
	UserID string `json:"userId"`
	Values struct {
		UserID string `json:"userId"`
	} `json:"values"`
	Metadata struct {
		UserID string `json:"userId"`
	} `json:"metadata"`
}

// htmlCssToImageExecutor implements HTML/CSS to Image rendering, batch and usage actions.
type htmlCssToImageExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHtmlCssToImageExecutor() *htmlCssToImageExecutor {
	return &htmlCssToImageExecutor{client: http.DefaultClient, baseURL: htmlCssToImageBaseURL}
}

func (e *htmlCssToImageExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "htmlcsstoimage.create_image", "htmlcsstoimage.create_batch_images", "htmlcsstoimage.delete_image",
		"htmlcsstoimage.delete_batch_images", "htmlcsstoimage.get_usage":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secrets, err := htmlCssToImageAuth(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "htmlcsstoimage.create_image":
		body, err := htmlCssToImageCreateBody(req.Input)
		if err != nil {
			return nil, err
		}
		return e.call(ctx, http.MethodPost, "/v1/image", body, auth, secrets)
	case "htmlcsstoimage.create_batch_images":
		body, err := htmlCssToImageBatchBody(req.Input)
		if err != nil {
			return nil, err
		}
		return e.call(ctx, http.MethodPost, "/v1/image/batch", body, auth, secrets)
	case "htmlcsstoimage.delete_image":
		imageID, err := providers.ProviderInputString(req.Input, "image_id")
		if err != nil {
			return nil, err
		}
		out, err := e.call(ctx, http.MethodDelete, "/v1/image/"+providers.JSEncode(imageID), nil, auth, secrets)
		if err != nil {
			return nil, err
		}
		_ = out
		return map[string]any{"accepted": true, "image_id": imageID}, nil
	case "htmlcsstoimage.delete_batch_images":
		ids, err := htmlCssToImageIDs(req.Input["ids"])
		if err != nil {
			return nil, err
		}
		_, err = e.call(ctx, http.MethodDelete, "/v1/image/batch", map[string]any{"ids": ids}, auth, secrets)
		if err != nil {
			return nil, err
		}
		return map[string]any{"accepted": true, "ids": ids}, nil
	default:
		return e.call(ctx, http.MethodGet, "/v1/usage", nil, auth, secrets)
	}
}

func htmlCssToImageAuth(credentials string) (string, []string, error) {
	var credential htmlCssToImageCredential
	if strings.TrimSpace(credentials) == "" || json.Unmarshal([]byte(credentials), &credential) != nil {
		return "", nil, contract.Errorf(contract.ErrCredentialInvalid, "The HTML/CSS to Image Connection credential must be JSON with apiKey and userId.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	userID := strings.TrimSpace(credential.UserID)
	if userID == "" {
		userID = strings.TrimSpace(credential.Values.UserID)
	}
	if userID == "" {
		userID = strings.TrimSpace(credential.Metadata.UserID)
	}
	if apiKey == "" || userID == "" {
		return "", nil, contract.Errorf(contract.ErrCredentialInvalid, "The HTML/CSS to Image Connection credential needs apiKey and userId.")
	}
	derived := base64.StdEncoding.EncodeToString([]byte(userID + ":" + apiKey))
	return "Basic " + derived, []string{apiKey, userID, derived}, nil
}

func (e *htmlCssToImageExecutor) call(ctx context.Context, method, path string, body any, auth string, secrets []string) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     e.baseURL + path,
		Body:    body,
		Headers: map[string]string{"authorization": auth},
	})
	if err != nil {
		return nil, htmlCssToImageRedactError(err, secrets)
	}
	payload := htmlCssToImagePayload(raw)
	if status < 200 || status >= 300 {
		return nil, htmlCssToImageRedactError(providers.ProviderStatusError(status, htmlCssToImageMessage(payload)), secrets)
	}
	return payload, nil
}

func htmlCssToImagePayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return map[string]any{}
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	return payload
}

func htmlCssToImageMessage(payload any) string {
	switch value := payload.(type) {
	case string:
		return value
	case map[string]any:
		for _, key := range []string{"message", "error", "detail"} {
			if text, ok := value[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	return ""
}

func htmlCssToImageRedactError(err error, secrets []string) error {
	for _, secret := range secrets {
		err = providers.ProviderRedactError(err, secret)
	}
	return err
}

func htmlCssToImageCreateBody(input map[string]any) (map[string]any, error) {
	html := input["html"]
	target := input["url"]
	htmlText := strings.TrimSpace(providers.ProviderStringOrEmpty(html))
	urlText := strings.TrimSpace(providers.ProviderStringOrEmpty(target))
	if (htmlText != "") == (urlText != "") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Exactly one of html or url is required.")
	}
	body := map[string]any{}
	if htmlText != "" {
		body["html"] = html
	} else {
		body["url"] = target
	}
	if err := htmlCssToImageRenderOptions(input, body); err != nil {
		return nil, err
	}
	return body, nil
}

func htmlCssToImageBatchBody(input map[string]any) (map[string]any, error) {
	defaultOptions := map[string]any{}
	if raw, ok := input["default_options"]; ok && raw != nil {
		object, ok := raw.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "default_options must be an object.")
		}
		if err := htmlCssToImageRenderOptions(object, defaultOptions); err != nil {
			return nil, err
		}
	}
	rawVariations, ok := input["variations"].([]any)
	if !ok || len(rawVariations) == 0 || len(rawVariations) > 25 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "variations must be an array of 1 to 25 items.")
	}
	variations := make([]any, 0, len(rawVariations))
	for _, item := range rawVariations {
		object, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "variations items must be objects.")
		}
		variation, err := htmlCssToImageCreateBody(object)
		if err != nil {
			return nil, err
		}
		variations = append(variations, variation)
	}
	return map[string]any{"default_options": defaultOptions, "variations": variations}, nil
}

func htmlCssToImageRenderOptions(input map[string]any, body map[string]any) error {
	for _, name := range []string{"css", "google_fonts"} {
		if text := providers.ProviderOptionalString(input, name); text != "" {
			body[name] = text
		}
	}
	for _, name := range []string{"selector", "timezone", "proxy_id"} {
		if text := providers.ProviderOptionalString(input, name); text != "" {
			body[name] = text
		}
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "ms_delay"); err != nil {
		return err
	} else if ok {
		if value < 0 {
			return contract.Errorf(contract.ErrInvalidInput, "ms_delay must be at least 0.")
		}
		body["ms_delay"] = value
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "max_wait_ms"); err != nil {
		return err
	} else if ok {
		if value < 500 || value > 10000 {
			return contract.Errorf(contract.ErrInvalidInput, "max_wait_ms must be from 500 to 10000.")
		}
		body["max_wait_ms"] = value
	}
	if value, ok, err := providers.ProviderOptionalNumber(input, "device_scale"); err != nil {
		return err
	} else if ok {
		if value < 0.1 || value > 3 {
			return contract.Errorf(contract.ErrInvalidInput, "device_scale must be from 0.1 to 3.")
		}
		body["device_scale"] = value
	}
	for _, name := range []string{"viewport_width", "viewport_height"} {
		if value, ok, err := providers.ProviderOptionalInt(input, name); err != nil {
			return err
		} else if ok {
			if value < 1 {
				return contract.Errorf(contract.ErrInvalidInput, "%s must be at least 1.", name)
			}
			body[name] = value
		}
	}
	if name := providers.ProviderOptionalString(input, "color_scheme"); name != "" {
		if name != "light" && name != "dark" {
			return contract.Errorf(contract.ErrInvalidInput, "color_scheme must be light or dark.")
		}
		body["color_scheme"] = name
	}
	for _, name := range []string{
		"render_when_ready", "full_screen", "block_consent_banners", "viewport_mobile",
		"viewport_landscape", "viewport_touch", "disable_twemoji",
	} {
		if value, ok := input[name].(bool); ok {
			body[name] = value
		}
	}
	return nil
}

func htmlCssToImageIDs(value any) ([]string, error) {
	items, ok := value.([]any)
	if !ok || len(items) == 0 || len(items) > 25 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "ids must be an array of 1 to 25 strings.")
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		id, ok := item.(string)
		if !ok || strings.TrimSpace(id) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "ids must contain non-empty strings.")
		}
		ids = append(ids, id)
	}
	return ids, nil
}
