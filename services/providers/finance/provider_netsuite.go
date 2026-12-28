package finance

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	netsuiteRecordPrefix = "/services/rest/record/v1"
	netsuiteQueryPrefix  = "/services/rest/query/v1"
)

type netsuiteCredential struct {
	AccountID      string `json:"accountId"`
	ConsumerKey    string `json:"consumerKey"`
	ConsumerSecret string `json:"consumerSecret"`
	TokenID        string `json:"tokenId"`
	TokenSecret    string `json:"tokenSecret"`
}

type netsuiteExecutor struct {
	client   *http.Client
	restBase string
}

func NewNetsuiteExecutor() *netsuiteExecutor {
	return &netsuiteExecutor{client: http.DefaultClient}
}

func (e *netsuiteExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential netsuiteCredential
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The netsuite Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The netsuite Connection credential must be a JSON object.")
	}
	credential.AccountID = strings.TrimSpace(credential.AccountID)
	credential.ConsumerKey = strings.TrimSpace(credential.ConsumerKey)
	credential.ConsumerSecret = strings.TrimSpace(credential.ConsumerSecret)
	credential.TokenID = strings.TrimSpace(credential.TokenID)
	credential.TokenSecret = strings.TrimSpace(credential.TokenSecret)
	if credential.AccountID == "" || credential.ConsumerKey == "" || credential.ConsumerSecret == "" ||
		credential.TokenID == "" || credential.TokenSecret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "netsuite needs accountId, consumerKey, consumerSecret, tokenId and tokenSecret.")
	}
	slug := strings.ToLower(strings.ReplaceAll(credential.AccountID, "_", "-"))
	if strings.ContainsAny(credential.AccountID, "/?#.") || strings.Trim(slug, "-") != slug || slug == "" ||
		strings.Trim(credential.AccountID, "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ_-") != "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "accountId must be a NetSuite account ID, not a host or URL.")
	}
	restBase := "https://" + slug + ".suitetalk.api.netsuite.com"
	if e.restBase != "" {
		restBase = e.restBase
	}
	input := req.Input
	var method, path string
	var query url.Values
	var body map[string]any
	extraHeaders := map[string]string{}
	switch req.ActionID {
	case "netsuite.run_suiteql":
		method, path = http.MethodPost, netsuiteQueryPrefix+"/suiteql"
		query = netsuiteIntQuery(input, "limit", "offset")
		statement, err := providers.ProviderInputString(input, "query")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"q": statement}
		extraHeaders["Prefer"] = "transient"
	case "netsuite.list_records":
		recordType, err := providers.ProviderInputString(input, "recordType")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, netsuiteRecordPrefix+"/"+providers.JSEncode(recordType)
		query = netsuiteIntQuery(input, "limit", "offset")
		if q := providers.ProviderOptionalString(input, "q"); q != "" {
			query.Set("q", q)
		}
	case "netsuite.get_record":
		recordType, err := providers.ProviderInputString(input, "recordType")
		if err != nil {
			return nil, err
		}
		recordID, err := providers.ProviderInputString(input, "recordId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, netsuiteRecordPrefix+"/"+providers.JSEncode(recordType)+"/"+providers.JSEncode(recordID)
		query = url.Values{}
		if value, ok := input["expandSubResources"]; ok && value != nil {
			query.Set("expandSubResources", strconv.FormatBool(value == true))
		}
	case "netsuite.create_record":
		recordType, err := providers.ProviderInputString(input, "recordType")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, netsuiteRecordPrefix+"/"+providers.JSEncode(recordType)
		recordBody, ok := input["body"].(map[string]any)
		if !ok || len(recordBody) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "body must be an object.")
		}
		body = recordBody
	case "netsuite.update_record":
		recordType, err := providers.ProviderInputString(input, "recordType")
		if err != nil {
			return nil, err
		}
		recordID, err := providers.ProviderInputString(input, "recordId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPatch, netsuiteRecordPrefix+"/"+providers.JSEncode(recordType)+"/"+providers.JSEncode(recordID)
		recordBody, ok := input["body"].(map[string]any)
		if !ok || len(recordBody) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "body must be an object.")
		}
		body = recordBody
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target := strings.TrimRight(restBase, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	parsed, _ := url.Parse(target)
	headers := map[string]string{"accept": "application/json"}
	for k, v := range extraHeaders {
		headers[k] = v
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	headers["authorization"] = netsuiteOAuthHeader(credential, method, parsed)
	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body, ResponseHeader: &responseHeader,
	})
	secrets := []string{credential.ConsumerSecret, credential.TokenSecret}
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(netsuiteStatusError(raw, status, req.ActionID), secrets...)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		if req.ActionID == "netsuite.create_record" || req.ActionID == "netsuite.update_record" {
			return map[string]any{"ok": true, "location": responseHeader.Get("location")}, nil
		}
		return map[string]any{}, nil
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "NetSuite returned invalid JSON."), secrets...)
	}
	switch req.ActionID {
	case "netsuite.run_suiteql":
		collection, err := netsuiteNormalizeCollection(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"result": collection}, nil
	case "netsuite.list_records":
		collection, err := netsuiteNormalizeCollection(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"records": collection}, nil
	case "netsuite.get_record":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "NetSuite record is invalid.")
		}
		return map[string]any{"record": record}, nil
	case "netsuite.create_record", "netsuite.update_record":
		result := map[string]any{"ok": true, "location": responseHeader.Get("location")}
		if record, ok := payload.(map[string]any); ok {
			result["record"] = record
		}
		return result, nil
	}

	return payload, nil
}

func netsuiteIntQuery(input map[string]any, keys ...string) url.Values {
	query := url.Values{}
	for _, key := range keys {
		value, ok, err := providers.ProviderOptionalInt(input, key)
		if err != nil {
			continue
		}
		if ok {
			if key == "limit" && value <= 0 {
				continue
			}
			if key == "offset" && value < 0 {
				continue
			}
			query.Set(key, strconv.Itoa(value))
		}
	}

	return query
}

func netsuiteRfc3986(value string) string {
	return strings.NewReplacer("!", "%21", "'", "%27", "(", "%28", ")", "%29", "*", "%2A").Replace(url.QueryEscape(value))
}

func netsuiteOAuthHeader(credential netsuiteCredential, method string, target *url.URL) string {
	nonceBytes := make([]byte, 16)
	_, _ = rand.Read(nonceBytes)
	params := map[string]string{
		"oauth_consumer_key":     credential.ConsumerKey,
		"oauth_token":            credential.TokenID,
		"oauth_signature_method": "HMAC-SHA256",
		"oauth_timestamp":        strconv.FormatInt(time.Now().Unix(), 10),
		"oauth_nonce":            hex.EncodeToString(nonceBytes),
		"oauth_version":          "1.0",
	}
	entries := make([][2]string, 0, len(params)+len(target.Query()))
	for key, values := range target.Query() {
		for _, value := range values {
			entries = append(entries, [2]string{netsuiteRfc3986(key), netsuiteRfc3986(value)})
		}
	}
	for key, value := range params {
		entries = append(entries, [2]string{netsuiteRfc3986(key), netsuiteRfc3986(value)})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i][0] == entries[j][0] {
			return entries[i][1] < entries[j][1]
		}
		return entries[i][0] < entries[j][0]
	})
	pairs := make([]string, 0, len(entries))
	for _, entry := range entries {
		pairs = append(pairs, entry[0]+"="+entry[1])
	}
	base := strings.Join([]string{
		strings.ToUpper(method),
		netsuiteRfc3986(target.Scheme + "://" + target.Host + target.Path),
		netsuiteRfc3986(strings.Join(pairs, "&")),
	}, "&")
	signingKey := netsuiteRfc3986(credential.ConsumerSecret) + "&" + netsuiteRfc3986(credential.TokenSecret)
	mac := hmac.New(sha256.New, []byte(signingKey))
	_, _ = mac.Write([]byte(base))
	params["oauth_signature"] = base64.StdEncoding.EncodeToString(mac.Sum(nil))
	parts := []string{`OAuth realm="` + netsuiteRfc3986(credential.AccountID) + `"`}
	keys := make([]string, 0, len(params))
	for key := range params {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s=%q", key, netsuiteRfc3986(params[key])))
	}

	return strings.Join(parts, ",")
}

func netsuiteNormalizeCollection(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "NetSuite response is invalid.")
	}
	count, err := netsuiteInteger(record, "count", 0)
	if err != nil {
		return nil, err
	}
	offset, err := netsuiteInteger(record, "offset", 0)
	if err != nil {
		return nil, err
	}
	total, err := netsuiteInteger(record, "totalResults", count)
	if err != nil {
		return nil, err
	}
	links, _ := record["links"].([]any)
	if links == nil {
		links = []any{}
	}
	items, _ := record["items"].([]any)
	if items == nil {
		items = []any{}
	}
	hasMore, _ := record["hasMore"].(bool)
	out := make(map[string]any, len(record)+4)
	for k, v := range record {
		out[k] = v
	}
	out["links"] = links
	out["count"] = count
	out["hasMore"] = hasMore
	out["offset"] = offset
	out["totalResults"] = total
	out["items"] = items

	return out, nil
}

func netsuiteInteger(record map[string]any, key string, fallback int) (int, error) {
	value, ok := record[key]
	if !ok || value == nil {
		return fallback, nil
	}
	number, ok := providers.ProviderInteger(value)
	if !ok {
		return 0, contract.Errorf(contract.ErrProviderRequest, "NetSuite %s must be an integer.", key)
	}

	return number, nil
}

func netsuiteStatusError(raw []byte, status int, action string) error {
	message := ""
	var record map[string]any
	if json.Unmarshal(raw, &record) == nil {
		if details, ok := record["o:errorDetails"].([]any); ok && len(details) > 0 {
			if first, ok := details[0].(map[string]any); ok {
				message = providers.ProviderOptionalString(first, "detail")
				if message == "" {
					message = providers.ProviderOptionalString(first, "message")
				}
			}
		}
		if message == "" {
			message = providers.ProviderOptionalString(record, "message")
		}
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: "NetSuite rate limit exceeded."}
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return contract.Errorf(contract.ErrCredentialInvalid, "NetSuite rejected the credential.")
	}
	if status == http.StatusNotFound && (action == "netsuite.get_record" || action == "netsuite.update_record") {
		return contract.Errorf(contract.ErrInvalidInput, "NetSuite resource was not found.")
	}
	if status >= 400 && status < 500 {
		if message != "" {
			return contract.Errorf(contract.ErrInvalidInput, "NetSuite rejected the request: %s", message)
		}
		return contract.Errorf(contract.ErrInvalidInput, "NetSuite rejected the request.")
	}

	return providers.ProviderStatusError(status, message)
}
