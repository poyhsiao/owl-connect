package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

type gotifyExecutor struct {
	client          *http.Client
	allowPrivateNet bool
}

func NewGotifyExecutor() *gotifyExecutor {
	return &gotifyExecutor{client: http.DefaultClient, allowPrivateNet: providers.AllowPrivateNetwork()}
}

var gotifyActionSpecs = map[string]providers.ActionSpec{
	"gotify.send_message": {
		Method: http.MethodPost,
		Path:   "/message",
		Body: []providers.ActionField{
			{Name: "message", Input: "message", Kind: providers.ActionString, Required: true},
			{Name: "title", Input: "title", Kind: providers.ActionString},
			{Name: "priority", Input: "priority", Kind: providers.ActionInt},
			{Name: "extras", Input: "extras", Kind: providers.ActionObject},
		},
	},
	"gotify.get_health":  {Method: http.MethodGet, Path: "/health"},
	"gotify.get_version": {Method: http.MethodGet, Path: "/version"},
}

type gotifyCredential struct {
	providers.APIKeyCredential
	BaseURL string `json:"baseUrl"`
}

func (e *gotifyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := gotifyActionSpecs[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Gotify", providers.APIKeyHeader("X-Gotify-Key", ""))
	if err != nil {
		return nil, err
	}
	var credential gotifyCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Gotify Connection credential must be JSON with an apiKey and baseUrl.")
	}
	if strings.TrimSpace(credential.BaseURL) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Gotify Connection credential needs a baseUrl.")
	}
	baseURL, err := providers.ResolveProviderBaseURL(credential.BaseURL, "Gotify", e.allowPrivateNet)
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", err.Error())
	}
	headers := map[string]string{}
	if req.ActionID == "gotify.send_message" {
		headers["X-Gotify-Key"] = secret
	} else {
		headers = nil
	}

	return providers.ExecuteActionSpec(ctx, e.client, baseURL, spec, req.Input, headers, secret)
}
