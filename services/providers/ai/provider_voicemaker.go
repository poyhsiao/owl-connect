package ai

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const voicemakerAPIBaseURL = "https://developer.voicemaker.in"

// voicemakerExecutor implements the Voicemaker voice listing and TTS actions.
type voicemakerExecutor struct {
	client  *http.Client
	baseURL string
}

func NewVoicemakerExecutor() *voicemakerExecutor {
	return &voicemakerExecutor{client: http.DefaultClient, baseURL: voicemakerAPIBaseURL}
}

func (e *voicemakerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Voicemaker", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var path string
	switch req.ActionID {
	case "voicemaker.list_voices":
		path = "/api/v1/voice/list"
	case "voicemaker.generate_tts":
		path = "/api/v1/voice/convert"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.baseURL + path,
		Body:    req.Input,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}

	payload, err := providers.ProviderJSONObject(raw, "Voicemaker response")
	if err != nil || (status < 200 || status >= 300) {
		if status < 200 || status >= 300 {
			return nil, providers.ProviderStatusError(status, "Voicemaker request failed.")
		}

		return nil, contract.Errorf(contract.ErrProviderRequest, "Voicemaker request failed.")
	}

	if req.ActionID == "voicemaker.list_voices" {
		voices := []any{}
		if data, ok := payload["data"].(map[string]any); ok {
			if list, ok := data["voices_list"].([]any); ok {
				voices = list
			}
		}

		return map[string]any{"voices": voices}, nil
	}

	return map[string]any{
		"audioUrl":          payload["path"],
		"usedChars":         payload["usedChars"],
		"remainingChars":    payload["remainChars"],
		"remainingKeyChars": payload["remainKeyChars"],
	}, nil
}
