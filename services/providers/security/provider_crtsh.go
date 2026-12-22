package security

import (
	"context"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

// crtshDomainPattern is the SQL-LIKE-safe charset crt.sh accepts for q.
var crtshDomainPattern = regexp.MustCompile(`^[A-Za-z0-9%][A-Za-z0-9._%-]*$`)

// crtshExecutor implements the crt.sh certificate search action.
type crtshExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCrtshExecutor() *crtshExecutor {
	return &crtshExecutor{client: http.DefaultClient, baseURL: "https://crt.sh"}
}

func (e *crtshExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "crtsh.search_certificates" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	domain, err := providers.ProviderInputString(req.Input, "domain")
	if err != nil {
		return nil, err
	}
	domain = strings.TrimSpace(domain)
	if !crtshDomainPattern.MatchString(domain) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "domain must be a domain such as example.com, optionally with %% wildcards like %%.example.com.")
	}

	limit := 100
	if value, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
		return nil, err
	} else if ok {
		limit = value
	}
	if limit < 1 || limit > 1000 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 1000.")
	}

	query := url.Values{"q": {domain}, "output": {"json"}, "match": {"ILIKE"}}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: e.baseURL + "/?" + query.Encode()})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		text := strings.TrimSpace(string(raw))
		if len(text) > 200 {
			text = text[:200]
		}

		return nil, providers.ProviderStatusError(status, text)
	}

	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	var records []any
	if value != nil {
		var ok bool
		records, ok = value.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "crt.sh returned malformed JSON.")
		}
	}

	certificates := make([]any, 0, limit)
	for _, item := range records {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		certificates = append(certificates, normalizeCrtshCertificate(record))
		if len(certificates) >= limit {
			break
		}
	}

	return map[string]any{
		"certificates":  certificates,
		"returned":      len(certificates),
		"total_matches": len(records),
	}, nil
}

func normalizeCrtshCertificate(record map[string]any) map[string]any {
	out := make(map[string]any, len(record)+6)
	for key, value := range record {
		out[key] = value
	}
	out["id"] = crtshInt(record["id"])
	out["issuer_ca_id"] = crtshInt(record["issuer_ca_id"])
	for _, field := range []string{"issuer_name", "common_name", "name_value", "not_before", "not_after", "serial_number"} {
		value, _ := record[field].(string)
		out[field] = value
	}

	return out
}

func crtshInt(value any) int {
	if number, ok := value.(float64); ok && number == math.Trunc(number) {
		return int(number)
	}

	return 0
}
