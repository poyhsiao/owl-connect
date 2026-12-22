package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const cloudflareAPIV4BaseURL = "https://api.cloudflare.com/client/v4"

type cloudflareEmailRoutingCredential struct {
	Email     string `json:"email"`
	APIKey    string `json:"apiKey"`
	AccountID string `json:"accountId"`
	ZoneID    string `json:"zoneId"`
}

// cloudflareEmailRoutingExecutor implements the Cloudflare Email Routing
// rules and destination address actions, the token/user identity query, and
// the Email Routing proxy.
type cloudflareEmailRoutingExecutor struct {
	client *http.Client
	apiURL string
}

func newCloudflareEmailRoutingExecutor() *cloudflareEmailRoutingExecutor {
	return &cloudflareEmailRoutingExecutor{client: http.DefaultClient, apiURL: cloudflareAPIV4BaseURL}
}

func (e *cloudflareEmailRoutingExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	credential, err := readCloudflareEmailRoutingCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "cloudflare_email_routing.list_routing_rules":
		explicitAccount := strings.TrimSpace(providerOptionalString(req.Input, "accountId"))
		explicitZone := strings.TrimSpace(providerOptionalString(req.Input, "zoneId"))
		if explicitAccount != "" && explicitZone != "" {
			return nil, runtimeErr(ErrInvalidInput, "accountId and zoneId are mutually exclusive")
		}
		zone := explicitZone
		if explicitAccount == "" && zone == "" {
			zone = credential.ZoneID
		}
		account := explicitAccount
		if account == "" {
			account = credential.AccountID
		}
		var scope string
		switch {
		case explicitAccount != "":
			scope = "accounts/" + url.PathEscape(explicitAccount)
		case zone != "":
			scope = "zones/" + url.PathEscape(zone)
		default:
			if account == "" {
				return nil, runtimeErr(ErrInvalidInput, "accountId is required")
			}
			scope = "accounts/" + url.PathEscape(account)
		}
		envelope, err := e.request(ctx, credential, http.MethodGet, "/"+scope+"/email/routing/rules", cloudflareListQuery(req.Input), nil, false)
		if err != nil {
			return nil, err
		}
		rules, err := cloudflareNormalizeRules(envelope["result"], "cloudflare routing rules")
		if err != nil {
			return nil, err
		}
		return map[string]any{"rules": rules, "resultInfo": cloudflareResultInfo(envelope["result_info"])}, nil
	case "cloudflare_email_routing.create_routing_rule", "cloudflare_email_routing.update_routing_rule":
		method := http.MethodPost
		ruleID := ""
		if req.ActionID == "cloudflare_email_routing.update_routing_rule" {
			method = http.MethodPut
			ruleID, err = providerInputString(req.Input, "ruleId")
			if err != nil {
				return nil, err
			}
		}
		zone := strings.TrimSpace(providerOptionalString(req.Input, "zoneId"))
		if zone == "" {
			zone = credential.ZoneID
		}
		if zone == "" {
			return nil, runtimeErr(ErrInvalidInput, "zoneId is required")
		}
		bodyInput := req.Input
		if method == http.MethodPut {
			copied := make(map[string]any, len(req.Input))
			for key, value := range req.Input {
				copied[key] = value
			}
			for _, field := range []string{"actions", "matchers"} {
				if _, ok := copied[field].([]any); !ok {
					return nil, runtimeErr(ErrInvalidInput, "%s is required", field)
				}
			}
			bodyInput = copied
		}
		path := "/zones/" + url.PathEscape(zone) + "/email/routing/rules"
		if ruleID != "" {
			path += "/" + url.PathEscape(ruleID)
		}
		envelope, err := e.request(ctx, credential, method, path, nil, cloudflareRuleBody(bodyInput), false)
		if err != nil {
			return nil, err
		}
		rule, err := cloudflareNormalizeRule(envelope["result"], "cloudflare routing rule")
		return map[string]any{"rule": rule}, err
	case "cloudflare_email_routing.delete_routing_rule":
		zone := strings.TrimSpace(providerOptionalString(req.Input, "zoneId"))
		if zone == "" {
			zone = credential.ZoneID
		}
		if zone == "" {
			return nil, runtimeErr(ErrInvalidInput, "zoneId is required")
		}
		ruleID, err := providerInputString(req.Input, "ruleId")
		if err != nil {
			return nil, err
		}
		if _, err := e.request(ctx, credential, http.MethodDelete, "/zones/"+url.PathEscape(zone)+"/email/routing/rules/"+url.PathEscape(ruleID), nil, nil, false); err != nil {
			return nil, err
		}
		return map[string]any{"id": ruleID, "deleted": true}, nil
	case "cloudflare_email_routing.list_destination_addresses":
		account := strings.TrimSpace(providerOptionalString(req.Input, "accountId"))
		if account == "" {
			account = credential.AccountID
		}
		if account == "" {
			return nil, runtimeErr(ErrInvalidInput, "accountId is required")
		}
		envelope, err := e.request(ctx, credential, http.MethodGet, "/accounts/"+url.PathEscape(account)+"/email/routing/addresses", cloudflareAddressQuery(req.Input), nil, false)
		if err != nil {
			return nil, err
		}
		addresses, err := cloudflareNormalizeAddresses(envelope["result"], "cloudflare destination addresses")
		if err != nil {
			return nil, err
		}
		return map[string]any{"addresses": addresses, "resultInfo": cloudflareResultInfo(envelope["result_info"])}, nil
	default:
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity verifies a User API Token or reads the current user for a
// Global API Key.
func (e *cloudflareEmailRoutingExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := readCloudflareEmailRoutingCredential(credential)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(parsed.APIKey, "cfut_") {
		envelope, err := e.request(ctx, parsed, http.MethodGet, "/user/tokens/verify", nil, nil, true)
		if err != nil {
			return "", err
		}
		verification, err := cloudflareObject(envelope["result"], "cloudflare token verification")
		if err != nil {
			return "", err
		}
		id, _ := verification["id"].(string)

		return id, nil
	}
	envelope, err := e.request(ctx, parsed, http.MethodGet, "/user", nil, nil, true)
	if err != nil {
		return "", err
	}
	user, err := cloudflareObject(envelope["result"], "cloudflare user")
	if err != nil {
		return "", err
	}
	if id, ok := user["id"].(string); ok && id != "" {
		return id, nil
	}

	return parsed.Email, nil
}

func readCloudflareEmailRoutingCredential(credentials string) (cloudflareEmailRoutingCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return cloudflareEmailRoutingCredential{}, runtimeErr(ErrCredentialInvalid, "The Cloudflare Email Routing Connection credential is required.")
	}
	var credential cloudflareEmailRoutingCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return cloudflareEmailRoutingCredential{}, runtimeErr(ErrCredentialInvalid, "The Cloudflare Email Routing Connection credential must be a JSON object.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.Email = strings.TrimSpace(credential.Email)
	if credential.APIKey == "" {
		return cloudflareEmailRoutingCredential{}, runtimeErr(ErrCredentialInvalid, "apiKey is required")
	}
	if strings.HasPrefix(credential.APIKey, "cfat_") || strings.HasPrefix(credential.APIKey, "cfpat_") {
		return cloudflareEmailRoutingCredential{}, runtimeErr(ErrCredentialInvalid, "Cloudflare Email Routing does not accept cfat_ Account API Tokens; use a cfut_ User API Token with Email Routing permissions, or a Global API Key with the account email.")
	}
	if !strings.HasPrefix(credential.APIKey, "cfut_") && credential.Email == "" {
		return cloudflareEmailRoutingCredential{}, runtimeErr(ErrCredentialInvalid, "email is required")
	}

	return credential, nil
}

func cloudflareEmailRoutingHeaders(credential cloudflareEmailRoutingCredential, hasBody bool) map[string]string {
	headers := map[string]string{"accept": "application/json"}
	if strings.HasPrefix(credential.APIKey, "cfut_") {
		headers["authorization"] = "Bearer " + credential.APIKey
	} else {
		headers["x-auth-email"] = credential.Email
		headers["x-auth-key"] = credential.APIKey
	}
	if hasBody {
		headers["content-type"] = "application/json"
	}

	return headers
}

func (e *cloudflareEmailRoutingExecutor) request(ctx context.Context, credential cloudflareEmailRoutingCredential, method, path string, query url.Values, body map[string]any, validate bool) (map[string]any, error) {
	target := e.apiURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := doProviderCall(ctx, e.client, providerCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: cloudflareEmailRoutingHeaders(credential, body != nil),
	})
	if err != nil {
		return nil, err
	}
	envelope := cloudflareEnvelope(raw, status)
	if status < 200 || status >= 300 || envelope["success"] == false {
		return nil, cloudflareError(status, envelope, validate)
	}

	return envelope, nil
}

// cloudflareEnvelope tolerates empty and non-JSON error bodies.
func cloudflareError(status int, envelope map[string]any, validate bool) error {
	message := cloudflareErrorMessage(envelope)
	if message == "" {
		message = "cloudflare request failed with " + strconv.Itoa(status)
	}
	if status == http.StatusTooManyRequests {
		return &RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if validate && (status == 400 || status == 401 || status == 403 || status == 404) {
		return runtimeErr(ErrCredentialInvalid, "%s", message)
	}
	if status >= 500 {
		return providerStatusError(http.StatusBadGateway, message)
	}

	return providerStatusError(status, message)
}

func cloudflareNormalizeRules(value any, label string) ([]any, error) {
	array, ok := value.([]any)
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "malformed %s response", label)
	}
	out := make([]any, 0, len(array))
	for _, item := range array {
		rule, err := cloudflareNormalizeRule(item, label)
		if err != nil {
			return nil, err
		}
		out = append(out, rule)
	}

	return out, nil
}

func cloudflareNormalizeRule(value any, label string) (map[string]any, error) {
	object, err := cloudflareObject(value, label)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for field, name := range map[string]string{"id": "id", "name": "name", "source": "source"} {
		if text, ok := object[field].(string); ok {
			out[name] = text
		}
	}
	if actions, err := cloudflareNormalizeRecords(object["actions"]); err != nil {
		return nil, err
	} else if actions != nil {
		out["actions"] = actions
	}
	if matchers, err := cloudflareNormalizeRecords(object["matchers"]); err != nil {
		return nil, err
	} else if matchers != nil {
		out["matchers"] = matchers
	}
	if enabled, ok := object["enabled"].(bool); ok {
		out["enabled"] = enabled
	}
	if priority, ok := object["priority"].(float64); ok {
		out["priority"] = priority
	}
	if tag, ok := object["owner_worker_tag"].(string); ok {
		out["ownerWorkerTag"] = tag
	}
	if zone, ok := object["zone"].(map[string]any); ok {
		out["zone"] = zone
	}

	return out, nil
}

func cloudflareNormalizeAddresses(value any, label string) ([]any, error) {
	array, ok := value.([]any)
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "malformed %s response", label)
	}
	out := make([]any, 0, len(array))
	for _, item := range array {
		object, err := cloudflareObject(item, label)
		if err != nil {
			return nil, err
		}
		address := map[string]any{}
		for field, name := range map[string]string{"id": "id", "email": "email", "created": "created", "modified": "modified", "verified": "verified"} {
			if text, ok := object[field].(string); ok {
				address[name] = text
			}
		}
		if object["verified"] == nil {
			address["verified"] = nil
		}
		out = append(out, address)
	}

	return out, nil
}

func cloudflareNormalizeRecords(value any) ([]any, error) {
	array, ok := value.([]any)
	if !ok {
		return nil, nil
	}
	out := make([]any, 0, len(array))
	for _, item := range array {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, runtimeErr(ErrProviderRequest, "malformed cloudflare nested object")
		}
		out = append(out, record)
	}

	return out, nil
}

func cloudflareRuleBody(input map[string]any) map[string]any {
	out := map[string]any{}
	for _, field := range []string{"actions", "matchers"} {
		if records, err := cloudflareNormalizeRecords(input[field]); err == nil && records != nil {
			out[field] = records
		}
	}
	if enabled, ok := input["enabled"].(bool); ok {
		out["enabled"] = enabled
	}
	if name, ok := input["name"].(string); ok {
		out["name"] = name
	}
	if priority, ok := input["priority"].(float64); ok {
		out["priority"] = priority
	}
	for field, name := range map[string]string{"source": "source", "ownerWorkerTag": "owner_worker_tag"} {
		if text, ok := input[field].(string); ok {
			out[name] = text
		}
	}

	return out
}

func cloudflareListQuery(input map[string]any) url.Values {
	query := url.Values{}
	if enabled, ok := input["enabled"].(bool); ok {
		query.Set("enabled", strconv.FormatBool(enabled))
	}
	for field, name := range map[string]string{"page": "page", "perPage": "per_page"} {
		if number, ok, err := providerOptionalInt(input, field); err == nil && ok {
			query.Set(name, strconv.Itoa(number))
		}
	}

	return query
}

func cloudflareAddressQuery(input map[string]any) url.Values {
	query := url.Values{}
	if direction, ok := input["direction"].(string); ok {
		query.Set("direction", direction)
	}
	if verified, ok := input["verified"].(bool); ok {
		query.Set("verified", strconv.FormatBool(verified))
	}
	for field, name := range map[string]string{"page": "page", "perPage": "per_page"} {
		if number, ok, err := providerOptionalInt(input, field); err == nil && ok {
			query.Set(name, strconv.Itoa(number))
		}
	}

	return query
}

// cloudflareEmailRoutingProxy forwards caller requests to the Email Routing API
// with the User API Token or Global API Key headers.
type cloudflareEmailRoutingProxy struct {
	executor *cloudflareEmailRoutingExecutor
}

func newCloudflareEmailRoutingProxy() *cloudflareEmailRoutingProxy {
	return &cloudflareEmailRoutingProxy{executor: newCloudflareEmailRoutingExecutor()}
}

func (p *cloudflareEmailRoutingProxy) Proxy(ctx context.Context, req ProxyRequest) (*ProxyResponse, error) {
	credential, err := readCloudflareEmailRoutingCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	forward := &HTTPProxyExecutor{
		MaxResponseBytes: DefaultProxyMaxResponseBytes,
		Headers: func(string) map[string]string {
			headers := cloudflareEmailRoutingHeaders(credential, false)
			if _, ok := headers["content-type"]; !ok && req.Body != nil {
				headers["content-type"] = "application/json"
			}

			return headers
		},
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.executor.apiURL, "apiKey": "credential"})
	if err != nil {
		return nil, runtimeErr(ErrCredentialInvalid, "The Cloudflare Email Routing Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return forward.Proxy(ctx, req)
}
