package marketing

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	poperBaseURL            = "https://api.poper.ai/general/v1"
	poperPopupListPath      = "/popup/list"
	poperPopupResponsesPath = "/popup/responses"
)

// PoperExecutor implements Poper popup actions. The API key travels as the
// api_key field of an application/x-www-form-urlencoded request body.
type PoperExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewPoperExecutor() *PoperExecutor {
	return &PoperExecutor{}
}

func (e *PoperExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return poperBaseURL
}

func (e *PoperExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *PoperExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path := ""
	switch req.ActionID {
	case "poper.list_popups":
		path = poperPopupListPath
	case "poper.list_popup_responses":
		path = poperPopupResponsesPath
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Poper", providers.APIKeyFormBody("api_key"))
	if err != nil {
		return nil, err
	}

	form := url.Values{auth.BodyName: {auth.BodyValue}}
	if req.ActionID == "poper.list_popup_responses" {
		popupID, err := providers.ProviderInputString(req.Input, "popup_id")
		if err != nil {
			return nil, err
		}
		form.Set("popup_id", popupID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.baseURL() + path,
		Form:   form,
	})
	if err != nil {
		return nil, err
	}

	payload := poperPayload(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, poperErrorMessage(payload, status))
	}

	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Poper returned an invalid JSON object.")
	}

	return record, nil
}

func poperPayload(raw []byte) any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil
	}

	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return text
	}

	return payload
}

func poperErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		for _, field := range []string{"message", "error"} {
			if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return fmt.Sprintf("Poper request failed with HTTP %d.", status)
}
