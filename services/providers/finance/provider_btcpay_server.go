package finance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const btcpayServerAPISegment = "api/v1"

type btcpayServerCredential struct {
	BaseURL string `json:"baseUrl"`
}

type btcpayServerContext struct {
	Authorization string
	BaseURL       string
}

// btcpayServerExecutor implements the BTCPay Server store and invoice
// actions against a self-hosted instance.
type btcpayServerExecutor struct {
	client *http.Client
}

func NewBtcpayServerExecutor() *btcpayServerExecutor {
	return &btcpayServerExecutor{client: http.DefaultClient}
}

func (e *btcpayServerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "BTCPay Server", providers.APIKeyHeader("Authorization", "token "))
	if err != nil {
		return nil, err
	}
	credential, err := e.readCredential(ctx, req.Credentials)
	if err != nil {
		return nil, err
	}
	credential.Authorization = auth.HeaderValue

	switch req.ActionID {
	case "btcpay_server.list_stores":
		payload, err := e.call(ctx, credential, secret, http.MethodGet, "/stores", nil, nil, false)
		if err != nil {
			return nil, err
		}
		stores, err := btcpayArray(payload, "btcpay_server stores response")
		if err != nil {
			return nil, err
		}
		return map[string]any{"stores": stores}, nil
	case "btcpay_server.get_store":
		storeID, err := providers.ProviderInputString(req.Input, "storeId")
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, credential, secret, http.MethodGet, "/stores/"+url.PathEscape(storeID), nil, nil, true)
		if err != nil {
			return nil, err
		}
		return map[string]any{"store": payload}, nil
	case "btcpay_server.list_invoices":
		storeID, err := providers.ProviderInputString(req.Input, "storeId")
		if err != nil {
			return nil, err
		}
		query, err := btcpayInvoiceQuery(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, credential, secret, http.MethodGet, "/stores/"+url.PathEscape(storeID)+"/invoices", query, nil, true)
		if err != nil {
			return nil, err
		}
		invoices, err := btcpayArray(payload, "btcpay_server invoices response")
		if err != nil {
			return nil, err
		}
		return map[string]any{"invoices": invoices}, nil
	case "btcpay_server.get_invoice":
		storeID, invoiceID, err := btcpayIDs(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, credential, secret, http.MethodGet, "/stores/"+storeID+"/invoices/"+invoiceID, nil, nil, true)
		if err != nil {
			return nil, err
		}
		return map[string]any{"invoice": payload}, nil
	case "btcpay_server.create_invoice":
		storeID, err := providers.ProviderInputString(req.Input, "storeId")
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		if amount := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "amount")); amount != "" {
			body["amount"] = amount
		}
		if currency := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "currency")); currency != "" {
			body["currency"] = currency
		}
		if metadata, ok := req.Input["metadata"].(map[string]any); ok {
			body["metadata"] = metadata
		}
		if terms, err := btcpayOptionalStringArray(req.Input["additionalSearchTerms"], "additionalSearchTerms"); err != nil {
			return nil, err
		} else if terms != nil {
			body["additionalSearchTerms"] = terms
		}
		payload, err := e.call(ctx, credential, secret, http.MethodPost, "/stores/"+url.PathEscape(storeID)+"/invoices", nil, body, true)
		if err != nil {
			return nil, err
		}
		return map[string]any{"invoice": payload}, nil
	case "btcpay_server.update_invoice_metadata":
		storeID, invoiceID, err := btcpayIDs(req.Input)
		if err != nil {
			return nil, err
		}
		metadata, _ := req.Input["metadata"].(map[string]any)
		if metadata == nil {
			metadata = map[string]any{}
		}
		payload, err := e.call(ctx, credential, secret, http.MethodPut, "/stores/"+storeID+"/invoices/"+invoiceID, nil, map[string]any{"metadata": metadata}, true)
		if err != nil {
			return nil, err
		}
		return map[string]any{"invoice": payload}, nil
	case "btcpay_server.mark_invoice_status":
		storeID, invoiceID, err := btcpayIDs(req.Input)
		if err != nil {
			return nil, err
		}
		status, err := btcpayRequiredString(req.Input["status"], "status")
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, credential, secret, http.MethodPost, "/stores/"+storeID+"/invoices/"+invoiceID+"/status", nil, map[string]any{"status": status}, true)
		if err != nil {
			return nil, err
		}
		return map[string]any{"invoice": payload}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func btcpayIDs(input map[string]any) (string, string, error) {
	storeID, err := providers.ProviderInputString(input, "storeId")
	if err != nil {
		return "", "", err
	}
	invoiceID, err := providers.ProviderInputString(input, "invoiceId")
	if err != nil {
		return "", "", err
	}

	return url.PathEscape(storeID), url.PathEscape(invoiceID), nil
}

func btcpayInvoiceQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	orderIDs, err := btcpayOptionalStringArray(input["orderIds"], "orderIds")
	if err != nil {
		return nil, err
	}
	for _, orderID := range orderIDs {
		query.Add("orderId", orderID)
	}
	if value := strings.TrimSpace(providers.ProviderOptionalString(input, "textSearch")); value != "" {
		query.Set("textSearch", value)
	}
	if value := strings.TrimSpace(providers.ProviderOptionalString(input, "status")); value != "" {
		query.Set("status", value)
	}
	for _, field := range []string{"startDate", "endDate"} {
		if number, ok, err := providers.ProviderOptionalNumber(input, field); err != nil {
			return nil, err
		} else if ok {
			query.Set(field, strconv.FormatFloat(number, 'f', -1, 64))
		}
	}
	if value, ok := input["includePaymentMethods"].(bool); ok {
		query.Set("includePaymentMethods", strconv.FormatBool(value))
	}
	for _, field := range []string{"take", "skip"} {
		if number, ok, err := btcpayOptionalInteger(input, field); err != nil {
			return nil, err
		} else if ok {
			query.Set(field, strconv.Itoa(number))
		}
	}

	return query, nil
}

func btcpayOptionalInteger(input map[string]any, field string) (int, bool, error) {
	value, present := input[field]
	if !present || value == nil || value == "" {
		return 0, false, nil
	}
	number, ok, err := providers.ProviderOptionalInt(input, field)
	if err != nil || !ok {
		return 0, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer", field)
	}

	return number, true, nil
}

func btcpayOptionalStringArray(value any, field string) ([]string, error) {
	if value == nil {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array", field)
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		text, err := btcpayRequiredString(item, field)
		if err != nil {
			return nil, err
		}
		out = append(out, text)
	}

	return out, nil
}

func btcpayRequiredString(value any, field string) (string, error) {
	text, ok := value.(string)
	text = strings.TrimSpace(text)
	if !ok || text == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required", field)
	}

	return text, nil
}

func btcpayArray(value any, field string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an array", field)
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			out = append(out, record)
			continue
		}
		out = append(out, map[string]any{})
	}

	return out, nil
}

// redirectClient re-checks every redirect target unless private networks are
// explicitly allowed, so a public instance cannot bounce into a private host.
func (e *btcpayServerExecutor) redirectClient(ctx context.Context) *http.Client {
	client := *e.client
	previous := client.CheckRedirect
	client.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if previous != nil {
			if err := previous(request, via); err != nil {
				return err
			}
		}
		if providers.AllowPrivateNetworkForContext(ctx) {
			return nil
		}

		return providers.CheckPublicProviderTarget(request.URL.Hostname())
	}

	return &client
}

func (e *btcpayServerExecutor) call(ctx context.Context, credential btcpayServerContext, secret, method, path string, query url.Values, body any, notFoundAsInvalidInput bool) (any, error) {
	target := strings.TrimRight(credential.BaseURL, "/") + "/" + btcpayServerAPISegment + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"authorization": credential.Authorization, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.redirectClient(ctx), providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := btcpayDecode(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(btcpayErrorStatus(status, notFoundAsInvalidInput), providers.ProviderRedactKey(btcpayErrorMessage(payload, status), secret))
	}

	return payload, nil
}

func btcpayDecode(raw []byte) any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return map[string]any{"message": text}
	}

	return payload
}

func btcpayErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, field := range []string{"message", "detail", "title", "error"} {
			if text, ok := record[field].(string); ok && text != "" {
				return text
			}
		}
	}

	return fmt.Sprintf("btcpay_server request failed with %d", status)
}

func btcpayErrorStatus(status int, notFoundAsInvalidInput bool) int {
	if status == http.StatusTooManyRequests {
		return status
	}
	if status == http.StatusNotFound && notFoundAsInvalidInput {
		return http.StatusBadRequest
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return http.StatusBadRequest
	}

	return status
}

func (e *btcpayServerExecutor) readCredential(ctx context.Context, credentials string) (btcpayServerContext, error) {
	if strings.TrimSpace(credentials) == "" {
		return btcpayServerContext{}, contract.Errorf(contract.ErrCredentialInvalid, "The BTCPay Server Connection credential is required.")
	}
	var credential btcpayServerCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return btcpayServerContext{}, contract.Errorf(contract.ErrCredentialInvalid, "The BTCPay Server Connection credential must be a JSON object.")
	}
	baseURL, err := e.normalizeBaseURL(ctx, credential.BaseURL)
	if err != nil {
		return btcpayServerContext{}, err
	}

	return btcpayServerContext{BaseURL: baseURL}, nil
}

// normalizeBaseURL validates the instance URL, strips the Greenfield /api/v1
// suffix and any trailing slash, and returns the instance root.
func (e *btcpayServerExecutor) normalizeBaseURL(ctx context.Context, value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "baseUrl is required")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must be an absolute URL")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must use http or https")
	}
	if err := e.checkHost(ctx, parsed.Hostname()); err != nil {
		return "", err
	}
	parsed.RawQuery = ""
	parsed.ForceQuery = false
	parsed.Fragment = ""

	path := strings.TrimRight(parsed.Path, "/")
	apiSuffix := "/" + btcpayServerAPISegment
	if len(path) >= len(apiSuffix) && strings.EqualFold(path[len(path)-len(apiSuffix):], apiSuffix) {
		path = strings.TrimRight(path[:len(path)-len(apiSuffix)], "/")
	}
	if path == "/" {
		path = ""
	}

	return parsed.Scheme + "://" + parsed.Host + path, nil
}

func (e *btcpayServerExecutor) checkHost(ctx context.Context, host string) error {
	if host == "" {
		return contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must include a host")
	}
	if strings.Contains(host, ":") {
		return contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must not target IPv6 addresses")
	}
	allowPrivate := providers.AllowPrivateNetworkForContext(ctx)
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
			return contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must not target private or reserved IP addresses")
		}
		if !allowPrivate && (ip.IsLoopback() || ip.IsPrivate()) {
			return contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must not target private or reserved IP addresses")
		}

		return nil
	}
	lower := strings.ToLower(strings.TrimSuffix(host, "."))
	if lower == "localhost" || strings.HasSuffix(lower, ".localhost") || lower == "metadata.google.internal" || lower == "metadata" {
		return contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must not target local hosts")
	}
	if !allowPrivate {
		if err := providers.CheckPublicProviderTarget(host); err != nil {
			return contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must not target private or reserved IP addresses")
		}
	}

	return nil
}
