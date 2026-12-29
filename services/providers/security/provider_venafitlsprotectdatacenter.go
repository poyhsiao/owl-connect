package security

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const venafiScope = "certificate:manage"

type venafiCredential struct {
	Domain   string `json:"domain"`
	ClientID string `json:"clientId"`
	Username string `json:"username"`
	Password string `json:"password"`
}

type venafiExecutor struct {
	client              *http.Client
	AllowPrivateNetwork bool
	baseURL             string
}

func (e *venafiExecutor) endpoint(domain, path string) string {
	if e.baseURL != "" {
		return strings.TrimRight(e.baseURL, "/") + path
	}

	return domain + path
}

func NewVenafiTLSProtectDatacenterExecutor() *venafiExecutor {
	return &venafiExecutor{client: http.DefaultClient, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

func (e *venafiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := e.readCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	switch req.ActionID {
	case "venafitlsprotectdatacenter.get_certificate":
		if _, err := providers.ProviderInputString(req.Input, "certificateId"); err != nil {
			return nil, err
		}
	case "venafitlsprotectdatacenter.check_policy":
		if _, err := providers.ProviderInputString(req.Input, "policyDn"); err != nil {
			return nil, err
		}
	case "venafitlsprotectdatacenter.list_certificates":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	token, err := e.getAccessToken(ctx, credential)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, credential.Password)
	}
	switch req.ActionID {
	case "venafitlsprotectdatacenter.get_certificate":
		id, err := providers.ProviderInputString(req.Input, "certificateId")
		if err != nil {
			return nil, err
		}
		path := "/vedsdk/Certificates/" + url.PathEscape(id)
		payload, err := e.requestAPI(ctx, credential.Domain, path, "", nil, token)
		if err != nil {
			return nil, providers.ProviderRedactAll(err, credential.Password, token)
		}
		return map[string]any{"certificate": payload}, nil
	case "venafitlsprotectdatacenter.list_certificates":
		path := "/vedsdk/Certificates"
		var query url.Values
		if next := providers.ProviderOptionalString(req.Input, "next"); next != "" {
			path, err = e.normalizeNext(next, credential.Domain)
			if err != nil {
				return nil, err
			}
		} else if limit, present, err := providers.ProviderOptionalNumber(req.Input, "limit"); err != nil {
			return nil, err
		} else if present {
			query = url.Values{"Limit": {strconvVenafi(limit)}}
		}
		payload, err := e.requestAPI(ctx, credential.Domain, path, query.Encode(), nil, token)
		if err != nil {
			return nil, providers.ProviderRedactAll(err, credential.Password, token)
		}
		record, _ := payload.(map[string]any)
		certificates := []any{}
		var next any
		if record != nil {
			if list, ok := record["Certificates"].([]any); ok {
				certificates = list
			}
			if links, ok := record["_links"].([]any); ok && len(links) > 0 {
				if first, ok := links[0].(map[string]any); ok {
					next = providers.ProviderNullableString(first["Next"])
				}
			}
		}
		return map[string]any{"certificates": certificates, "next": next}, nil
	case "venafitlsprotectdatacenter.check_policy":
		policyDn, err := providers.ProviderInputString(req.Input, "policyDn")
		if err != nil {
			return nil, err
		}
		payload, err := e.requestAPI(ctx, credential.Domain, "/vedsdk/Certificates/CheckPolicy", "", map[string]any{"PolicyDN": policyDn}, token)
		if err != nil {
			return nil, providers.ProviderRedactAll(err, credential.Password, token)
		}
		return map[string]any{"policy": payload}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func strconvVenafi(value float64) string {
	if value == float64(int(value)) {
		return fmt.Sprintf("%d", int(value))
	}

	return fmt.Sprintf("%v", value)
}

func (e *venafiExecutor) readCredential(raw string) (venafiCredential, error) {
	var credential venafiCredential
	if strings.TrimSpace(raw) == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The Venafi TLS Protect Datacenter Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(raw), &credential); err != nil {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The Venafi TLS Protect Datacenter Connection credential must be a JSON object.")
	}
	credential.ClientID = strings.TrimSpace(credential.ClientID)
	credential.Username = strings.TrimSpace(credential.Username)
	credential.Password = strings.TrimSpace(credential.Password)
	if credential.ClientID == "" || credential.Username == "" || credential.Password == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "domain, clientId, username and password are required.")
	}
	parsed, err := url.Parse(strings.TrimSpace(credential.Domain))
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.Path != "" && parsed.Path != "/" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "domain must be an HTTPS origin without credentials, query, or fragment.")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return credential, contract.Errorf(contract.ErrCredentialInvalid, "domain must be a public HTTPS address.")
		}
	}
	credential.Domain = strings.TrimRight(parsed.String(), "/")

	return credential, nil
}

func (e *venafiExecutor) normalizeNext(value, domain string) (string, error) {
	parsed, err := url.Parse(value)
	if err != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "next must be a valid URL.")
	}
	origin, _ := url.Parse(domain)
	if parsed.Scheme != origin.Scheme || parsed.Host != origin.Host || parsed.Path != "/vedsdk/Certificates" {
		return "", contract.Errorf(contract.ErrInvalidInput, "next must target the configured Venafi certificate list endpoint.")
	}

	return parsed.String(), nil
}

func (e *venafiExecutor) getAccessToken(ctx context.Context, credential venafiCredential) (string, error) {
	payload, err := e.request(ctx, http.MethodPost, e.endpoint(credential.Domain, "/vedauth/authorize/oauth"), map[string]any{
		"client_id": credential.ClientID,
		"username":  credential.Username,
		"password":  credential.Password,
		"scope":     venafiScope,
	}, "")
	if err != nil {
		return "", err
	}
	record, _ := payload.(map[string]any)
	token, _ := record["access_token"].(string)
	if token == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Venafi token response is missing access_token.")
	}

	return token, nil
}

func (e *venafiExecutor) requestAPI(ctx context.Context, domain, path, rawQuery string, body map[string]any, token string) (any, error) {
	endpoint := e.endpoint(domain, path)
	if rawQuery != "" {
		endpoint += "?" + rawQuery
	}
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}

	return e.request(ctx, method, endpoint, body, token)
}

func (e *venafiExecutor) request(ctx context.Context, method, endpoint string, body any, token string) (any, error) {
	headers := map[string]string{"accept": "application/json", "content-type": "application/json"}
	if token != "" {
		headers["authorization"] = "Bearer " + token
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     endpoint,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Venafi returned a non-JSON response.")
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error")
		if message == "" {
			message = fmt.Sprintf("Venafi request failed with HTTP %d", status)
		}
		return nil, providers.ProviderStatusError(status, message)
	}

	return payload, nil
}
