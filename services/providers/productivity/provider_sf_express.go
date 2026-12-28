package productivity

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"app/services/contract"
	"app/services/providers"
)

const (
	sfExpressBaseURL           = "https://bspgw.sf-express.com/std/service"
	sfExpressSandboxURL        = "https://sfapi-sbox.sf-express.com/std/service"
	sfExpressAltURL            = "https://sfapi.sf-express.com/std/service"
	sfExpressPlatformSuccess   = "A1000"
	sfExpressBusinessSuccess   = "S0000"
	sfExpressUFTLServicePrefix = "FOP_RECE_UFTL_"
)

// sfExpressBaseURLByServiceCode lists the services whose documented production
// gateway differs from the default bspgw host.
var sfExpressBaseURLByServiceCode = map[string]string{
	"COM_RECE_BRAND_INSP_ADD_IMAGES":         sfExpressAltURL,
	"COM_RECE_CITYWIDE_PRINT_STATUS":         sfExpressAltURL,
	"COM_RECE_CITYWIDE_PRINT_SUBMIT":         sfExpressAltURL,
	"COM_RECE_DELIVERY_OPERATION_VERIFY":     sfExpressAltURL,
	"COM_RECE_EOS_ADD_STORE_INFO":            sfExpressAltURL,
	"COM_RECE_EOS_ADD_VILLAGE_STORE_IMG":     sfExpressAltURL,
	"COM_RECE_EOS_ADD_VILLAGE_STORE_INFO":    sfExpressAltURL,
	"COM_RECE_EOS_FC_WBSTORE_ADD_OR_UPDATE":  sfExpressAltURL,
	"COM_RECE_EOS_YSF_WBSTORE_ADD_OR_UPDATE": sfExpressAltURL,
	"COM_RECE_FC_SETTLE_VERIFY":              sfExpressAltURL,
	"COM_RECE_KB_CUST_REC_PACK":              sfExpressAltURL,
	"COM_RECE_KB_HANDOVER_PACK":              sfExpressAltURL,
	"COM_RECE_KB_PRE_HANDOVER_PACK":          sfExpressAltURL,
	"COM_RECE_KB_SEND_SMS":                   sfExpressAltURL,
	"COM_RECE_KB_STORE_IMG_ADD":              sfExpressAltURL,
	"COM_RECE_KB_STORE_SAVE":                 sfExpressAltURL,
	"COM_RECE_KB_WAYBILL_CHECK":              sfExpressAltURL,
	"COM_RECE_KB_WILLBILLBUSS_659":           sfExpressAltURL,
	"COM_RECE_KB_WILLBILLBUSS_EXPRESS_CHECK": sfExpressAltURL,
	"COM_RECE_NOTIFY_REC":                    sfExpressAltURL,
	"COM_RECE_QUERY_CENTRALIZE_EXPRESS":      sfExpressAltURL,
	"COM_RECE_QUERY_WAYBILL_ROUTE":           sfExpressAltURL,
	"COM_RECE_SEND_SMS_BY_WAYBILL":           sfExpressAltURL,
	"COM_RECE_STORE_EXPRESS_CHECK":           sfExpressAltURL,
	"COM_RECE_TEMP_STORE":                    sfExpressAltURL,
	"COM_RECE_VALIDATE_DELIVERY_PWD":         sfExpressAltURL,
	"COM_RECE_VERIFY_WAYBILL_NUMBER":         sfExpressAltURL,
	"EXP_RECE_REGISTER_ROUTE":                sfExpressAltURL,
	"SCS_RECE_CALC_TRANSPORT_FEE":            sfExpressAltURL,
	"SCS_RECE_CANCEL_ORDER":                  sfExpressAltURL,
	"SCS_RECE_CHECK_TRANSPORT_FLOW":          sfExpressAltURL,
	"SCS_RECE_CREATE_ORDER":                  sfExpressAltURL,
	"SCS_RECE_ESTIMATE_DELIVER_TM":           sfExpressAltURL,
	"SCS_RECE_QUERY_ORDER_INFO":              sfExpressAltURL,
	"SCS_RECE_QUERY_ROUTE":                   sfExpressAltURL,
	"SCS_RECE_QUERY_WAYBILL_NO":              sfExpressAltURL,
}

type sfExpressCredential struct {
	PartnerID          string `json:"partnerId"`
	CheckWord          string `json:"checkWord"`
	SignatureAlgorithm string `json:"signatureAlgorithm"`
	CityClientCode     string `json:"cityClientCode"`
	Sandbox            string `json:"sandbox"`
	Timestamp          string `json:"timestamp"`
	Source             string `json:"source"`
}

func (c sfExpressCredential) sandbox() bool {
	return strings.EqualFold(strings.TrimSpace(c.Sandbox), "true")
}

func (c sfExpressCredential) algorithm() string {
	alg := strings.ToLower(strings.TrimSpace(c.SignatureAlgorithm))
	if alg == "" {
		return "standard_md5"
	}
	return alg
}

type sfExpressExecutor struct {
	client     *http.Client
	baseURL    string
	sandboxURL string
	altURL     string
}

// NewSfExpressExecutor returns the native SF Express Open Platform executor.
func NewSfExpressExecutor() *sfExpressExecutor {
	return &sfExpressExecutor{
		client:     http.DefaultClient,
		baseURL:    sfExpressBaseURL,
		sandboxURL: sfExpressSandboxURL,
		altURL:     sfExpressAltURL,
	}
}

func (e *sfExpressExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (result any, err error) {
	credential, err := sfExpressParseCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			err = providers.ProviderRedactError(err, credential.CheckWord)
		}
	}()

	action := strings.TrimPrefix(req.ActionID, "sf_express.")
	route, ok := sfExpressRoutes[action]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	msgData, extraForm, err := sfExpressBuildPayload(route, action, req.Input, credential)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, route, msgData, extraForm, credential)
	if err != nil {
		return nil, err
	}

	return sfExpressBuildResponse(route, req.Input, payload)
}

func sfExpressParseCredential(raw string) (sfExpressCredential, error) {
	var credential sfExpressCredential
	if strings.TrimSpace(raw) == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The sf_express Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(raw), &credential); err != nil {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The sf_express Connection credential must be a JSON object.")
	}
	credential.PartnerID = strings.TrimSpace(credential.PartnerID)
	credential.CheckWord = strings.TrimSpace(credential.CheckWord)
	credential.CityClientCode = strings.TrimSpace(credential.CityClientCode)
	if credential.PartnerID == "" || credential.CheckWord == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The sf_express Connection credential needs partnerId and checkWord.")
	}
	sandbox := strings.ToLower(strings.TrimSpace(credential.Sandbox))
	if sandbox != "" && sandbox != "true" && sandbox != "false" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "sandbox must be true or false.")
	}
	switch credential.algorithm() {
	case "standard_md5", "simple_md5", "sm3":
	default:
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "signatureAlgorithm must be standard_md5, simple_md5 or sm3.")
	}
	return credential, nil
}

func sfExpressBuildPayload(route sfRoute, action string, input map[string]any, credential sfExpressCredential) (any, map[string]string, error) {
	known := make(map[string]sfField, len(route.fields))
	for _, field := range route.fields {
		known[field.in] = field
	}
	for name := range input {
		if _, ok := known[name]; !ok {
			return nil, nil, contract.Errorf(contract.ErrInvalidInput, "Unknown sf_express input field %s.", name)
		}
	}

	formFields := make(map[string]bool, len(route.extraForm))
	for _, field := range route.extraForm {
		formFields[field.in] = true
	}
	payload := map[string]any{}
	for _, field := range route.fields {
		if formFields[field.in] {
			continue
		}
		value, present := input[field.in]
		if !present || value == nil {
			if field.required {
				return nil, nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", field.in)
			}
			continue
		}
		converted, include, err := sfExpressConvertField(field, value)
		if err != nil {
			return nil, nil, err
		}
		if include {
			payload[field.wire] = converted
		}
	}

	if route.cityClient {
		if credential.CityClientCode == "" {
			return nil, nil, contract.Errorf(contract.ErrCredentialInvalid, "The sf_express Connection credential needs cityClientCode for %s.", action)
		}
		payload["clientCode"] = credential.CityClientCode
	}

	extraForm := map[string]string{}
	for _, field := range route.extraForm {
		value, ok := input[field.in].(string)
		if !ok || strings.TrimSpace(value) == "" {
			return nil, nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", field.in)
		}
		extraForm[field.wire] = value
	}

	if route.payloadIsArray {
		return []any{payload}, extraForm, nil
	}
	return payload, extraForm, nil
}

func sfExpressConvertField(field sfField, value any) (any, bool, error) {
	if field.enum != "" {
		table, ok := sfExpressEnums[field.enum]
		if !ok {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s has an unsupported enum mapping.", field.in)
		}
		text, ok := value.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", field.in)
		}
		if len(table.allowed) > 0 && !table.allowed[text] {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be one of the allowed values.", field.in)
		}
		wireValue := table.defaultValue
		for candidate, inputValue := range table.values {
			if inputValue == text {
				wireValue = candidate
				break
			}
		}
		if wireValue == "" {
			return nil, false, nil
		}
		if number, err := strconv.Atoi(wireValue); err == nil {
			return number, true, nil
		}
		return wireValue, true, nil
	}

	if field.datetime {
		text, ok := value.(string)
		if !ok || !sfExpressDateTimePattern(text) {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be in YYYY-MM-DD HH:mm:ss format.", field.in)
		}
		return text, true, nil
	}

	switch field.kind {
	case "flag01":
		flag, ok := value.(bool)
		if !ok {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", field.in)
		}
		if flag {
			return 1, true, nil
		}
		return 0, true, nil
	case "flagStr":
		flag, ok := value.(bool)
		if !ok {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", field.in)
		}
		if flag {
			return "1", true, nil
		}
		return "0", true, nil
	case "bool":
		if _, ok := value.(bool); !ok {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", field.in)
		}
		return value, true, nil
	case "csv", "pipe":
		items, ok := value.([]any)
		if !ok {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of strings.", field.in)
		}
		parts := make([]string, 0, len(items))
		for _, item := range items {
			text, ok := item.(string)
			if !ok || text == "" {
				return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must contain non-empty strings.", field.in)
			}
			parts = append(parts, text)
		}
		if len(parts) == 0 {
			return nil, false, nil
		}
		if field.kind == "csv" {
			return strings.Join(parts, ","), true, nil
		}
		return strings.Join(parts, "|"), true, nil
	case "array":
		if _, ok := value.([]any); !ok {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", field.in)
		}
		return sfExpressCamelize(value), true, nil
	}

	switch typed := value.(type) {
	case string:
		if field.required && strings.TrimSpace(typed) == "" {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", field.in)
		}
		return typed, true, nil
	case bool, float64, int, int64, json.Number:
		return typed, true, nil
	case map[string]any:
		return sfExpressCamelize(typed), true, nil
	case []any:
		return sfExpressCamelize(typed), true, nil
	default:
		return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s has an unsupported value type.", field.in)
	}
}

func sfExpressDateTimePattern(value string) bool {
	if len(value) != 19 {
		return false
	}
	for i, c := range value {
		switch {
		case i == 4 || i == 7 || i == 10 || i == 13 || i == 16:
			if c != '-' && c != ' ' && c != ':' {
				return false
			}
		case unicode.IsDigit(c):
		default:
			return false
		}
	}
	return value[4] == '-' && value[7] == '-' && value[10] == ' ' && value[13] == ':' && value[16] == ':'
}

// sfExpressCamelize converts snake_case keys in nested input objects to the
// camelCase keys the SF Express Open Platform expects on the wire.
func sfExpressCamelize(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[sfExpressCamelKey(key)] = sfExpressCamelize(item)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = sfExpressCamelize(item)
		}
		return out
	default:
		return value
	}
}

func sfExpressCamelKey(key string) string {
	if !strings.Contains(key, "_") {
		return key
	}
	parts := strings.Split(key, "_")
	var builder strings.Builder
	builder.WriteString(parts[0])
	for _, part := range parts[1:] {
		if part == "" {
			continue
		}
		runes := []rune(part)
		runes[0] = unicode.ToUpper(runes[0])
		builder.WriteString(string(runes))
	}
	return builder.String()
}

func (e *sfExpressExecutor) request(ctx context.Context, route sfRoute, msgData any, extraForm map[string]string, credential sfExpressCredential) (any, error) {
	body, err := sfExpressJSONStringify(msgData)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The sf_express request body is not JSON serializable.")
	}
	timestamp := strconv.FormatInt(time.Now().UnixMilli(), 10)
	requestID, err := sfExpressUUID()
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Generating the sf_express requestID failed.")
	}

	form := url.Values{
		"partnerID":   {credential.PartnerID},
		"requestID":   {requestID},
		"serviceCode": {route.service},
		"timestamp":   {timestamp},
		"msgDigest":   {sfExpressSign(body, timestamp, credential.CheckWord, credential.algorithm())},
		"msgData":     {body},
	}
	for name, value := range extraForm {
		form.Set(name, value)
	}

	baseURL := e.baseURL
	if credential.sandbox() {
		baseURL = e.sandboxURL
	} else if override, ok := sfExpressBaseURLByServiceCode[route.service]; ok {
		baseURL = override
		if e.altURL != sfExpressAltURL {
			baseURL = e.altURL
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     baseURL,
		RawBody: form.Encode(),
		Headers: map[string]string{
			"content-type": "application/x-www-form-urlencoded",
			"accept":       "application/json",
			"user-agent":   providers.ProviderUserAgent,
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.CheckWord)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, credential.CheckWord, "SF Express")
	}

	var outer any
	if err := json.Unmarshal(raw, &outer); err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "SF Express returned invalid JSON."), credential.CheckWord)
	}
	record, ok := outer.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "SF Express response must be an object."), credential.CheckWord)
	}
	payload, err := sfExpressUnwrapEnvelope(record, route.service)
	return payload, providers.ProviderRedactError(err, credential.CheckWord)
}

func sfExpressJSONStringify(value any) (string, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buffer.String(), "\n"), nil
}

func sfExpressUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// sfExpressJavaURLEncode matches java.net.URLEncoder.encode(text, "UTF-8"),
// which is the pre-hash encoding used by the standard_md5 signature algorithm.
func sfExpressJavaURLEncode(value string) string {
	var builder strings.Builder
	for i := 0; i < len(value); i++ {
		c := value[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9',
			c == '.', c == '-', c == '*', c == '_':
			builder.WriteByte(c)
		case c == ' ':
			builder.WriteByte('+')
		default:
			fmt.Fprintf(&builder, "%%%02X", c)
		}
	}
	return builder.String()
}

func sfExpressSign(msgData, timestamp, checkWord, algorithm string) string {
	text := msgData + timestamp + checkWord
	if algorithm == "sm3" {
		return sfExpressSM3Hex(text)
	}
	input := text
	if algorithm == "standard_md5" {
		input = sfExpressJavaURLEncode(text)
	}
	sum := md5.Sum([]byte(input))
	return base64.StdEncoding.EncodeToString(sum[:])
}

func sfExpressUnwrapEnvelope(outer map[string]any, serviceCode string) (any, error) {
	code, _ := outer["apiResultCode"].(string)
	if code != "" && code != sfExpressPlatformSuccess {
		return nil, sfExpressPlatformError(code, sfExpressOptionalString(outer["apiErrorMsg"]))
	}

	var rawData any
	if code == "" {
		rawData = outer
	} else {
		rawData = outer["apiResultData"]
	}
	if text, ok := rawData.(string); ok {
		if strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SF Express apiResultData is empty.")
		}
		if err := json.Unmarshal([]byte(text), &rawData); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SF Express returned invalid apiResultData JSON.")
		}
	} else if rawData == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "SF Express response is missing apiResultData.")
	}
	record, ok := rawData.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "SF Express apiResultData must be an object.")
	}

	if strings.HasPrefix(serviceCode, sfExpressUFTLServicePrefix) {
		if status, ok := sfExpressOptionalNumber(record["status"]); ok {
			if status != 200 || sfExpressFalseFlag(record["success"]) {
				return nil, sfExpressUFTLError(status, sfExpressOptionalString(record["msg"]))
			}
			return record["data"], nil
		}
	}

	success, hasSuccess := record["success"]
	if !hasSuccess {
		errorCode := sfExpressOptionalString(record["errorCode"])
		if errorCode == "" {
			errorCode = sfExpressOptionalString(record["code"])
		}
		if errorCode != "" && errorCode != sfExpressBusinessSuccess {
			message := sfExpressOptionalString(record["errorMessage"])
			if message == "" {
				message = sfExpressOptionalString(record["errorMsg"])
			}
			return nil, sfExpressBusinessError(errorCode, message)
		}
		payload, ok := sfExpressEnvelopePayload(record)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SF Express response shape is not recognized.")
		}
		return payload, nil
	}

	if !sfExpressTrueFlag(success) {
		errorCode := sfExpressOptionalString(record["errorCode"])
		if errorCode == "" {
			errorCode = sfExpressOptionalString(record["code"])
		}
		message := sfExpressOptionalString(record["errorMsg"])
		if message == "" {
			message = sfExpressOptionalString(record["errorMessage"])
		}
		if message == "" {
			message = sfExpressOptionalString(record["message"])
		}
		if message == "" {
			message = sfExpressOptionalString(record["msg"])
		}
		return nil, sfExpressBusinessError(errorCode, message)
	}
	payload, _ := sfExpressEnvelopePayload(record)
	return payload, nil
}

func sfExpressEnvelopePayload(record map[string]any) (any, bool) {
	for _, key := range []string{"msgData", "obj", "data"} {
		if value, ok := record[key]; ok {
			return value, true
		}
	}
	return nil, false
}

func sfExpressOptionalString(value any) string {
	text, _ := value.(string)
	return text
}

func sfExpressOptionalNumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case json.Number:
		number, err := typed.Float64()
		return number, err == nil
	case string:
		number, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		if err != nil {
			return 0, false
		}
		return number, true
	default:
		return 0, false
	}
}

func sfExpressTrueFlag(value any) bool {
	if flag, ok := value.(bool); ok {
		return flag
	}
	text, _ := value.(string)
	return text == "true"
}

func sfExpressFalseFlag(value any) bool {
	if flag, ok := value.(bool); ok {
		return !flag
	}
	text, _ := value.(string)
	return text == "false"
}

func sfExpressInputError(message string) error {
	return contract.Errorf(contract.ErrInvalidInput, "%s", message)
}

func sfExpressResponseError(message string) error {
	return contract.Errorf(contract.ErrProviderRequest, "%s", message)
}

func sfExpressPlatformError(code, message string) error {
	detail := message
	if detail == "" {
		detail = "SF Express request failed with code " + code
	}
	switch code {
	case "A1006", "A1011", "A1003", "A1004":
		return &contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: detail}
	case "A1005":
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: detail}
	case "A1001", "A1002", "A1007", "A1010":
		return sfExpressInputError(detail)
	default:
		return sfExpressResponseError(detail)
	}
}

func sfExpressUFTLError(status float64, message string) error {
	detail := message
	if detail == "" {
		detail = fmt.Sprintf("SF Express request failed with status %g.", status)
	}
	switch {
	case status >= 500 && status < 600:
		return sfExpressResponseError(detail)
	case status == 429:
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: detail}
	case status == 401 || status == 403:
		return &contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: detail}
	default:
		return sfExpressInputError(detail)
	}
}

func sfExpressBusinessError(code, message string) error {
	detail := message
	if detail == "" {
		if code == "" {
			detail = "SF Express request failed."
		} else {
			detail = "SF Express request failed with code " + code
		}
	}
	if code == "" || code == "S0001" || code == "S0003" {
		return sfExpressResponseError(detail)
	}
	return sfExpressInputError(detail)
}

func sfExpressBuildResponse(route sfRoute, input map[string]any, payload any) (any, error) {
	spec := route.response
	if spec == "" {
		return payload, nil
	}
	switch spec {
	case "empty":
		return map[string]any{}, nil
	case "validate":
		valid, ok := payload.(bool)
		if !ok {
			return nil, sfExpressResponseError("SF Express waybill validation response must be a boolean.")
		}
		return map[string]any{"waybillNo": input["waybill_no"], "valid": valid}, nil
	case "payloadMsg":
		record, _ := sfExpressRecordOrEmpty(payload)
		return map[string]any{"msg": record["msg"]}, nil
	case "centralism":
		record, _ := sfExpressRecordOrEmpty(payload)
		isCentralism, _ := record["isCentralism"].(bool)
		return map[string]any{"isCentralism": isCentralism}, nil
	}

	result := map[string]any{}
	for _, clause := range strings.Split(spec, ";") {
		switch {
		case strings.HasPrefix(clause, "const:"):
			for _, item := range strings.Split(clause[6:], ",") {
				key, raw, _ := strings.Cut(item, "=")
				switch raw {
				case "true":
					result[key] = true
				case "false":
					result[key] = false
				case "null":
					result[key] = nil
				default:
					result[key] = raw
				}
			}
		case strings.HasPrefix(clause, "echo:"):
			for _, outKey := range strings.Split(clause[5:], ",") {
				if value, ok := sfExpressEchoValue(input, outKey); ok {
					result[outKey] = value
				}
			}
		case strings.HasPrefix(clause, "wrap:"):
			for _, key := range strings.Split(clause[5:], ",") {
				if record, ok := payload.(map[string]any); ok {
					if value, exists := record[key]; exists {
						result[key] = value
					}
					continue
				}
				if payload != nil {
					result[key] = payload
				}
			}
		}
	}
	if len(result) == 0 && payload != nil {
		return payload, nil
	}
	return result, nil
}

func sfExpressRecordOrEmpty(payload any) (map[string]any, bool) {
	record, ok := payload.(map[string]any)
	if !ok {
		return map[string]any{}, false
	}
	return record, true
}

func sfExpressEchoValue(input map[string]any, key string) (any, bool) {
	if value, ok := input[key]; ok {
		return value, true
	}
	snake := sfExpressSnakeKey(key)
	if value, ok := input[snake]; ok {
		return value, true
	}
	return nil, false
}

func sfExpressSnakeKey(key string) string {
	var builder strings.Builder
	for i, r := range key {
		if unicode.IsUpper(r) {
			if i > 0 {
				builder.WriteByte('_')
			}
			builder.WriteRune(unicode.ToLower(r))
			continue
		}
		builder.WriteRune(r)
	}
	return builder.String()
}
