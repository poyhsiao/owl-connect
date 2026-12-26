package security

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const securityScorecardBaseURL = "https://api.securityscorecard.io"

type securityScorecardExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSecurityScorecardExecutor() *securityScorecardExecutor {
	return &securityScorecardExecutor{client: http.DefaultClient, baseURL: securityScorecardBaseURL}
}

func (e *securityScorecardExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "SecurityScorecard", providers.APIKeyHeader("Authorization", "Token "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	query := url.Values{}
	fields := map[string]any{}
	var path string
	switch req.ActionID {
	case "securityscorecard.list_portfolios":
		path = "/portfolios"
	case "securityscorecard.create_portfolio":
		method = http.MethodPost
		path = "/portfolios"
		fields = securityScorecardFields(input, "name", "description", "privacy", "team_id")
	case "securityscorecard.update_portfolio":
		id, err := securityScorecardSegment(input, "portfolio_id")
		if err != nil {
			return nil, err
		}
		method = http.MethodPut
		path = "/portfolios/" + id
		fields = securityScorecardFields(input, "name", "description", "privacy")
	case "securityscorecard.delete_portfolio":
		id, err := securityScorecardSegment(input, "portfolio_id")
		if err != nil {
			return nil, err
		}
		method = http.MethodDelete
		path = "/portfolios/" + id
	case "securityscorecard.list_portfolio_companies":
		id, err := securityScorecardSegment(input, "portfolio_id")
		if err != nil {
			return nil, err
		}
		path = "/portfolios/" + id + "/companies"
		for _, key := range []string{"grade", "had_breach_within_last_days", "industry", "issue_type", "status", "vulnerability"} {
			if value, ok := input[key]; ok && value != nil {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	case "securityscorecard.add_portfolio_company", "securityscorecard.remove_portfolio_company":
		id, err := securityScorecardSegment(input, "portfolio_id")
		if err != nil {
			return nil, err
		}
		domain, err := providers.ProviderInputString(input, "domain")
		if err != nil {
			return nil, err
		}
		domain, err = securityScorecardEncodeSegment(strings.ToLower(domain), "domain")
		if err != nil {
			return nil, err
		}
		path = "/portfolios/" + id + "/companies/" + domain
		if req.ActionID == "securityscorecard.add_portfolio_company" {
			method = http.MethodPut
		} else {
			method = http.MethodDelete
		}
	case "securityscorecard.get_company":
		id, err := securityScorecardSegment(input, "scorecard_identifier")
		if err != nil {
			return nil, err
		}
		path = "/companies/" + id
	case "securityscorecard.get_company_factors":
		id, err := securityScorecardSegment(input, "scorecard_identifier")
		if err != nil {
			return nil, err
		}
		path = "/companies/" + id + "/factors"
		for _, key := range []string{"severity", "severity_in"} {
			if value, ok := input[key]; ok && value != nil {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	case "securityscorecard.get_company_score_history":
		id, err := securityScorecardSegment(input, "scorecard_identifier")
		if err != nil {
			return nil, err
		}
		path = "/companies/" + id + "/history/score"
		for _, key := range []string{"from", "timing", "to"} {
			if value, ok := input[key]; ok && value != nil {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"Authorization": auth.HeaderValue, "accept": "application/json"}
	var body any
	if method != http.MethodGet && method != http.MethodDelete && len(fields) > 0 {
		body = fields
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(securityScorecardUpstreamError(raw, status, secret), secret)
	}
	if method == http.MethodDelete {
		return map[string]any{"success": true}, nil
	}
	return providers.ProviderJSONObject(raw, "SecurityScorecard")
}

func securityScorecardSegment(input map[string]any, name string) (string, error) {
	text, err := providers.ProviderInputString(input, name)
	if err != nil {
		return "", err
	}
	return securityScorecardEncodeSegment(text, name)
}

func securityScorecardEncodeSegment(text, name string) (string, error) {
	if text == "." || text == ".." {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must not be a dot path segment.", name)
	}
	return providers.JSEncode(text), nil
}

func securityScorecardFields(input map[string]any, keys ...string) map[string]any {
	fields := map[string]any{}
	for _, key := range keys {
		if value, ok := input[key]; ok && value != nil {
			fields[key] = value
		}
	}
	return fields
}

func securityScorecardUpstreamError(raw []byte, status int, secret string) error {
	message := "SecurityScorecard request failed"
	var payload any
	if json.Unmarshal(raw, &payload) == nil {
		if object, ok := payload.(map[string]any); ok {
			code := providers.ProviderStringOrEmpty(object["code"])
			text := providers.ProviderStringOrEmpty(object["message"])
			if text == "" {
				text = providers.ProviderStringOrEmpty(object["error"])
			}
			if nested, ok := object["error"].(map[string]any); ok {
				if text == "" {
					text = providers.ProviderStringOrEmpty(nested["message"])
				}
				if code == "" {
					code = providers.ProviderStringOrEmpty(nested["code"])
				}
			}
			if text != "" {
				if code != "" {
					text = code + ": " + text
				}
				message = text
			}
		}
	}
	return providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
}
