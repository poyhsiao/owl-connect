package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const planlyDefaultBaseURL = "https://app.planly.com/api"

type planlyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPlanlyExecutor() *planlyExecutor {
	return &planlyExecutor{client: http.DefaultClient, baseURL: planlyDefaultBaseURL}
}

var planlyEndpoints = map[string]string{
	"planly.list_teams":            "/teams/list",
	"planly.list_channels":         "/v2/channels/list",
	"planly.import_media":          "/v2/media/import-from-url",
	"planly.list_media":            "/v2/media/list",
	"planly.delete_media":          "/v2/media/delete",
	"planly.create_schedules":      "/v2/schedules/create",
	"planly.list_schedules":        "/v2/schedules/list",
	"planly.list_pinterest_boards": "",
}

func (e *planlyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ProviderAPIKey(req.Credentials, "Planly", true)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Planly Connection credential needs an apiKey.")
	}
	endpoint, ok := planlyEndpoints[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var rawBody string
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + secret}
	if req.ActionID == "planly.list_pinterest_boards" {
		channelID, err := providers.ProviderInputString(input, "channelId")
		if err != nil {
			return nil, err
		}
		if channelID == "." || channelID == ".." {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid Pinterest channel ID.")
		}
		endpoint = "/v2/pinterest/get-board-list/" + url.PathEscape(channelID)
	} else if req.ActionID != "planly.list_teams" {
		encoded, err := json.Marshal(input)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Planly request body is invalid.")
		}
		rawBody = string(encoded)
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     providers.ProviderURL(strings.TrimRight(e.baseURL, "/"), endpoint, nil),
		Headers: headers,
		RawBody: rawBody,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error")
		if message == "" {
			message = "Planly request failed"
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Planly returned invalid JSON (HTTP %d).", status)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Planly returned an invalid response object.")
	}
	if upstream, ok := record["error"]; ok && upstream != nil {
		message := providers.ProviderExtractErrorMessage(raw)
		if message == "" {
			message = "Planly request failed"
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", providers.ProviderRedactKey(message, secret))
	}
	return record, nil
}
