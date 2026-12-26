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

const (
	venafiUSAPIBaseURL = "https://api.venafi.cloud"
	venafiEUAPIBaseURL = "https://api.venafi.eu"
)

type venafitlsprotectcloudCredential struct {
	APIKey string         `json:"apiKey"`
	Region string         `json:"region"`
	Values map[string]any `json:"values"`
}

type venafitlsprotectcloudExecutor struct {
	client *http.Client
	usURL  string
	euURL  string
}

func NewVenafitlsprotectcloudExecutor() *venafitlsprotectcloudExecutor {
	return &venafitlsprotectcloudExecutor{client: http.DefaultClient, usURL: venafiUSAPIBaseURL, euURL: venafiEUAPIBaseURL}
}

func (e *venafitlsprotectcloudExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential venafitlsprotectcloudCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Venafi TLS Protect Cloud Connection credential must be JSON with an apiKey.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	if secret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Venafi TLS Protect Cloud Connection credential needs an apiKey.")
	}
	region := credential.Region
	if region == "" {
		region = providers.ProviderStringOrEmpty(credential.Values["region"])
	}
	baseURL := e.usURL
	switch strings.TrimSpace(region) {
	case "", "us", "cloud":
	case "eu":
		baseURL = e.euURL
	default:
		return nil, contract.Errorf(contract.ErrInvalidInput, "region must be us or eu.")
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	query := url.Values{}
	var path string
	switch strings.TrimPrefix(req.ActionID, "venafitlsprotectcloud.") {
	case "get_certificate":
		id, err := providers.ProviderInputString(input, "certificateId")
		if err != nil {
			return nil, err
		}
		path = "/outagedetection/v1/certificates/" + providers.JSEncode(id)
	case "list_certificates":
		path = "/outagedetection/v1/certificates"
		if value, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(value))
		}
		if value, ok, err := providers.ProviderOptionalInt(input, "offset"); err != nil {
			return nil, err
		} else if ok {
			query.Set("offset", strconv.Itoa(value))
		}
		if text := providers.ProviderOptionalString(input, "subject"); text != "" {
			query.Set("subject", text)
		}
	case "get_certificate_request":
		id, err := providers.ProviderInputString(input, "certificateRequestId")
		if err != nil {
			return nil, err
		}
		path = "/outagedetection/v1/certificaterequests/" + providers.JSEncode(id)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	payload, err := providers.DoJSONAPIRequest(ctx, e.client, providers.APIKeyAuth{}, secret, "Venafi TLS Protect Cloud", providers.JSONAPIRequest{
		Method:  http.MethodGet,
		BaseURL: baseURL,
		Path:    path,
		Query:   query,
		Headers: map[string]string{"tppl-api-key": secret},
	})
	if err != nil {
		return nil, err
	}
	switch strings.TrimPrefix(req.ActionID, "venafitlsprotectcloud.") {
	case "get_certificate":
		return map[string]any{"certificate": payload}, nil
	case "get_certificate_request":
		return map[string]any{"certificateRequest": payload}, nil
	default:
		certificates := []any{}
		var total any
		if record, ok := payload.(map[string]any); ok {
			if list, ok := record["certificates"].([]any); ok {
				certificates = list
			} else if list, ok := payload.([]any); ok {
				certificates = list
			}
			if number, ok := providers.ProviderInteger(record["total"]); ok {
				total = number
			}
		} else if list, ok := payload.([]any); ok {
			certificates = list
		}
		return map[string]any{"certificates": certificates, "total": total}, nil
	}
}
