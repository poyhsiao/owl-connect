package marketing

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	customerioTrackAPIBaseURL   = "https://track.customer.io"
	customerioTrackEUAPIBaseURL = "https://track-eu.customer.io"
)

type customerioCredential struct {
	SiteID string `json:"siteId"`
	APIKey string `json:"apiKey"`
}

// customerioExecutor implements the Customer.io Track API actions, the region
// identity query, and the Customer.io proxy.
type customerioExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCustomerioExecutor() *customerioExecutor {
	return &customerioExecutor{client: http.DefaultClient, baseURL: customerioTrackAPIBaseURL}
}

func (e *customerioExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readCustomerioCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "customerio.identify_customer":
		identifier, err := providers.ProviderInputString(req.Input, "identifier")
		if err != nil {
			return nil, err
		}
		attributes, ok := req.Input["attributes"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "attributes must be a JSON object.")
		}
		return e.request(ctx, credential, http.MethodPut, "/api/v1/customers/"+url.PathEscape(identifier), attributes, false)
	case "customerio.track_customer_event":
		identifier, err := providers.ProviderInputString(req.Input, "identifier")
		if err != nil {
			return nil, err
		}
		body, err := customerioEventBody(req.Input, false)
		if err != nil {
			return nil, err
		}
		return e.request(ctx, credential, http.MethodPost, "/api/v1/customers/"+url.PathEscape(identifier)+"/events", body, false)
	case "customerio.track_anonymous_event":
		body, err := customerioEventBody(req.Input, true)
		if err != nil {
			return nil, err
		}
		return e.request(ctx, credential, http.MethodPost, "/api/v1/events", body, false)
	case "customerio.delete_customer":
		identifier, err := providers.ProviderInputString(req.Input, "identifier")
		if err != nil {
			return nil, err
		}
		return e.request(ctx, credential, http.MethodDelete, "/api/v1/customers/"+url.PathEscape(identifier), nil, false)
	case "customerio.suppress_customer":
		identifier, err := providers.ProviderInputString(req.Input, "identifier")
		if err != nil {
			return nil, err
		}
		return e.request(ctx, credential, http.MethodPost, "/api/v1/customers/"+url.PathEscape(identifier)+"/suppress", nil, false)
	case "customerio.unsuppress_customer":
		identifier, err := providers.ProviderInputString(req.Input, "identifier")
		if err != nil {
			return nil, err
		}
		return e.request(ctx, credential, http.MethodPost, "/api/v1/customers/"+url.PathEscape(identifier)+"/unsuppress", nil, false)
	case "customerio.merge_customers":
		primary, err := customerioPersonReference(req.Input["primary"], "primary")
		if err != nil {
			return nil, err
		}
		secondary, err := customerioPersonReference(req.Input["secondary"], "secondary")
		if err != nil {
			return nil, err
		}
		return e.request(ctx, credential, http.MethodPost, "/api/v1/merge_customers", map[string]any{"primary": primary, "secondary": secondary}, false)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity reads the account region to prove the Track API key works.
func (e *customerioExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := readCustomerioCredential(credential)
	if err != nil {
		return "", err
	}
	payload, err := e.requestPayload(ctx, parsed, http.MethodGet, "/api/v1/accounts/region", nil, true)
	if err != nil {
		return "", err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "Customer.io region response must be an object.")
	}
	region := "us"
	if value, _ := record["region"].(string); value == "eu" || recordURL(record) == customerioTrackEUAPIBaseURL {
		region = "eu"
	}
	if environmentID, ok := record["environment_id"].(float64); ok && environmentID == float64(int64(environmentID)) {
		return strconv.FormatInt(int64(environmentID), 10), nil
	}

	return region + ":" + parsed.SiteID, nil
}

func recordURL(record map[string]any) string {
	value, _ := record["url"].(string)

	return value
}

func readCustomerioCredential(credentials string) (customerioCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return customerioCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Customer.io Connection credential is required.")
	}
	var credential customerioCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return customerioCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Customer.io Connection credential must be a JSON object.")
	}
	credential.SiteID = strings.TrimSpace(credential.SiteID)
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	if credential.SiteID == "" || credential.APIKey == "" {
		return customerioCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Customer.io Connection credential needs siteId and apiKey.")
	}

	return credential, nil
}

func (e *customerioExecutor) request(ctx context.Context, credential customerioCredential, method, path string, body map[string]any, validate bool) (any, error) {
	if _, err := e.requestPayload(ctx, credential, method, path, body, validate); err != nil {
		return nil, err
	}

	return map[string]any{"ok": true}, nil
}

func (e *customerioExecutor) requestPayload(ctx context.Context, credential customerioCredential, method, path string, body map[string]any, validate bool) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method,
		URL:    e.baseURL + path,
		Body:   body,
		Headers: map[string]string{
			"authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(credential.SiteID+":"+credential.APIKey)),
		},
	})
	if err != nil {
		return nil, err
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Customer.io returned invalid JSON.")
	}
	if status < 200 || status >= 300 {
		message := customerioErrorMessage(payload)
		if message == "" {
			message = "Customer.io request failed with status " + strconv.Itoa(status) + "."
		}
		if status == http.StatusTooManyRequests {
			return nil, &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
		}
		if validate && status >= 400 && status < 500 {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}

	return payload, nil
}

func customerioErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"error", "message"} {
		if message, ok := record[field].(string); ok && message != "" {
			return message
		}
	}
	if meta, ok := record["meta"].(map[string]any); ok {
		if message, ok := meta["error"].(string); ok && message != "" {
			return message
		}
	}

	return ""
}

func customerioEventBody(input map[string]any, anonymous bool) (map[string]any, error) {
	body := map[string]any{}
	if anonymous {
		anonymousID, err := providers.ProviderInputString(input, "anonymousId")
		if err != nil {
			return nil, err
		}
		body["anonymous_id"] = anonymousID
	} else if anonymousID := strings.TrimSpace(providers.ProviderOptionalString(input, "anonymousId")); anonymousID != "" {
		body["anonymous_id"] = anonymousID
	}
	name, err := providers.ProviderInputString(input, "name")
	if err != nil {
		return nil, err
	}
	body["name"] = name
	eventType := strings.TrimSpace(providers.ProviderOptionalString(input, "type"))
	if eventType == "screen" && body["anonymous_id"] == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "anonymousId is required when type is screen.")
	}
	for field, name := range map[string]string{"type": "type", "eventId": "id"} {
		if value := strings.TrimSpace(providers.ProviderOptionalString(input, field)); value != "" {
			body[name] = value
		}
	}
	if timestamp, ok, err := providers.ProviderOptionalInt(input, "timestamp"); err != nil {
		return nil, err
	} else if ok {
		body["timestamp"] = timestamp
	}
	if data, ok := input["data"].(map[string]any); ok {
		body["data"] = data
	}

	return body, nil
}

func customerioPersonReference(value any, fieldName string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a JSON object.", fieldName)
	}
	present := 0
	for _, key := range []string{"id", "email", "cio_id"} {
		if text, ok := record[key].(string); ok && text != "" {
			present++
		}
	}
	if present != 1 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Exactly one of id, email, or cio_id is required.")
	}

	return record, nil
}

// customerioProxy forwards caller requests to the Track API with Basic auth,
// reusing the bounded generic proxy.
type customerioProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewCustomerioProxy() *customerioProxy {
	return &customerioProxy{forward: &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(apiKey string) (string, string) {
			return "Authorization", "Basic " + apiKey
		},
	}}
}

func (p *customerioProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readCustomerioCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{
		"baseUrl": customerioTrackAPIBaseURL,
		"apiKey":  base64.StdEncoding.EncodeToString([]byte(credential.SiteID + ":" + credential.APIKey)),
	})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Customer.io Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
