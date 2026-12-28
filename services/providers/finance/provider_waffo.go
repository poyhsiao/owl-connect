package finance

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const waffoBaseURL = "https://api.waffo.ai"

type waffoCredential struct {
	MerchantID string `json:"merchantId"`
	PrivateKey string `json:"privateKey"`
}

type waffoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWaffoExecutor() *waffoExecutor {
	return &waffoExecutor{client: http.DefaultClient, baseURL: waffoBaseURL}
}

var waffoRESTPaths = map[string]string{
	"waffo.create_store":                "/v1/actions/store/create-store",
	"waffo.create_one_time_product":     "/v1/actions/onetime-product/create-product",
	"waffo.create_subscription_product": "/v1/actions/subscription-product/create-product",
	"waffo.create_checkout_session":     "/v1/actions/checkout/create-session",
	"waffo.cancel_subscription":         "/v1/actions/subscription-order/cancel-order",
	"waffo.create_refund_ticket":        "/api/actions/refund-ticket/create-ticket",
	"waffo.resubmit_refund_ticket":      "/api/actions/refund-ticket/resubmit-ticket",
}

func (e *waffoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	restPath, isREST := waffoRESTPaths[req.ActionID]
	switch {
	case isREST, req.ActionID == "waffo.run_query",
		req.ActionID == "waffo.list_stores", req.ActionID == "waffo.list_products",
		req.ActionID == "waffo.update_product", req.ActionID == "waffo.set_product_status",
		req.ActionID == "waffo.publish_product", req.ActionID == "waffo.search_orders",
		req.ActionID == "waffo.search_payments", req.ActionID == "waffo.search_refund_tickets":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	var credential waffoCredential
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Waffo Pancake Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Waffo Pancake Connection credential must be a JSON object.")
	}
	credential.MerchantID = strings.TrimSpace(credential.MerchantID)
	privateKey, err := waffoParsePrivateKey(credential.PrivateKey)
	if err != nil {
		return nil, err
	}
	if credential.MerchantID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "merchantId and privateKey are required.")
	}

	path, body, err := waffoRequestForAction(req.ActionID, req.Input, restPath)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Waffo input could not be encoded.")
	}
	headers, err := waffoSign(http.MethodPost, path, string(encoded), credential.MerchantID, privateKey, time.Now())
	if err != nil {
		return nil, err
	}

	base := strings.TrimRight(e.baseURL, "/")
	if base == "" {
		base = waffoBaseURL
	}
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method: http.MethodPost, URL: base + path, Headers: headers, RawBody: string(encoded),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.PrivateKey)
	}
	payload, err := providers.ProviderJSONObject(raw, "Waffo")
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.PrivateKey)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error")
		if message == "" {
			message = fmt.Sprintf("Waffo request failed with status %d", status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), credential.PrivateKey)
	}
	if errors, ok := payload["errors"].([]any); ok && len(errors) > 0 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error")
		if message == "" {
			message = "Waffo GraphQL query failed"
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "%s", message), credential.PrivateKey)
	}
	if data, ok := payload["data"].(map[string]any); ok {
		return data, nil
	}

	return payload, nil
}

func waffoParsePrivateKey(raw string) (*rsa.PrivateKey, error) {
	pemText := strings.ReplaceAll(strings.TrimSpace(raw), `\n`, "\n")
	block, _ := pem.Decode([]byte(pemText))
	if block == nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "privateKey must be a valid RSA private key in PEM format.")
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "privateKey must be a valid RSA private key in PEM format.")
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "privateKey must be an RSA private key.")
	}

	return key, nil
}

func waffoSign(method, path, body, merchantID string, key *rsa.PrivateKey, now time.Time) (map[string]string, error) {
	timestamp := strconv.FormatInt(now.Unix(), 10)
	sum := sha256.Sum256([]byte(body))
	canonical := strings.Join([]string{strings.ToUpper(method), path, timestamp, base64.StdEncoding.EncodeToString(sum[:])}, "\n")
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sha256Sum(canonical))
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Waffo private key could not sign the request.")
	}

	return map[string]string{
		"content-type":  "application/json",
		"x-merchant-id": merchantID,
		"x-timestamp":   timestamp,
		"x-signature":   base64.StdEncoding.EncodeToString(signature),
	}, nil
}

func sha256Sum(value string) []byte {
	sum := sha256.Sum256([]byte(value))
	return sum[:]
}

func waffoRequestForAction(action string, input map[string]any, restPath string) (string, map[string]any, error) {
	if restPath != "" {
		return restPath, input, nil
	}
	switch action {
	case "waffo.run_query":
		query, err := providers.ProviderInputString(input, "query")
		if err != nil {
			return "", nil, err
		}
		body := map[string]any{"query": query}
		if variables, ok := input["variables"].(map[string]any); ok {
			body["variables"] = variables
		}
		return "/v1/graphql", body, nil

	case "waffo.list_stores":
		return "/v1/graphql", map[string]any{"query": `query ListStores { stores { id name status slug supportEmail website prodEnabled createdAt updatedAt } }`, "variables": map[string]any{}}, nil

	case "waffo.list_products":
		productType := providers.ProviderStringOrEmpty(input["productType"])
		if productType != "one_time" && productType != "subscription" {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "productType must be one_time or subscription.")
		}
		storeID, err := providers.ProviderInputString(input, "storeId")
		if err != nil {
			return "", nil, err
		}
		limit, offset := waffoPagination(input)
		resource := "onetimeProducts"
		if productType == "subscription" {
			resource = "subscriptionProducts"
		}
		query := fmt.Sprintf(`query ListProducts($storeId: String!, $limit: Int!, $offset: Int!) { items: %s(filter: { storeId: { eq: $storeId } }, limit: $limit, offset: $offset) { id name description status } total: %sCount(filter: { storeId: { eq: $storeId } }) }`, resource, resource)
		return "/v1/graphql", map[string]any{"query": query, "variables": map[string]any{"storeId": storeID, "limit": limit, "offset": offset}}, nil

	case "waffo.update_product", "waffo.set_product_status", "waffo.publish_product":
		productType := providers.ProviderStringOrEmpty(input["productType"])
		if productType != "one_time" && productType != "subscription" {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "productType must be one_time or subscription.")
		}
		prefix := "/v1/actions/onetime-product/"
		if productType == "subscription" {
			prefix = "/v1/actions/subscription-product/"
		}
		suffix := "update-product"
		if action == "waffo.set_product_status" {
			suffix = "update-status"
		} else if action == "waffo.publish_product" {
			suffix = "publish-product"
		}
		body := map[string]any{}
		for k, v := range input {
			if k != "productType" {
				body[k] = v
			}
		}
		return prefix + suffix, body, nil

	case "waffo.search_orders":
		orderType := providers.ProviderStringOrEmpty(input["orderType"])
		if orderType != "one_time" && orderType != "subscription" {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "orderType must be one_time or subscription.")
		}
		storeID, err := providers.ProviderInputString(input, "storeId")
		if err != nil {
			return "", nil, err
		}
		limit, offset := waffoPagination(input)
		resource := "onetimeOrders"
		if orderType == "subscription" {
			resource = "subscriptionOrders"
		}
		query := fmt.Sprintf(`query SearchOrders($storeId: String!, $limit: Int!, $offset: Int!) { items: %s(storeId: $storeId, limit: $limit, offset: $offset) { id buyerEmail status orderMerchantExternalId createdAt } total: %sCount(storeId: $storeId) }`, resource, resource)
		return "/v1/graphql", map[string]any{"query": query, "variables": map[string]any{"storeId": storeID, "limit": limit, "offset": offset}}, nil

	case "waffo.search_payments":
		limit, offset := waffoPagination(input)
		query := `query SearchPayments($limit: Int!, $offset: Int!) { items: payments(limit: $limit, offset: $offset) { id orderId status refundStatus createdAt } total: paymentsCount }`
		return "/v1/graphql", map[string]any{"query": query, "variables": map[string]any{"limit": limit, "offset": offset}}, nil

	case "waffo.search_refund_tickets":
		limit, offset := waffoPagination(input)
		query := `query SearchRefundTickets($limit: Int!, $offset: Int!) { items: refundTickets(limit: $limit, offset: $offset) { id status subjectId createdAt } total: refundTicketsCount }`
		return "/v1/graphql", map[string]any{"query": query, "variables": map[string]any{"limit": limit, "offset": offset}}, nil
	}

	return "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
}

func waffoPagination(input map[string]any) (int, int) {
	limit := 10
	offset := 0
	if value, present, err := providers.ProviderOptionalInt(input, "limit"); err == nil && present {
		limit = value
	}
	if value, present, err := providers.ProviderOptionalInt(input, "offset"); err == nil && present {
		offset = value
	}
	if limit < 1 {
		limit = 10
	}
	if offset < 0 {
		offset = 0
	}

	return limit, offset
}
