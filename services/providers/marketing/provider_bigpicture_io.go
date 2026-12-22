package marketing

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

const (
	bigpictureCompanyBaseURL = "https://company.bigpicture.io"
	bigpictureIPBaseURL      = "https://ip.bigpicture.io"
	bigpictureCompanyPath    = "/v1/companies/find"
	bigpictureIPPath         = "/v2/companies/ip"
)

// BigPictureIOExecutor implements the BigPicture domain and IP company lookups.
type BigPictureIOExecutor struct {
	Client         *http.Client
	CompanyBaseURL string
	IPBaseURL      string
}

func NewBigPictureIOExecutor() *BigPictureIOExecutor {
	return &BigPictureIOExecutor{}
}

func (e *BigPictureIOExecutor) companyBaseURL() string {
	if e.CompanyBaseURL != "" {
		return e.CompanyBaseURL
	}

	return bigpictureCompanyBaseURL
}

func (e *BigPictureIOExecutor) ipBaseURL() string {
	if e.IPBaseURL != "" {
		return e.IPBaseURL
	}

	return bigpictureIPBaseURL
}

func (e *BigPictureIOExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *BigPictureIOExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "bigpicture_io.find_company_by_domain", "bigpicture_io.find_company_by_ip":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "BigPicture.io", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "bigpicture_io.find_company_by_domain":
		domain, err := providers.ProviderInputString(req.Input, "domain")
		if err != nil {
			return nil, err
		}
		payload, err := e.lookup(ctx, auth, e.companyBaseURL()+bigpictureCompanyPath, "domain", strings.TrimSpace(domain))
		if err != nil {
			return nil, err
		}
		company, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "BigPicture.io company lookup response must be an object")
		}

		return map[string]any{"company": company}, nil
	case "bigpicture_io.find_company_by_ip":
		ip, err := providers.ProviderInputString(req.Input, "ip")
		if err != nil {
			return nil, err
		}
		payload, err := e.lookup(ctx, auth, e.ipBaseURL()+bigpictureIPPath, "ip", strings.TrimSpace(ip))
		if err != nil {
			return nil, err
		}
		lookup, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "BigPicture.io IP lookup response must be an object")
		}

		return lookup, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *BigPictureIOExecutor) lookup(ctx context.Context, auth providers.APIKeyAuth, endpoint, name, value string) (any, error) {
	query := url.Values{}
	query.Set(name, value)

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     endpoint + "?" + query.Encode(),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}

	payload := bigpicturePayload(raw)
	if status == http.StatusAccepted {
		return nil, providers.ProviderStatusError(http.StatusConflict, "BigPicture.io accepted the company lookup for async processing. Retry the same request in a few minutes.")
	}
	if status < 200 || status >= 300 {
		return nil, bigpictureStatusError(status, bigpictureErrorMessage(payload))
	}

	return payload, nil
}

func bigpicturePayload(raw []byte) any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil
	}

	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return text
	}

	return payload
}

func bigpictureStatusError(status int, message string) error {
	if message == "" {
		if status == 0 {
			status = http.StatusInternalServerError
		}
		message = fmt.Sprintf("BigPicture.io request failed with %d", status)
	}

	switch status {
	case http.StatusPaymentRequired, http.StatusTooManyRequests:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case http.StatusBadRequest, http.StatusNotFound:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func bigpictureErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, _ := payload.(map[string]any)
	for _, field := range []string{"message", "error", "detail"} {
		if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}
