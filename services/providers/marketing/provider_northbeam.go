package marketing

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

const northbeamAPIBaseURL = "https://api.northbeam.io/v1"

type northbeamExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNorthbeamExecutor() *northbeamExecutor {
	return &northbeamExecutor{client: http.DefaultClient, baseURL: northbeamAPIBaseURL}
}

var northbeamPaths = map[string]string{
	"northbeam.list_metrics":            "/exports/metrics",
	"northbeam.list_attribution_models": "/exports/attribution-models",
	"northbeam.list_breakdowns":         "/exports/breakdowns",
	"northbeam.list_spend":              "/spend",
	"northbeam.list_hourly_spend":       "/spend_hourly",
}

func (e *northbeamExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := northbeamPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Northbeam Connection credential is required.")
	}
	var credential struct {
		APIKey   string `json:"apiKey"`
		ClientID string `json:"clientId"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Northbeam Connection credential must be JSON.")
	}
	if strings.TrimSpace(credential.APIKey) == "" || strings.TrimSpace(credential.ClientID) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Northbeam Connection needs apiKey and clientId.")
	}

	query := url.Values{}
	for key, value := range req.Input {
		if value == nil {
			continue
		}
		text := northbeamScalar(value)
		if text != "" {
			query.Set(key, text)
		}
	}
	call := providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL + path + "?" + query.Encode(),
		Headers: map[string]string{
			"Authorization":  credential.APIKey,
			"data-client-id": credential.ClientID,
			"accept":         "application/json",
		},
	}

	return providers.ProviderRequestJSON(ctx, e.client, call, credential.APIKey)
}

func northbeamScalar(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(typed)
	case int:
		return strconv.Itoa(typed)
	default:
		return ""
	}
}
