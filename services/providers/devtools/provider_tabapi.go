package devtools

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const tabapiBaseURL = "https://tabapi.com/api/v1"

type tabapiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTabapiExecutor() *tabapiExecutor {
	return &tabapiExecutor{client: http.DefaultClient, baseURL: tabapiBaseURL}
}

type tabapiRoute struct {
	method   string
	path     string
	params   map[string]string
	query    []string
	body     []string
	required []string
}

var tabapiRoutes = map[string]tabapiRoute{
	"tabapi.get_domain_traffic": {
		path: "domains/{domain}/traffic", params: map[string]string{"domain": "domain"},
		query: []string{"months"}, required: []string{"domain"},
	},
	"tabapi.get_domain_whois": {
		path: "domains/{domain}/whois", params: map[string]string{"domain": "domain"}, required: []string{"domain"},
	},
	"tabapi.get_domain_rdap": {
		path: "domains/{domain}/rdap", params: map[string]string{"domain": "domain"}, required: []string{"domain"},
	},
	"tabapi.get_dns_records": {
		path: "domains/{domain}/dns", params: map[string]string{"domain": "domain"},
		query: []string{"type"}, required: []string{"domain"},
	},
	"tabapi.get_domain_backlinks": {
		path: "domains/{domain}/backlinks", params: map[string]string{"domain": "domain"}, required: []string{"domain"},
	},
	"tabapi.google_search": {
		path: "search/google", query: []string{"q", "country", "language", "page"}, required: []string{"q"},
	},
	"tabapi.find_adsense_publisher_sites": {
		path: "publishers/{pub_id}/sites", params: map[string]string{"pub_id": "pub_id"}, required: []string{"pub_id"},
	},
	"tabapi.extract_url_markdown": {
		method: http.MethodPost, path: "markdown", body: []string{"url"}, required: []string{"url"},
	},
	"tabapi.capture_url_screenshot": {
		method: http.MethodPost, path: "screenshot", body: []string{"url", "options"}, required: []string{"url"},
	},
}

func (e *tabapiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := tabapiRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	spec := providers.RESTSpec{
		Label:   "TabAPI",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		StatusError: func(status int, message string) error {
			if status == http.StatusUnauthorized || status == http.StatusForbidden {
				return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
			}
			if status == http.StatusTooManyRequests || status == http.StatusPaymentRequired {
				return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
			}
			if status >= 400 && status < 500 {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return providers.ProviderStatusError(http.StatusBadGateway, message)
		},
		Message: func(payload any, status int) string {
			record, ok := payload.(map[string]any)
			if ok {
				if nested, ok := record["error"].(map[string]any); ok {
					if message := providers.ProviderOptionalString(nested, "message"); message != "" {
						return message
					}
				}
				if message := providers.ProviderRESTPayloadMessage(payload); message != "" {
					return message
				}
			}
			return "TabAPI request failed with HTTP " + http.StatusText(status)
		},
		Validate: func(_ string, input map[string]any) error {
			for _, name := range route.required {
				if _, err := providers.ProviderInputString(input, name); err != nil {
					return err
				}
			}
			return nil
		},
		Routes: map[string]providers.RESTRoute{},
	}
	for id, r := range tabapiRoutes {
		spec.Routes[id] = providers.RESTRoute{
			Method: r.method, Path: r.path, PathParams: r.params, Query: r.query, Body: r.body,
		}
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}
