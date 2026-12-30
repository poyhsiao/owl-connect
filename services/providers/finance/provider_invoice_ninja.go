package finance

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	invoiceNinjaDefaultInstanceURL = "https://invoicing.co"
	invoiceNinjaAPIPath            = "/api/v1"
)

type invoiceNinjaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewInvoiceNinjaExecutor() *invoiceNinjaExecutor {
	return &invoiceNinjaExecutor{client: http.DefaultClient}
}

func (e *invoiceNinjaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		APIKey      string `json:"apiKey"`
		InstanceURL string `json:"instanceUrl"`
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Invoice Ninja Connection has no api_key credential.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Invoice Ninja Connection credential must be JSON with an apiKey.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	if apiKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Invoice Ninja Connection credential needs an apiKey.")
	}
	if _, err := invoiceNinjaResolveInstanceURL(ctx, credential.InstanceURL); err != nil {
		return nil, err
	}
	baseURL := e.baseURL
	if baseURL == "" {
		baseURL, _ = invoiceNinjaResolveInstanceURL(ctx, credential.InstanceURL)
	}

	action := strings.TrimPrefix(req.ActionID, "invoice_ninja.")
	path, method := "", http.MethodGet
	query := url.Values{}
	var body any
	switch action {
	case "list_clients":
		path = "/clients"
		invoiceNinjaPagination(query, req.Input)
		invoiceNinjaSetQuery(query, req.Input, map[string]string{"name": "name", "email": "email", "number": "number"})
	case "get_client":
		id, err := providers.ProviderInputString(req.Input, "clientId")
		if err != nil {
			return nil, err
		}
		path = "/clients/" + providers.JSEncode(id)
		invoiceNinjaSetQuery(query, req.Input, map[string]string{"include": "include"})
	case "create_client":
		path, method, body = "/clients", http.MethodPost, invoiceNinjaClientBody(req.Input)
	case "update_client":
		id, err := providers.ProviderInputString(req.Input, "clientId")
		if err != nil {
			return nil, err
		}
		path, method, body = "/clients/"+providers.JSEncode(id), http.MethodPut, invoiceNinjaClientBody(req.Input)
	case "list_invoices":
		path = "/invoices"
		invoiceNinjaPagination(query, req.Input)
		invoiceNinjaSetQuery(query, req.Input, map[string]string{
			"clientId": "client_id", "statusId": "status_id", "number": "number", "date": "date",
		})
		if statuses, ok := req.Input["clientStatuses"].([]any); ok && len(statuses) > 0 {
			query.Set("client_status", providers.ProviderStringListQuery(statuses))
		}
		if start, ok := req.Input["startDate"].(string); ok && start != "" {
			if end, ok := req.Input["endDate"].(string); ok && end != "" {
				query.Set("date_range", start+","+end)
			}
		}
	case "get_invoice":
		id, err := providers.ProviderInputString(req.Input, "invoiceId")
		if err != nil {
			return nil, err
		}
		path = "/invoices/" + providers.JSEncode(id)
		invoiceNinjaSetQuery(query, req.Input, map[string]string{"include": "include"})
	case "create_invoice":
		if _, err := providers.ProviderInputString(req.Input, "clientId"); err != nil {
			return nil, err
		}
		path, method, body = "/invoices", http.MethodPost, invoiceNinjaInvoiceBody(req.Input)
		invoiceNinjaActionQuery(query, req.Input)
	case "update_invoice":
		id, err := providers.ProviderInputString(req.Input, "invoiceId")
		if err != nil {
			return nil, err
		}
		body = invoiceNinjaInvoiceBody(req.Input)
		invoiceNinjaActionQuery(query, req.Input)
		if len(body.(map[string]any)) == 0 && len(query) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "update_invoice requires a field or status action to update.")
		}
		path, method = "/invoices/"+providers.JSEncode(id), http.MethodPut
	case "list_payments":
		path = "/payments"
		invoiceNinjaPagination(query, req.Input)
		invoiceNinjaSetQuery(query, req.Input, map[string]string{"clientId": "client_id", "number": "number"})
	case "get_payment":
		id, err := providers.ProviderInputString(req.Input, "paymentId")
		if err != nil {
			return nil, err
		}
		path = "/payments/" + providers.JSEncode(id)
		invoiceNinjaSetQuery(query, req.Input, map[string]string{"include": "include"})
	case "create_payment":
		if _, err := providers.ProviderInputString(req.Input, "clientId"); err != nil {
			return nil, err
		}
		path, method, body = "/payments", http.MethodPost, invoiceNinjaPaymentBody(req.Input)
		invoiceNinjaSetQuery(query, req.Input, map[string]string{"emailReceipt": "email_receipt"})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	requestURL := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: requestURL, Body: body,
		Headers: map[string]string{
			"x-api-token":      apiKey,
			"x-requested-with": "XMLHttpRequest",
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := invoiceNinjaErrorMessage(payload)
		if message == "" {
			message = http.StatusText(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	if strings.HasPrefix(action, "list_") {
		return invoiceNinjaNormalizeList(payload, strings.TrimPrefix(action, "list_"))
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Invoice Ninja response is missing entity.")
	}
	entity := object
	if data, ok := object["data"].(map[string]any); ok {
		entity = data
	}
	entityKey := strings.SplitN(action, "_", 3)[1]
	return map[string]any{entityKey: entity}, nil
}

func invoiceNinjaResolveInstanceURL(ctx context.Context, value string) (string, error) {
	raw := strings.TrimSpace(value)
	if raw == "" {
		raw = invoiceNinjaDefaultInstanceURL
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Invoice Ninja instanceUrl must be an HTTPS URL without credentials, query, or fragment.")
	}
	if !providers.AllowPrivateNetworkForContext(ctx) {
		host := parsed.Hostname()
		if host == "localhost" || strings.HasSuffix(host, ".local") || isPrivateIPLiteral(host) {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The Invoice Ninja instanceUrl must be a public host.")
		}
	}
	path := strings.TrimRight(parsed.Path, "/")
	if path != "" && path != invoiceNinjaAPIPath {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Invoice Ninja instanceUrl must be the instance root or end with /api/v1.")
	}
	return parsed.Scheme + "://" + parsed.Host + invoiceNinjaAPIPath, nil
}

func isPrivateIPLiteral(host string) bool {
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
}

func invoiceNinjaNormalizeList(payload any, key string) (any, error) {
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Invoice Ninja response is missing %s.", key)
	}
	records, ok := object["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Invoice Ninja response is missing %s.", key)
	}
	for _, record := range records {
		if _, ok := record.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Invoice Ninja returned malformed %s.", key)
		}
	}
	meta, _ := object["meta"].(map[string]any)
	pagination, _ := meta["pagination"].(map[string]any)
	intField := func(name string, fallback int) int {
		value, ok := pagination[name].(float64)
		if !ok || value != float64(int(value)) {
			return fallback
		}
		return int(value)
	}
	total := intField("total", len(records))
	count := intField("count", len(records))
	perPage := intField("per_page", count)
	currentPage := intField("current_page", 1)
	if currentPage < 1 {
		currentPage = 1
	}
	totalPages := intField("total_pages", 0)
	if totalPages == 0 {
		if perPage > 0 {
			totalPages = (total + perPage - 1) / perPage
		} else if total > 0 {
			totalPages = 1
		}
	}
	return map[string]any{
		key: records,
		"pagination": map[string]any{
			"total": total, "count": count, "perPage": perPage,
			"currentPage": currentPage, "totalPages": totalPages,
		},
	}, nil
}

func invoiceNinjaErrorMessage(payload any) string {
	object, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error"} {
		if text := providers.ProviderStringOrEmpty(object[key]); text != "" {
			return text
		}
	}
	if list, ok := object["errors"].([]any); ok {
		parts := []string{}
		for _, item := range list {
			if text, ok := item.(string); ok {
				parts = append(parts, text)
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, ", ")
		}
	}
	if errors, ok := object["errors"].(map[string]any); ok {
		parts := []string{}
		for _, value := range errors {
			switch typed := value.(type) {
			case string:
				parts = append(parts, typed)
			case []any:
				for _, item := range typed {
					if text, ok := item.(string); ok {
						parts = append(parts, text)
					}
				}
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, ", ")
		}
	}
	return ""
}

func invoiceNinjaPagination(query url.Values, input map[string]any) {
	invoiceNinjaSetQuery(query, input, map[string]string{
		"page": "page", "perPage": "per_page", "include": "include", "filter": "filter", "sort": "sort",
	})
}

func invoiceNinjaSetQuery(query url.Values, input map[string]any, fields map[string]string) {
	for inputKey, queryKey := range fields {
		switch typed := input[inputKey].(type) {
		case string:
			if typed != "" {
				query.Set(queryKey, typed)
			}
		case float64:
			query.Set(queryKey, strconv.FormatFloat(typed, 'f', -1, 64))
		case bool:
			query.Set(queryKey, strconv.FormatBool(typed))
		}
	}
}

func invoiceNinjaCompact(input map[string]any, fields map[string]string) map[string]any {
	out := make(map[string]any)
	for inputKey, bodyKey := range fields {
		if value, ok := input[inputKey]; ok && value != nil {
			out[bodyKey] = value
		}
	}
	return out
}

func invoiceNinjaClientBody(input map[string]any) map[string]any {
	body := invoiceNinjaCompact(input, map[string]string{
		"name": "name", "website": "website", "phone": "phone", "privateNotes": "private_notes",
		"publicNotes": "public_notes", "address1": "address1", "address2": "address2",
		"city": "city", "state": "state", "postalCode": "postal_code", "countryId": "country_id",
		"countryCode": "country_code", "vatNumber": "vat_number", "idNumber": "id_number", "number": "number",
	})
	if contacts, ok := input["contacts"].([]any); ok {
		mapped := make([]any, 0, len(contacts))
		for _, item := range contacts {
			contact, _ := item.(map[string]any)
			mapped = append(mapped, invoiceNinjaCompact(contact, map[string]string{
				"firstName": "first_name", "lastName": "last_name", "email": "email",
				"phone": "phone", "sendEmail": "send_email",
			}))
		}
		body["contacts"] = mapped
	}
	return body
}

func invoiceNinjaInvoiceBody(input map[string]any) map[string]any {
	body := invoiceNinjaCompact(input, map[string]string{
		"clientId": "client_id", "date": "date", "dueDate": "due_date", "number": "number",
		"purchaseOrderNumber": "po_number", "terms": "terms", "publicNotes": "public_notes",
		"privateNotes": "private_notes", "footer": "footer", "discount": "discount",
		"isAmountDiscount": "is_amount_discount", "partial": "partial",
	})
	if items, ok := input["lineItems"].([]any); ok {
		mapped := make([]any, 0, len(items))
		for _, item := range items {
			line, _ := item.(map[string]any)
			mapped = append(mapped, invoiceNinjaCompact(line, map[string]string{
				"quantity": "quantity", "cost": "cost", "productKey": "product_key", "notes": "notes",
				"discount": "discount", "isAmountDiscount": "is_amount_discount",
				"taxName1": "tax_name1", "taxRate1": "tax_rate1", "taxName2": "tax_name2", "taxRate2": "tax_rate2",
			}))
		}
		body["line_items"] = mapped
	}
	return body
}

func invoiceNinjaActionQuery(query url.Values, input map[string]any) {
	invoiceNinjaSetQuery(query, input, map[string]string{
		"sendEmail": "send_email", "markSent": "mark_sent", "paid": "paid", "amountPaid": "amount_paid",
	})
}

func invoiceNinjaPaymentBody(input map[string]any) map[string]any {
	body := invoiceNinjaCompact(input, map[string]string{
		"clientId": "client_id", "amount": "amount", "date": "date",
		"transactionReference": "transaction_reference", "privateNotes": "private_notes", "number": "number",
	})
	if typeID, ok := input["paymentTypeId"]; ok && typeID != nil {
		body["type_id"] = providers.ProviderStringValue(typeID)
	}
	if invoices, ok := input["invoices"].([]any); ok {
		mapped := make([]any, 0, len(invoices))
		for _, item := range invoices {
			allocation, _ := item.(map[string]any)
			mapped = append(mapped, map[string]any{"invoice_id": allocation["invoiceId"], "amount": allocation["amount"]})
		}
		body["invoices"] = mapped
	}
	return body
}
