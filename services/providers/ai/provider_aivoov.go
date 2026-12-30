package ai

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const aivoovBaseURL = "https://aivoov.com/api/v8"

// aivoovExecutor implements the AiVOOV voice listing and audio generation actions.
type aivoovExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAivoovExecutor() *aivoovExecutor {
	return &aivoovExecutor{client: http.DefaultClient, baseURL: aivoovBaseURL}
}

func (e *aivoovExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "aivoov.list_voices":
		return e.listVoices(ctx, req)
	case "aivoov.create_audio":
		return e.createAudio(ctx, req)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *aivoovExecutor) listVoices(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "AiVOOV", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	endpoint := e.baseURL + "/voices"
	if languageCode := providers.ProviderOptionalString(req.Input, "languageCode"); languageCode != "" {
		endpoint += "?" + url.Values{"language_code": {languageCode}}.Encode()
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     endpoint,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	if status < 200 || status >= 300 {
		return nil, aivoovStatusError(status, providers.ProviderRedactKey(aivoovErrorMessage(raw, status), auth.HeaderValue))
	}

	return aivoovJSON(raw)
}

func (e *aivoovExecutor) createAudio(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "AiVOOV", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	form, err := aivoovSegmentsForm(req.Input["segments"])
	if err != nil {
		return nil, err
	}

	raw, status, err := e.postForm(ctx, e.baseURL+"/create", auth.HeaderValue, form)
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	if status < 200 || status >= 300 {
		return nil, aivoovStatusError(status, providers.ProviderRedactKey(aivoovErrorMessage(raw, status), auth.HeaderValue))
	}

	return aivoovJSON(raw)
}

func aivoovSegmentsForm(value any) (url.Values, error) {
	segments, ok := value.([]any)
	if !ok || len(segments) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "segments must be a non-empty array.")
	}
	form := url.Values{}
	for _, item := range segments {
		segment, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "segment must be an object.")
		}
		voiceID := providers.ProviderOptionalString(segment, "voiceId")
		text := providers.ProviderOptionalString(segment, "text")
		if voiceID == "" || text == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "segment.voiceId and segment.text are required.")
		}
		form.Add("voice_id[]", voiceID)
		form.Add("transcribe_text[]", text)
		for _, field := range []struct {
			form  string
			input string
		}{
			{"transcribe_ssml_pitch_rate[]", "pitchRate"},
			{"transcribe_ssml_spk_rate[]", "speakingRate"},
			{"transcribe_ssml_volume[]", "volume"},
		} {
			control, err := aivoovSSMLControl(segment[field.input])
			if err != nil {
				return nil, err
			}
			form.Add(field.form, control)
		}
	}

	return form, nil
}

func aivoovSSMLControl(value any) (string, error) {
	if value == nil || value == "default" {
		return "default", nil
	}
	if number, ok := value.(float64); ok && number == float64(int(number)) {
		return fmt.Sprintf("%d", int(number)), nil
	}

	return "", contract.Errorf(contract.ErrInvalidInput, "ssml controls must be integer or default.")
}

// postForm sends the form-encoded AiVOOV request; doProviderCall only speaks
// JSON bodies.
func (e *aivoovExecutor) postForm(ctx context.Context, endpoint, apiKey string, form url.Values) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(ctx, providers.ProviderRequestTimeout)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, 0, contract.Errorf(contract.ErrInvalidInput, "The provider request URL is invalid.")
	}
	request.Header.Set("accept", "application/json")
	request.Header.Set("user-agent", providers.ProviderUserAgent)
	request.Header.Set("content-type", "application/x-www-form-urlencoded")
	request.Header.Set("x-api-key", apiKey)

	response, err := providers.ProviderHTTPClient(ctx, e.client).Do(request)
	if err != nil {
		return nil, 0, contract.Errorf(contract.ErrProviderRequest, "Provider request failed: %s.", err)
	}
	defer response.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(response.Body, providers.ProviderMaxResponseBytes+1))
	if err != nil {
		return nil, response.StatusCode, contract.Errorf(contract.ErrProviderRequest, "Reading the provider response failed: %s.", err)
	}
	if int64(len(raw)) > providers.ProviderMaxResponseBytes {
		return nil, response.StatusCode, contract.Errorf(contract.ErrProviderRequest, "The provider response exceeded %d bytes.", providers.ProviderMaxResponseBytes)
	}

	return raw, response.StatusCode, nil
}

func aivoovJSON(raw []byte) (any, error) {
	if strings.TrimSpace(string(raw)) == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "aivoov returned invalid JSON.")
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "aivoov returned invalid JSON.")
	}

	return payload, nil
}

func aivoovStatusError(status int, message string) error {
	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	case status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func aivoovErrorMessage(raw []byte, status int) string {
	text := string(raw)
	if text == "" {
		return fmt.Sprintf("aivoov request failed with %d", status)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err == nil {
		if record, ok := payload.(map[string]any); ok {
			for _, name := range []string{"message", "error"} {
				if message, ok := record[name].(string); ok && strings.TrimSpace(message) != "" {
					return strings.TrimSpace(message)
				}
			}
		}
	}

	return text
}
