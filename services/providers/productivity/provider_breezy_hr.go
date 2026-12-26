package productivity

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const breezyHRBaseURL = "https://api.breezy.hr/v3"

// breezyHRExecutor implements the Breezy HR recruiting read actions.
type breezyHRExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBreezyHRExecutor() *breezyHRExecutor {
	return &breezyHRExecutor{client: http.DefaultClient, baseURL: breezyHRBaseURL}
}

func (e *breezyHRExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Breezy HR", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "breezy_hr.get_current_user":
		payload, err := e.request(ctx, auth, secret, "/user", nil, false)
		if err != nil {
			return nil, err
		}
		user, err := breezyHRRecord(payload, "user")
		if err != nil {
			return nil, err
		}
		return map[string]any{"user": user, "raw": payload}, nil
	case "breezy_hr.list_companies":
		payload, err := e.request(ctx, auth, secret, "/companies", nil, false)
		if err != nil {
			return nil, err
		}
		companies, err := breezyHRArray(payload, "companies")
		if err != nil {
			return nil, err
		}
		return map[string]any{"companies": companies, "raw": payload}, nil
	case "breezy_hr.get_company":
		companyID, err := providers.ProviderInputString(req.Input, "companyId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, "/company/"+url.PathEscape(companyID), nil, false)
		if err != nil {
			return nil, err
		}
		company, err := breezyHRRecord(payload, "company")
		if err != nil {
			return nil, err
		}
		return map[string]any{"company": company, "raw": payload}, nil
	case "breezy_hr.list_positions":
		companyID, err := providers.ProviderInputString(req.Input, "companyId")
		if err != nil {
			return nil, err
		}
		query, err := breezyHRPaginationQuery(req.Input)
		if err != nil {
			return nil, err
		}
		if state := providers.ProviderOptionalString(req.Input, "state"); state != "" {
			query.Set("state", state)
		}
		if sort := providers.ProviderOptionalString(req.Input, "sort"); sort != "" {
			query.Set("sort", sort)
		}
		payload, err := e.request(ctx, auth, secret, "/company/"+url.PathEscape(companyID)+"/positions", query, false)
		if err != nil {
			return nil, err
		}
		positions, err := breezyHRArray(payload, "positions")
		if err != nil {
			return nil, err
		}
		return map[string]any{"positions": positions, "raw": payload}, nil
	case "breezy_hr.get_position":
		companyID, positionID, err := breezyHRPositionIDs(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, "/company/"+url.PathEscape(companyID)+"/position/"+url.PathEscape(positionID), nil, false)
		if err != nil {
			return nil, err
		}
		position, err := breezyHRRecord(payload, "position")
		if err != nil {
			return nil, err
		}
		return map[string]any{"position": position, "raw": payload}, nil
	case "breezy_hr.list_position_candidates":
		companyID, positionID, err := breezyHRPositionIDs(req.Input)
		if err != nil {
			return nil, err
		}
		query, err := breezyHRPaginationQuery(req.Input)
		if err != nil {
			return nil, err
		}
		if sort := providers.ProviderOptionalString(req.Input, "sort"); sort != "" {
			query.Set("sort", sort)
		}
		payload, err := e.request(ctx, auth, secret, "/company/"+url.PathEscape(companyID)+"/position/"+url.PathEscape(positionID)+"/candidates", query, false)
		if err != nil {
			return nil, err
		}
		candidates, err := breezyHRArray(payload, "candidates")
		if err != nil {
			return nil, err
		}
		return map[string]any{"candidates": candidates, "raw": payload}, nil
	case "breezy_hr.get_candidate":
		companyID, positionID, err := breezyHRPositionIDs(req.Input)
		if err != nil {
			return nil, err
		}
		candidateID, err := providers.ProviderInputString(req.Input, "candidateId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, "/company/"+url.PathEscape(companyID)+"/position/"+url.PathEscape(positionID)+"/candidate/"+url.PathEscape(candidateID), nil, false)
		if err != nil {
			return nil, err
		}
		candidate, err := breezyHRRecord(payload, "candidate")
		if err != nil {
			return nil, err
		}
		return map[string]any{"candidate": candidate, "raw": payload}, nil
	case "breezy_hr.search_candidates_by_email":
		companyID, err := providers.ProviderInputString(req.Input, "companyId")
		if err != nil {
			return nil, err
		}
		email, err := providers.ProviderInputString(req.Input, "emailAddress")
		if err != nil {
			return nil, err
		}
		query := url.Values{"email_address": {strings.ToLower(email)}}
		payload, err := e.request(ctx, auth, secret, "/company/"+url.PathEscape(companyID)+"/candidates/search", query, false)
		if err != nil {
			return nil, err
		}
		candidates, err := breezyHRArray(payload, "candidates")
		if err != nil {
			return nil, err
		}
		return map[string]any{"candidates": candidates, "raw": payload}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity reads the current user to prove the personal access token.
func (e *breezyHRExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(credential, "Breezy HR", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return "", err
	}
	payload, err := e.request(ctx, auth, secret, "/user", nil, true)
	if err != nil {
		return "", err
	}
	user, err := breezyHRRecord(payload, "user")
	if err != nil {
		return "", err
	}
	if id, ok := user["_id"].(string); ok && strings.TrimSpace(id) != "" {
		return id, nil
	}

	return "api_key", nil
}

func (e *breezyHRExecutor) request(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret, path string,
	query url.Values,
	validate bool,
) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"accept": "application/json"}
	if auth.HeaderName != "" {
		headers[auth.HeaderName] = auth.HeaderValue
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := breezyHRPayload(raw)
	if status < 200 || status >= 300 {
		return nil, breezyHRStatusError(status, payload, secret, validate)
	}

	return payload, nil
}

func breezyHRPayload(raw []byte) any {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return string(raw)
	}

	return payload
}

func breezyHRStatusError(status int, payload any, secret string, validate bool) error {
	message := providers.ProviderRedactKey(breezyHRErrorMessage(payload), secret)
	if message == "" {
		message = http.StatusText(status)
	}
	if message == "" {
		message = fmt.Sprintf("breezy_hr request failed with HTTP %d", status)
	}
	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		if validate {
			return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}
		return providers.ProviderStatusError(status, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func breezyHRErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if errorRecord, ok := record["error"].(map[string]any); ok {
		for _, key := range []string{"message", "type"} {
			if text, ok := errorRecord[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	for _, key := range []string{"message", "error"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}

func breezyHRArray(payload any, label string) ([]any, error) {
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Breezy HR returned an invalid %s response.", label)
	}

	return items, nil
}

func breezyHRRecord(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Breezy HR returned an invalid %s response.", label)
	}

	return record, nil
}

func breezyHRPositionIDs(input map[string]any) (string, string, error) {
	companyID, err := providers.ProviderInputString(input, "companyId")
	if err != nil {
		return "", "", err
	}
	positionID, err := providers.ProviderInputString(input, "positionId")
	if err != nil {
		return "", "", err
	}

	return companyID, positionID, nil
}

func breezyHRPaginationQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	for inputKey, queryKey := range map[string]string{"pageSize": "page_size", "page": "page"} {
		value, ok, err := providers.ProviderOptionalNumber(input, inputKey)
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set(queryKey, strconv.FormatFloat(value, 'f', -1, 64))
		}
	}

	return query, nil
}

type breezyHRProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewBreezyHRProxy() *breezyHRProxy {
	return &breezyHRProxy{forward: &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(apiKey string) (string, string) {
			return "Authorization", apiKey
		},
	}}
}

func (p *breezyHRProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Breezy HR")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": breezyHRBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Breezy HR Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return response, nil
}
