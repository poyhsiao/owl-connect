package security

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

const neutrinoAPIBaseURL = "https://neutrinoapi.net"

type neutrinoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNeutrinoExecutor() *neutrinoExecutor {
	return &neutrinoExecutor{client: http.DefaultClient, baseURL: neutrinoAPIBaseURL}
}

var neutrinoPaths = map[string]string{
	"neutrino.validate_email":     "/email-validate",
	"neutrino.validate_phone":     "/phone-validate",
	"neutrino.get_ip_info":        "/ip-info",
	"neutrino.lookup_domain":      "/domain-lookup",
	"neutrino.check_ip_blocklist": "/ip-blocklist",
}

func (e *neutrinoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := neutrinoPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Neutrino API Connection credential is required.")
	}
	var credential struct {
		APIKey string `json:"apiKey"`
		UserID string `json:"userId"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Neutrino API Connection credential must be JSON.")
	}
	if strings.TrimSpace(credential.APIKey) == "" || strings.TrimSpace(credential.UserID) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Neutrino API Connection needs apiKey and userId.")
	}

	query := url.Values{}
	var required string
	switch req.ActionID {
	case "neutrino.validate_email":
		required = "email"
		neutrinoBoolQuery(query, req.Input, "fix-typos")
	case "neutrino.validate_phone":
		required = "number"
		if value := strings.ToUpper(providers.ProviderOptionalString(req.Input, "country-code")); value != "" {
			query.Set("country-code", value)
		}
		neutrinoStringQuery(query, req.Input, "ip")
	case "neutrino.get_ip_info":
		required = "ip"
		neutrinoBoolQuery(query, req.Input, "reverse-lookup")
	case "neutrino.lookup_domain":
		required = "host"
		neutrinoBoolQuery(query, req.Input, "live")
	case "neutrino.check_ip_blocklist":
		required = "ip"
		neutrinoBoolQuery(query, req.Input, "vpn-lookup")
	}
	main, err := providers.ProviderInputString(req.Input, required)
	if err != nil {
		return nil, err
	}
	query.Set(required, main)

	target := e.baseURL + path + "?" + query.Encode()
	call := providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
		Headers: map[string]string{
			"API-Key": credential.APIKey,
			"User-ID": credential.UserID,
			"accept":  "application/json",
		},
	}

	return providers.ProviderRequestJSON(ctx, e.client, call, credential.APIKey)
}

func neutrinoStringQuery(query url.Values, input map[string]any, name string) {
	if value := providers.ProviderOptionalString(input, name); value != "" {
		query.Set(name, value)
	}
}

func neutrinoBoolQuery(query url.Values, input map[string]any, name string) {
	if value, ok := input[name].(bool); ok {
		query.Set(name, strconv.FormatBool(value))
	}
}
