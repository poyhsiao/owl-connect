package productivity

import (
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const sfExpressTestCredential = `{"partnerId":"SF_PARTNER","checkWord":"super-secret-checkword"}`

type sfExpressCapture struct {
	path      string
	form      url.Values
	msgData   string
	msgDigest string
	service   string
	requestID string
	timestamp string
	partnerID string
	host      string
	body      string
}

func sfExpressTestExecutor(t *testing.T, handler http.HandlerFunc) (*sfExpressExecutor, *httptest.Server) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	executor := NewSfExpressExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	executor.sandboxURL = server.URL + "/sandbox"
	executor.altURL = server.URL + "/alt"
	return executor, server
}

func sfExpressOKEnvelope(msgData any) string {
	raw, _ := json.Marshal(map[string]any{
		"success": true,
		"msgData": msgData,
	})
	inner, _ := json.Marshal(map[string]any{
		"success":       true,
		"errorCode":     "S0000",
		"apiResultCode": "A1000",
		"apiResultData": string(raw),
	})
	_ = inner
	outer, _ := json.Marshal(map[string]any{
		"apiResultCode": "A1000",
		"apiResultData": string(raw),
	})
	return string(outer)
}

func sfExpressReadCapture(t *testing.T, r *http.Request) sfExpressCapture {
	t.Helper()
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	form, err := url.ParseQuery(string(raw))
	if err != nil {
		t.Fatalf("parse form: %v", err)
	}
	return sfExpressCapture{
		path:      r.URL.Path,
		form:      form,
		msgData:   form.Get("msgData"),
		msgDigest: form.Get("msgDigest"),
		service:   form.Get("serviceCode"),
		requestID: form.Get("requestID"),
		timestamp: form.Get("timestamp"),
		partnerID: form.Get("partnerID"),
		host:      r.Host,
		body:      string(raw),
	}
}

func TestSfExpressSM3Vectors(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"":    "1ab21d8355cfa17f8e61194831e81a8f22bec8c728fefb747ed035eb5082aa2b",
		"abc": "66c7f0f462eeedd9d1f2d46bdc10e4e24167c4875cf2f7a2297da02b8f4ba8e0",
		"abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq": "639b6cc5e64d9e37a390b192df4fa1ea0720ab747ff692b9f38c4e66ad7b8c05",
	}
	for input, want := range cases {
		if got := sfExpressSM3Hex(input); got != want {
			t.Errorf("sm3(%q) = %s, want %s", input, got, want)
		}
	}
}

func TestSfExpressSignatureAlgorithms(t *testing.T) {
	t.Parallel()
	msgData := `{"waybillNo":"SF1040275268927"}`
	timestamp := "1700000000000"
	checkWord := "secret word+&"
	text := msgData + timestamp + checkWord
	simple := md5.Sum([]byte(text))
	wantSimple := base64.StdEncoding.EncodeToString(simple[:])
	standard := md5.Sum([]byte(sfExpressJavaURLEncode(text)))
	wantStandard := base64.StdEncoding.EncodeToString(standard[:])
	if got := sfExpressSign(msgData, timestamp, checkWord, "simple_md5"); got != wantSimple {
		t.Errorf("simple_md5 = %s, want %s", got, wantSimple)
	}
	if got := sfExpressSign(msgData, timestamp, checkWord, "standard_md5"); got != wantStandard {
		t.Errorf("standard_md5 = %s, want %s", got, wantStandard)
	}
	if got := sfExpressSign(msgData, timestamp, checkWord, "sm3"); got != sfExpressSM3Hex(text) {
		t.Errorf("sm3 = %s, want %s", got, sfExpressSM3Hex(text))
	}
	if sfExpressJavaURLEncode("a b!'()~*-_.Z") != "a+b%21%27%28%29%7E*-_.Z" {
		t.Errorf("java encoding = %s", sfExpressJavaURLEncode("a b!'()~*-_.Z"))
	}
}

func TestSfExpressFeatureActionsAcrossModules(t *testing.T) {
	t.Parallel()

	var captures []sfExpressCapture
	executor, _ := sfExpressTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		captures = append(captures, sfExpressReadCapture(t, r))
		capture := captures[len(captures)-1]
		var result any = map[string]any{"ok": true}
		switch capture.service {
		case "EXP_RECE_VALIDATE_WAYBILLNO":
			result = true
		case "EXP_RECE_SEARCH_ROUTES":
			result = map[string]any{"results": []any{map[string]any{"waybillNo": "SF1040275268927"}}}
		case "EXP_EXCE_CHECK_PICKUP_TIME":
			result = map[string]any{"status": true, "startTm": "0900"}
		case "EXP_RECE_SEARCH_PROMITM":
			result = map[string]any{"searchNo": "SF1040275268927", "promiseTm": "2026-12-29 18:00:00"}
		case "EXP_RECE_FILTER_ORDER_BSP":
			result = []any{map[string]any{"filterResult": 1}}
		case "FOP_RECE_UFTL_OF_CITY_LIST":
			result = []any{"755", "021"}
		case "FOP_RECE_FORWARD_START_PAY":
			result = map[string]any{"payUrl": "https://pay.example/sf"}
		default:
			result = map[string]any{"orderId": "ORD-1", "waybillNo": "SF1040275268927"}
		}
		_, _ = w.Write([]byte(sfExpressOKEnvelope(result)))
	})

	cases := []struct {
		action string
		input  map[string]any
		code   string
		path   string
	}{
		{"sf_express.validate_waybill_no", map[string]any{"waybill_no": "SF1040275268927"}, "EXP_RECE_VALIDATE_WAYBILLNO", "/"},
		{"sf_express.search_routes", map[string]any{"tracking_numbers": []any{"SF1040275268927"}, "tracking_type": "client_order"}, "EXP_RECE_SEARCH_ROUTES", "/"},
		{"sf_express.check_pickup_time", map[string]any{"address": "Shenzhen", "address_type": "sender", "send_time": "2026-12-28 10:00:00"}, "EXP_EXCE_CHECK_PICKUP_TIME", "/"},
		{"sf_express.estimate_delivery_time", map[string]any{"waybill_no": "SF1040275268927", "check_type": "monthly_card", "check_nos": []any{"123"}}, "EXP_RECE_SEARCH_PROMITM", "/"},
		{"sf_express.filter_order", map[string]any{"orders": []any{map[string]any{"sender": map[string]any{"contact_name": "A"}}}}, "EXP_RECE_FILTER_ORDER_BSP", "/"},
		{"sf_express.create_order", sfExpressRequiredInput(t, "create_order"), "EXP_RECE_CREATE_ORDER", "/"},
		{"sf_express.print_waybill_pdf", map[string]any{"template_code": "T1", "documents": []any{map[string]any{"master_waybill_no": "SF1040275268927"}}}, "COM_RECE_CLOUD_PRINT_WAYBILLS", "/"},
		{"sf_express.coldchain_create_order", sfExpressRequiredInput(t, "coldchain_create_order"), "SCS_RECE_CREATE_ORDER", "/alt"},
		{"sf_express.freight_create_ltl_order", sfExpressRequiredInput(t, "freight_create_ltl_order"), "FOP_RECE_LTL_CREATE_ORDER", "/"},
		{"sf_express.freight_city_list_cities", map[string]any{}, "FOP_RECE_UFTL_OF_CITY_LIST", "/"},
		{"sf_express.freight_create_install_order", sfExpressRequiredInput(t, "freight_create_install_order"), "FOP_RECE_FIS_INSTALL_ORDER", "/"},
		{"sf_express.freight_forward_start_pay", map[string]any{"waybill_no": "SF1040275268927", "supplier_code": "SUP", "client_code": "FW-CLIENT"}, "FOP_RECE_FORWARD_START_PAY", "/"},
		{"sf_express.station_pre_handover_pack", sfExpressRequiredInput(t, "station_pre_handover_pack"), "COM_RECE_KB_PRE_HANDOVER_PACK", "/alt"},
		{"sf_express.register_route_push", sfExpressRequiredInput(t, "register_route_push"), "EXP_RECE_REGISTER_ROUTE", "/alt"},
	}

	credential := `{"partnerId":"SF_PARTNER","checkWord":"super-secret-checkword","cityClientCode":"CITY-CLIENT"}`
	for _, test := range cases {
		captures = nil
		result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Input:       test.input,
			Credentials: credential,
		})
		if err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
		if result == nil {
			t.Fatalf("%s: nil result", test.action)
		}
		if len(captures) != 1 {
			t.Fatalf("%s: got %d requests, want 1", test.action, len(captures))
		}
		capture := captures[0]
		if capture.service != test.code {
			t.Errorf("%s: serviceCode = %s, want %s", test.action, capture.service, test.code)
		}
		if capture.path != test.path {
			t.Errorf("%s: path = %s, want %s", test.action, capture.path, test.path)
		}
		if capture.partnerID != "SF_PARTNER" {
			t.Errorf("%s: partnerID = %s", test.action, capture.partnerID)
		}
		if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(capture.requestID) {
			t.Errorf("%s: requestID = %s is not a UUIDv4", test.action, capture.requestID)
		}
		if len(capture.timestamp) < 12 {
			t.Errorf("%s: timestamp = %s", test.action, capture.timestamp)
		}
		wantDigest := sfExpressSign(capture.msgData, capture.timestamp, "super-secret-checkword", "standard_md5")
		if capture.msgDigest != wantDigest {
			t.Errorf("%s: msgDigest mismatch", test.action)
		}
		var msgData map[string]any
		if test.action == "sf_express.filter_order" {
			var list []any
			if err := json.Unmarshal([]byte(capture.msgData), &list); err != nil || len(list) != 1 {
				t.Fatalf("%s: expected msgData array, got %s (%v)", test.action, capture.msgData, err)
			}
			msgData, _ = list[0].(map[string]any)
		} else if err := json.Unmarshal([]byte(capture.msgData), &msgData); err != nil {
			t.Fatalf("%s: invalid msgData %s: %v", test.action, capture.msgData, err)
		}
		switch test.action {
		case "sf_express.search_routes":
			if msgData["trackingType"] != float64(2) {
				t.Errorf("trackingType = %#v, want 2", msgData["trackingType"])
			}
		case "sf_express.check_pickup_time":
			if fmt.Sprint(msgData["addressType"]) != "1" {
				t.Errorf("addressType = %#v, want 1", msgData["addressType"])
			}
		case "sf_express.create_order":
			if msgData["orderId"] != "TEST-VALUE" {
				t.Errorf("create_order msgData = %#v", msgData)
			}
		case "sf_express.freight_city_list_cities":
			if msgData["clientCode"] != "CITY-CLIENT" {
				t.Errorf("clientCode = %#v, want CITY-CLIENT", msgData["clientCode"])
			}
		case "sf_express.freight_forward_start_pay":
			if capture.form.Get("clientCode") != "FW-CLIENT" || msgData["clientCode"] != nil {
				t.Errorf("clientCode must be a form-level field only: %#v", capture.form)
			}
		case "sf_express.station_pre_handover_pack":
			if result.(map[string]any)["waybillNo"] != "TEST-VALUE" {
				t.Errorf("result = %#v", result)
			}
		}
	}
}

func TestSfExpressSignatureOptionsAndSandbox(t *testing.T) {
	t.Parallel()
	var capture sfExpressCapture
	executor, _ := sfExpressTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		capture = sfExpressReadCapture(t, r)
		_, _ = w.Write([]byte(sfExpressOKEnvelope(true)))
	})
	for _, algorithm := range []string{"standard_md5", "simple_md5", "sm3"} {
		credential := fmt.Sprintf(`{"partnerId":"SF_PARTNER","checkWord":"secret","signatureAlgorithm":%q,"sandbox":"true","timestamp":"ignored","source":"owl"}`, algorithm)
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "sf_express.validate_waybill_no",
			Input:       map[string]any{"waybill_no": "SF1040275268927"},
			Credentials: credential,
		})
		if err != nil {
			t.Fatalf("%s: %v", algorithm, err)
		}
		if capture.path != "/sandbox" {
			t.Errorf("%s: sandbox path = %s", algorithm, capture.path)
		}
		want := sfExpressSign(capture.msgData, capture.timestamp, "secret", algorithm)
		if capture.msgDigest != want {
			t.Errorf("%s: digest = %s, want %s", algorithm, capture.msgDigest, want)
		}
	}
}

func TestSfExpressEnvelopeDialects(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		service  string
		response string
		wantKey  string
		wantVal  any
	}{
		{"bare envelope", "EXP_RECE_VALIDATE_WAYBILLNO", `{"success":true,"msgData":true}`, "valid", true},
		{"S0000 obj", "EXP_RECE_SEARCH_ROUTES", `{"apiResultCode":"A1000","apiResultData":{"success":true,"code":"S0000","obj":{"results":[{"a":1}]}}}`, "results", []any{map[string]any{"a": float64(1)}}},
		{"UFTL", "FOP_RECE_UFTL_OF_CITY_LIST", `{"apiResultCode":"A1000","apiResultData":{"status":200,"data":["755"]}}`, "cities", []any{"755"}},
	}
	for _, test := range cases {
		executor, _ := sfExpressTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(test.response))
		})
		action := "sf_express.validate_waybill_no"
		input := map[string]any{"waybill_no": "SF1040275268927"}
		if test.service == "FOP_RECE_UFTL_OF_CITY_LIST" {
			action, input = "sf_express.freight_city_list_cities", map[string]any{}
		} else if test.service == "EXP_RECE_SEARCH_ROUTES" {
			action, input = "sf_express.search_routes", map[string]any{"tracking_numbers": []any{"SF1040275268927"}}
		}
		result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: `{"partnerId":"SF_PARTNER","checkWord":"secret","cityClientCode":"CITY"}`,
		})
		if err != nil {
			t.Fatalf("%s: %v", test.name, err)
		}
		object, ok := result.(map[string]any)
		if !ok || fmt.Sprint(object[test.wantKey]) != fmt.Sprint(test.wantVal) {
			t.Errorf("%s: result = %#v, want %s=%v", test.name, result, test.wantKey, test.wantVal)
		}
	}
}

func TestSfExpressValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()
	executor, _ := sfExpressTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(sfExpressOKEnvelope(true)))
	})
	cases := []struct {
		name        string
		action      string
		input       map[string]any
		credentials string
		code        string
	}{
		{"empty credential", "sf_express.validate_waybill_no", map[string]any{"waybill_no": "SF1"}, "", "connection_credential_invalid"},
		{"bad JSON credential", "sf_express.validate_waybill_no", map[string]any{"waybill_no": "SF1"}, "{oops", "connection_credential_invalid"},
		{"missing checkWord", "sf_express.validate_waybill_no", map[string]any{"waybill_no": "SF1"}, `{"partnerId":"P"}`, "connection_credential_invalid"},
		{"bad sandbox", "sf_express.validate_waybill_no", map[string]any{"waybill_no": "SF1"}, `{"partnerId":"P","checkWord":"W","sandbox":"maybe"}`, "connection_credential_invalid"},
		{"bad algorithm", "sf_express.validate_waybill_no", map[string]any{"waybill_no": "SF1"}, `{"partnerId":"P","checkWord":"W","signatureAlgorithm":"sha256"}`, "connection_credential_invalid"},
		{"unknown action", "sf_express.no_such_action", map[string]any{}, sfExpressTestCredential, "action_not_found"},
		{"missing required", "sf_express.validate_waybill_no", map[string]any{}, sfExpressTestCredential, "invalid_input"},
		{"unknown input", "sf_express.validate_waybill_no", map[string]any{"waybill_no": "SF1", "extra": "x"}, sfExpressTestCredential, "invalid_input"},
		{"bad enum", "sf_express.check_pickup_time", map[string]any{"address": "A", "address_type": "unknown", "send_time": "2026-12-28 10:00:00"}, sfExpressTestCredential, "invalid_input"},
		{"bad datetime", "sf_express.check_pickup_time", map[string]any{"address": "A", "address_type": "sender", "send_time": "2026/12/28"}, sfExpressTestCredential, "invalid_input"},
		{"missing city client code", "sf_express.freight_city_list_cities", map[string]any{}, sfExpressTestCredential, "connection_credential_invalid"},
	}
	for _, test := range cases {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Input:       test.input,
			Credentials: test.credentials,
		})
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestSfExpressUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		status   int
		body     string
		code     string
		httpCode int
	}{
		{"platform signature", 200, `{"apiResultCode":"A1006","apiErrorMsg":"bad signature secret"}`, "provider_error", 502},
		{"platform rate limit", 200, `{"apiResultCode":"A1005","apiErrorMsg":"slow down"}`, "rate_limited", 429},
		{"platform input", 200, `{"apiResultCode":"A1001","apiErrorMsg":"invalid"}`, "invalid_input", 422},
		{"business input", 200, `{"apiResultCode":"A1000","apiResultData":"{\"success\":false,\"errorCode\":\"S0002\",\"errorMsg\":\"waybill invalid secret\"}"}`, "invalid_input", 422},
		{"business system", 200, `{"apiResultCode":"A1000","apiResultData":{"success":false,"errorCode":"S0001","errorMsg":"system busy"}}`, "provider_error", 502},
		{"UFTL business", 200, `{"apiResultCode":"A1000","apiResultData":{"status":10001,"msg":"bad city"}}`, "invalid_input", 422},
		{"UFTL upstream", 200, `{"apiResultCode":"A1000","apiResultData":{"status":503,"msg":"gateway down"}}`, "provider_error", 502},
		{"HTTP failure", 500, `{"message":"upstream exploded secret"}`, "provider_error", 502},
		{"invalid JSON", 200, `not json`, "provider_error", 502},
	}
	for _, test := range cases {
		executor, _ := sfExpressTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = w.Write([]byte(test.body))
		})
		action, input := "sf_express.validate_waybill_no", map[string]any{"waybill_no": "SF1"}
		if strings.HasPrefix(test.name, "UFTL") {
			action, input = "sf_express.freight_city_list_cities", map[string]any{}
		}
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: `{"partnerId":"SF_PARTNER","checkWord":"secret","cityClientCode":"CITY"}`,
		})
		providertest.RequireRuntimeStatus(t, err, test.code, test.httpCode)
		if strings.Contains(err.Error(), "secret") && test.name != "business system" {
			t.Errorf("%s: secret leaked in %q", test.name, err.Error())
		}
	}
}

func TestSfExpressRoutesCoverCatalogActions(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../catalog/sf_express.json")
	if err != nil {
		t.Fatalf("read catalog: %v", err)
	}
	var catalog struct {
		Actions []struct {
			Name string `json:"name"`
		} `json:"actions"`
	}
	if err := json.Unmarshal(raw, &catalog); err != nil {
		t.Fatalf("parse catalog: %v", err)
	}
	if len(catalog.Actions) != 155 {
		t.Fatalf("catalog actions = %d, want 155", len(catalog.Actions))
	}
	if len(sfExpressRoutes) != 155 {
		t.Fatalf("routes = %d, want 155", len(sfExpressRoutes))
	}
	for _, action := range catalog.Actions {
		route, ok := sfExpressRoutes[action.Name]
		if !ok {
			t.Errorf("missing route for %s", action.Name)
			continue
		}
		if route.service == "" {
			t.Errorf("empty serviceCode for %s", action.Name)
		}
	}
}

// sfExpressRequiredInput builds minimally typed values for every required field
// of a catalog action so fake-server feature tests exercise the real schema.
func sfExpressRequiredInput(t *testing.T, action string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile("../../catalog/sf_express.json")
	if err != nil {
		t.Fatalf("read catalog: %v", err)
	}
	var catalog struct {
		Actions []struct {
			Name        string `json:"name"`
			InputSchema struct {
				Required   []string `json:"required"`
				Properties map[string]struct {
					Type    any    `json:"type"`
					Enum    []any  `json:"enum"`
					Pattern string `json:"pattern"`
				} `json:"properties"`
			} `json:"inputSchema"`
		} `json:"actions"`
	}
	if err := json.Unmarshal(raw, &catalog); err != nil {
		t.Fatalf("parse catalog: %v", err)
	}
	for _, candidate := range catalog.Actions {
		if candidate.Name != action {
			continue
		}
		input := map[string]any{}
		for _, name := range candidate.InputSchema.Required {
			prop := candidate.InputSchema.Properties[name]
			if prop.Pattern == `^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$` {
				input[name] = "2026-12-28 10:00:00"
				continue
			}
			if len(prop.Enum) > 0 {
				input[name] = prop.Enum[0]
				continue
			}
			switch prop.Type {
			case "boolean":
				input[name] = true
			case "integer", "number":
				input[name] = float64(1)
			case "array":
				input[name] = []any{}
			case "object":
				input[name] = map[string]any{}
			default:
				input[name] = "TEST-VALUE"
			}
		}
		return input
	}
	t.Fatalf("action %s not found in catalog", action)
	return nil
}

func TestSfExpressAllActionsExecuteAgainstFakeServer(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../catalog/sf_express.json")
	if err != nil {
		t.Fatalf("read catalog: %v", err)
	}
	var catalog struct {
		Actions []struct {
			Name string `json:"name"`
		} `json:"actions"`
	}
	if err := json.Unmarshal(raw, &catalog); err != nil {
		t.Fatalf("parse catalog: %v", err)
	}

	var gotService string
	executor, _ := sfExpressTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		capture := sfExpressReadCapture(t, r)
		gotService = capture.service
		if capture.msgData == "" || capture.msgDigest == "" || capture.requestID == "" {
			t.Errorf("incomplete signed form for %s", capture.service)
		}
		var envelope string
		if capture.service == "EXP_RECE_VALIDATE_WAYBILLNO" {
			envelope = sfExpressOKEnvelope(true)
		} else {
			envelope = sfExpressOKEnvelope(map[string]any{"ok": true})
		}
		_, _ = w.Write([]byte(envelope))
	})
	credential := `{"partnerId":"SF_PARTNER","checkWord":"secret","cityClientCode":"CITY"}`
	for _, action := range catalog.Actions {
		gotService = ""
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "sf_express." + action.Name,
			Input:       sfExpressRequiredInput(t, action.Name),
			Credentials: credential,
		})
		if err != nil {
			t.Errorf("%s: %v", action.Name, err)
			continue
		}
		if gotService != sfExpressRoutes[action.Name].service {
			t.Errorf("%s: serviceCode = %s, want %s", action.Name, gotService, sfExpressRoutes[action.Name].service)
		}
	}
}
