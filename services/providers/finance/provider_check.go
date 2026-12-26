package finance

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

const (
	checkSandboxAPIBaseURL    = "https://sandbox.checkhq.com"
	checkProductionAPIBaseURL = "https://api.checkhq.com"
)

type checkCredential struct {
	Environment string `json:"environment"`
}

// checkExecutor implements the Check address validation and tax agency read
// actions plus the Check proxy.
type checkExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCheckExecutor() *checkExecutor {
	return &checkExecutor{client: http.DefaultClient}
}

func (e *checkExecutor) apiBaseURL(environment string) string {
	if e.baseURL != "" {
		return strings.TrimRight(e.baseURL, "/")
	}
	if environment == "production" {
		return checkProductionAPIBaseURL
	}

	return checkSandboxAPIBaseURL
}

func (e *checkExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Check", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	var credential checkCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Check Connection credential must be JSON with an apiKey.")
	}
	environment, err := checkEnvironment(credential.Environment)
	if err != nil {
		return nil, err
	}
	baseURL := e.apiBaseURL(environment)

	switch req.ActionID {
	case "check.validate_address":
		return e.validateAddress(ctx, baseURL, auth, secret, req.Input)
	case "check.list_agencies":
		return e.listAgencies(ctx, baseURL, auth, secret, req.Input)
	case "check.get_agency":
		return e.getAgency(ctx, baseURL, auth, secret, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *checkExecutor) validateAddress(ctx context.Context, baseURL string, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	line1, err := providers.ProviderInputString(input, "line1")
	if err != nil {
		return nil, err
	}
	city, err := providers.ProviderInputString(input, "city")
	if err != nil {
		return nil, err
	}
	state, err := providers.ProviderInputString(input, "state")
	if err != nil {
		return nil, err
	}
	postalCode, err := providers.ProviderInputString(input, "postalCode")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"line1": line1, "city": city, "state": state, "postal_code": postalCode}
	if line2 := providers.ProviderOptionalString(input, "line2"); line2 != "" {
		body["line2"] = line2
	}
	if country := providers.ProviderOptionalString(input, "country"); country != "" {
		body["country"] = country
	}
	payload, err := e.request(ctx, baseURL, auth, secret, http.MethodPost, "/addresses/validate", nil, body)
	if err != nil {
		return nil, err
	}
	result, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "The Check address validation response was invalid.")
	}

	return map[string]any{"result": result}, nil
}

func (e *checkExecutor) listAgencies(ctx context.Context, baseURL string, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	query := url.Values{}
	for _, name := range []string{"ids", "jurisdictions"} {
		if values, ok := input[name].([]any); ok {
			queryName := "id"
			if name == "jurisdictions" {
				queryName = "jurisdiction"
			}
			for _, value := range values {
				if text, ok := value.(string); ok && text != "" {
					query.Add(queryName, text)
				}
			}
		}
	}
	if label := providers.ProviderOptionalString(input, "labelContains"); label != "" {
		query.Set("label_contains", label)
	}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if ok {
		query.Set("limit", strconv.Itoa(limit))
	}
	payload, err := e.request(ctx, baseURL, auth, secret, http.MethodGet, "/agencies", query, nil)
	if err != nil {
		return nil, err
	}
	page, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "The Check agency list response was invalid.")
	}
	agencies := make([]any, 0)
	if results, ok := page["results"].([]any); ok {
		agencies = make([]any, 0, len(results))
		for _, item := range results {
			agency, err := checkAgency(item)
			if err != nil {
				return nil, err
			}
			agencies = append(agencies, agency)
		}
	}

	return map[string]any{
		"next":     checkNullableString(page["next"]),
		"previous": checkNullableString(page["previous"]),
		"agencies": agencies,
		"raw":      page,
	}, nil
}

func (e *checkExecutor) getAgency(ctx context.Context, baseURL string, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	id, err := providers.ProviderInputString(input, "id")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, baseURL, auth, secret, http.MethodGet, "/agencies/"+url.PathEscape(id), nil, nil)
	if err != nil {
		return nil, err
	}
	agency, err := checkAgency(payload)
	if err != nil {
		return nil, err
	}

	return map[string]any{"agency": agency}, nil
}

func (e *checkExecutor) request(ctx context.Context, baseURL string, auth providers.APIKeyAuth, secret, method, path string, query url.Values, body any) (any, error) {
	target := baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(checkErrorMessage(payload), secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}

	return payload, nil
}

func checkErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	if record, ok := payload.(map[string]any); ok {
		if object, ok := record["error"].(map[string]any); ok {
			if text, ok := object["message"].(string); ok && text != "" {
				return text
			}
			if text, ok := object["type"].(string); ok && text != "" {
				return text
			}
		}
		if text, ok := record["message"].(string); ok && text != "" {
			return text
		}
	}

	return "Check request failed."
}

func checkAgency(value any) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "The Check agency response was invalid.")
	}
	id, idOK := record["id"].(string)
	label, labelOK := record["label"].(string)
	jurisdiction, jurisdictionOK := record["jurisdiction"].(string)
	if !idOK || !labelOK || !jurisdictionOK {
		return nil, contract.Errorf(contract.ErrProviderRequest, "The Check agency response was invalid.")
	}

	return map[string]any{"id": id, "label": label, "jurisdiction": jurisdiction, "raw": record}, nil
}

func checkNullableString(value any) any {
	if value == nil {
		return nil
	}
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func checkEnvironment(value string) (string, error) {
	environment := strings.ToLower(strings.TrimSpace(value))
	if environment == "" {
		environment = "sandbox"
	}
	if environment != "sandbox" && environment != "production" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Check Connection environment must be sandbox or production.")
	}

	return environment, nil
}

type checkProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewCheckProxy() *checkProxy {
	return &checkProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "Authorization", "Bearer " + apiKey
			},
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
	}
}

func (p *checkProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Check")
	if err != nil {
		return nil, err
	}
	var credential checkCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Check Connection credential must be JSON with an apiKey.")
	}
	environment, err := checkEnvironment(credential.Environment)
	if err != nil {
		return nil, err
	}
	baseURL := checkSandboxAPIBaseURL
	if environment == "production" {
		baseURL = checkProductionAPIBaseURL
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Check Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
