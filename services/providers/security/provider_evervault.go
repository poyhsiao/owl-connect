package security

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const evervaultBaseURL = "https://api.evervault.com"

type evervaultCredential struct {
	APIKey string `json:"apiKey"`
	AppID  string `json:"appId"`
}

type evervaultExecutor struct {
	client  *http.Client
	baseURL string
}

func NewEvervaultExecutor() *evervaultExecutor {
	return &evervaultExecutor{client: http.DefaultClient, baseURL: evervaultBaseURL}
}

var evervaultActions = map[string]string{
	"evervault.encrypt_json":  "/encrypt",
	"evervault.decrypt_json":  "/decrypt",
	"evervault.inspect_token": "/inspect",
}

func (e *evervaultExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := evervaultActions[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	key, err := providers.ParseAPIKeyCredential(req.Credentials, "Evervault")
	if err != nil {
		return nil, err
	}
	var credential evervaultCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Evervault Connection credential must be JSON with apiKey and appId.")
	}
	credential.AppID = strings.TrimSpace(credential.AppID)
	if credential.AppID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Evervault Connection credential needs appId.")
	}

	var body any
	if req.ActionID == "evervault.inspect_token" {
		token, err := providers.ProviderInputString(req.Input, "token")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"token": token}
	} else {
		value, present := req.Input["value"]
		if !present || value == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "value is required.")
		}
		body = value
	}

	basic := base64.StdEncoding.EncodeToString([]byte(credential.AppID + ":" + key))
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Body:    body,
		Headers: map[string]string{"Authorization": "Basic " + basic},
	})
	if err != nil {
		return nil, evervaultRedact(providers.ProviderRedactError(err, key), basic)
	}
	if status < 200 || status >= 300 {
		upstreamErr := providers.ProviderStatusError(status, evervaultErrorMessage(raw))
		return nil, evervaultRedact(providers.ProviderRedactError(upstreamErr, key), basic)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Evervault returned invalid JSON."), key)
	}
	if req.ActionID == "evervault.inspect_token" {
		return value, nil
	}
	return map[string]any{"value": value}, nil
}

func evervaultRedact(err error, secret string) error {
	if err == nil || secret == "" {
		return err
	}
	return providers.ProviderRedactError(err, secret)
}

func evervaultErrorMessage(raw []byte) string {
	object, err := providers.ProviderJSONObject(raw, "")
	if err != nil {
		return ""
	}
	for _, key := range []string{"detail", "title", "message"} {
		if message := providers.ProviderOptionalString(object, key); message != "" {
			return message
		}
	}
	return ""
}
