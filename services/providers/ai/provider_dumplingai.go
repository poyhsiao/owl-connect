package ai

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const dumplingaiBaseURL = "https://app.dumplingai.com"

var dumplingaiRequests = map[string]struct {
	method string
	path   string
}{
	"dumplingai.search_catalog":      {http.MethodPost, "/api/v2/search"},
	"dumplingai.get_catalog_details": {http.MethodPost, "/api/v2/details"},
	"dumplingai.run":                 {http.MethodPost, "/api/v2/run"},
	"dumplingai.get_balance":         {http.MethodGet, "/api/v2/balance"},
	"dumplingai.list_usage":          {http.MethodGet, "/api/v2/usage"},
	"dumplingai.list_transactions":   {http.MethodGet, "/api/v2/transactions"},
}

var dumplingaiCatalogTypes = map[string]bool{"capability": true, "provider": true, "endpoint": true}
var dumplingaiRunTypes = map[string]bool{"capability": true, "endpoint": true}

// DumplingaiExecutor implements DumplingAI catalog, run and usage actions.
type DumplingaiExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewDumplingaiExecutor() *DumplingaiExecutor { return &DumplingaiExecutor{} }

func (e *DumplingaiExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return dumplingaiBaseURL
}

func (e *DumplingaiExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *DumplingaiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	request, ok := dumplingaiRequests[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "DumplingAI", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	if err := dumplingaiValidateInput(req); err != nil {
		return nil, err
	}

	endpoint := e.baseURL() + request.path
	var body any
	var query url.Values
	if request.method == http.MethodPost {
		body = req.Input
	} else {
		query = dumplingaiQuery(req.Input)
		if encoded := query.Encode(); encoded != "" {
			endpoint += "?" + encoded
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: request.method, URL: endpoint, Body: body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := dumplingaiErrorMessage(payload)
		if message == "" {
			message = fmt.Sprintf("DumplingAI request failed with status %d", status)
		}

		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if _, ok := payload.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "DumplingAI returned invalid JSON")
	}

	return payload, nil
}

func dumplingaiValidateInput(req contract.ExecuteRequest) error {
	switch req.ActionID {
	case "dumplingai.search_catalog":
		if _, err := providers.ProviderInputString(req.Input, "prompt"); err != nil {
			return err
		}
	case "dumplingai.get_catalog_details":
		if _, err := providers.ProviderInputString(req.Input, "id"); err != nil {
			return err
		}
		if typ := providers.ProviderOptionalString(req.Input, "type"); !dumplingaiCatalogTypes[typ] {
			return contract.Errorf(contract.ErrInvalidInput, "type must be capability, provider, or endpoint.")
		}
	case "dumplingai.run":
		if typ := providers.ProviderOptionalString(req.Input, "type"); !dumplingaiRunTypes[typ] {
			return contract.Errorf(contract.ErrInvalidInput, "type must be capability or endpoint.")
		}
		if _, err := providers.ProviderInputString(req.Input, "id"); err != nil {
			return err
		}
		if _, ok := req.Input["input"].(map[string]any); !ok {
			return contract.Errorf(contract.ErrInvalidInput, "input must be an object.")
		}
	}
	for _, name := range []string{"page", "limit"} {
		if value, ok, err := providers.ProviderOptionalInt(req.Input, name); err != nil || ok && value < 1 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
		}
	}
	return nil
}

func dumplingaiQuery(input map[string]any) url.Values {
	query := url.Values{}
	for key, value := range input {
		switch typed := value.(type) {
		case string:
			if typed != "" {
				query.Set(key, typed)
			}
		case bool:
			query.Set(key, strconv.FormatBool(typed))
		case float64:
			query.Set(key, strconv.FormatFloat(typed, 'f', -1, 64))
		case int:
			query.Set(key, strconv.Itoa(typed))
		}
	}

	return query
}

func dumplingaiErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"error", "message"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}

	return ""
}
