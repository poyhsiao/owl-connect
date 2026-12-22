package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers"
	"app/services/providers/providertest"
)

func TestGagelistActions(t *testing.T) {
	t.Parallel()
	type testCase struct {
		name        string
		action      string
		input       map[string]any
		method      string
		path        string
		query       string
		contentType string
		body        string
		response    string
		output      string
	}
	cases := []testCase{
		{
			name:     "account status",
			action:   "gagelist.get_account_status",
			input:    map[string]any{},
			method:   http.MethodGet,
			path:     "/Account/Status",
			response: `{"success":true,"message":"ok","data":{"RequestedSite":{"Name":"Site"},"EnterpriseInfo":{"Name":"Ent"},"Roles":["admin",1]}}`,
			output:   `{"success":true,"message":"ok","siteName":"Site","enterpriseName":"Ent","roles":["admin","1"],"accountStatus":{"RequestedSite":{"Name":"Site"},"EnterpriseInfo":{"Name":"Ent"},"Roles":["admin",1]},"raw":{"success":true,"message":"ok","data":{"RequestedSite":{"Name":"Site"},"EnterpriseInfo":{"Name":"Ent"},"Roles":["admin",1]}}}`,
		},
		{
			name:        "account settings",
			action:      "gagelist.get_account_settings",
			input:       map[string]any{},
			method:      http.MethodGet,
			path:        "/Account/Settings",
			response:    `{"success":true,"message":null,"data":{"theme":"dark"}}`,
			output:      `{"success":true,"message":null,"settings":{"theme":"dark"},"raw":{"success":true,"message":null,"data":{"theme":"dark"}}}`,
			contentType: "",
		},
		{
			name:     "list manufacturers",
			action:   "gagelist.list_manufacturers",
			input:    map[string]any{},
			method:   http.MethodPost,
			path:     "/Manufacturer/List",
			response: `{"success":true,"data":[{"Id":1,"Name":"Acme","Address":"A","Phone":"P","Fax":"F","Website":"W","IsDeleted":false,"UpdatedDate":"2026-01-01"}],"total":1,"count":1}`,
			output:   `{"total":1,"count":1,"manufacturers":[{"id":1,"name":"Acme","address":"A","phone":"P","fax":"F","website":"W","isDeleted":false,"updatedDate":"2026-01-01","raw":{"Id":1,"Name":"Acme","Address":"A","Phone":"P","Fax":"F","Website":"W","IsDeleted":false,"UpdatedDate":"2026-01-01"}}],"success":true,"message":null,"raw":{"success":true,"data":[{"Id":1,"Name":"Acme","Address":"A","Phone":"P","Fax":"F","Website":"W","IsDeleted":false,"UpdatedDate":"2026-01-01"}],"total":1,"count":1}}`,
		},
		{
			name:        "create manufacturer",
			action:      "gagelist.create_manufacturer",
			input:       map[string]any{"name": " New Co ", "address": " 1 St ", "phone": "", "fax": "F", "website": "W"},
			method:      http.MethodPost,
			path:        "/Manufacturer/Create",
			contentType: "application/json; charset=utf-8",
			body:        `{"Id":0,"Name":"New Co","Address":"1 St","Fax":"F","Website":"W"}`,
			response:    `{"success":true,"data":5}`,
			output:      `{"id":5,"success":true,"message":null,"raw":{"success":true,"data":5}}`,
		},
		{
			name:        "update manufacturer",
			action:      "gagelist.update_manufacturer",
			input:       map[string]any{"id": float64(5), "name": "New Co", "address": "1 St"},
			method:      http.MethodPost,
			path:        "/Manufacturer/Update",
			contentType: "application/json; charset=utf-8",
			body:        `{"Id":5,"Name":"New Co","Address":"1 St"}`,
			response:    `{"success":true,"message":"updated","data":5}`,
			output:      `{"id":5,"success":true,"message":"updated","raw":{"success":true,"message":"updated","data":5}}`,
		},
		{
			name:     "delete manufacturer",
			action:   "gagelist.delete_manufacturer",
			input:    map[string]any{"id": float64(5)},
			method:   http.MethodPost,
			path:     "/Manufacturer/Delete/5",
			response: `{"success":true,"data":5}`,
			output:   `{"id":5,"success":true,"message":null,"raw":{"success":true,"data":5}}`,
		},
		{
			name:     "list gage records",
			action:   "gagelist.list_gage_records",
			input:    map[string]any{"start": float64(10), "recordNumber": float64(5)},
			method:   http.MethodPost,
			path:     "/Gage/List",
			query:    "record_number=5&start=10",
			response: `{"success":true,"message":"ok","data":[{"Id":7,"SerialNumber":"S","ControlNumber":"C","Status":"ok","Manufacturer":"M","Model":"X","CalibrationDueDate":"2026-02-02"}],"total":1,"count":1}`,
			output:   `{"total":1,"count":1,"gageRecords":[{"id":7,"serialNumber":"S","controlNumber":"C","status":"ok","manufacturer":"M","model":"X","calibrationDueDate":"2026-02-02","raw":{"Id":7,"SerialNumber":"S","ControlNumber":"C","Status":"ok","Manufacturer":"M","Model":"X","CalibrationDueDate":"2026-02-02"}}],"success":true,"message":"ok","raw":{"success":true,"message":"ok","data":[{"Id":7,"SerialNumber":"S","ControlNumber":"C","Status":"ok","Manufacturer":"M","Model":"X","CalibrationDueDate":"2026-02-02"}],"total":1,"count":1}}`,
		},
		{
			name:     "get gage record",
			action:   "gagelist.get_gage_record",
			input:    map[string]any{"id": float64(7)},
			method:   http.MethodGet,
			path:     "/Gage/Detail/7",
			response: `{"success":true,"data":{"Id":7,"SerialNumber":"S"}}`,
			output:   `{"gageRecord":{"id":7,"serialNumber":"S","controlNumber":null,"status":null,"manufacturer":null,"model":null,"calibrationDueDate":null,"raw":{"Id":7,"SerialNumber":"S"}},"success":true,"message":null,"raw":{"success":true,"data":{"Id":7,"SerialNumber":"S"}}}`,
		},
		{
			name:     "list calibration records",
			action:   "gagelist.list_calibration_records",
			input:    map[string]any{},
			method:   http.MethodPost,
			path:     "/Calibration/List",
			query:    "record_number=25&start=0",
			response: `{"success":true,"data":[{"Id":9,"RecordNumber":"R","EquipmentRefId":7,"SerialNumber":"S","ControlNumber":"C","CalibrationDate":"2026-01-01","NextCalibrationDue":"2026-02-01"}]}`,
			output:   `{"total":null,"count":null,"calibrationRecords":[{"id":9,"recordNumber":"R","equipmentRefId":7,"serialNumber":"S","controlNumber":"C","calibrationDate":"2026-01-01","nextCalibrationDue":"2026-02-01","raw":{"Id":9,"RecordNumber":"R","EquipmentRefId":7,"SerialNumber":"S","ControlNumber":"C","CalibrationDate":"2026-01-01","NextCalibrationDue":"2026-02-01"}}],"success":true,"message":null,"raw":{"success":true,"data":[{"Id":9,"RecordNumber":"R","EquipmentRefId":7,"SerialNumber":"S","ControlNumber":"C","CalibrationDate":"2026-01-01","NextCalibrationDue":"2026-02-01"}]}}`,
		},
		{
			name:     "get calibration record",
			action:   "gagelist.get_calibration_record",
			input:    map[string]any{"id": float64(9)},
			method:   http.MethodGet,
			path:     "/Calibration/Detail/9",
			response: `{"success":true,"data":{"Id":9,"RecordNumber":"R"}}`,
			output:   `{"calibrationRecord":{"id":9,"recordNumber":"R","equipmentRefId":null,"serialNumber":null,"controlNumber":null,"calibrationDate":null,"nextCalibrationDue":null,"raw":{"Id":9,"RecordNumber":"R"}},"success":true,"message":null,"raw":{"success":true,"data":{"Id":9,"RecordNumber":"R"}}}`,
		},
	}

	responses := map[string]string{}
	var lastMethod, lastPath, lastQuery, lastContentType, lastBody string
	var tokenForm url.Values
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/token" {
			if err := r.ParseForm(); err != nil {
				t.Errorf("token form: %v", err)
			}
			tokenForm = r.PostForm
			_, _ = io.WriteString(w, `{"access_token":"token"}`)
			return
		}
		lastMethod, lastPath, lastQuery = r.Method, strings.TrimPrefix(r.URL.Path, "/GageList/api"), r.URL.RawQuery
		lastContentType = r.Header.Get("content-type")
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		if r.Header.Get("authorization") != "Bearer token" || r.Header.Get("accept") != "application/json" || r.Header.Get("user-agent") != "owl-connect/1.0" {
			t.Errorf("headers = %v", r.Header)
		}
		_, _ = io.WriteString(w, responses[r.URL.Path[len("/GageList/api"):]])
	})
	executor := &gagelistExecutor{client: server.Client(), apiURL: server.URL + "/GageList/api", tokenURL: server.URL + "/api/token"}
	credentials := `{"clientId":"cid","clientSecret":"secret"}`

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			responses[test.path] = test.response
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Input:       test.input,
				Credentials: credentials,
			})
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if lastMethod != test.method || lastPath != test.path || lastQuery != test.query {
				t.Fatalf("request = %s %s?%s, want %s %s?%s", lastMethod, lastPath, lastQuery, test.method, test.path, test.query)
			}
			if lastContentType != test.contentType {
				t.Fatalf("content-type = %q, want %q", lastContentType, test.contentType)
			}
			if test.body == "" {
				if lastBody != "" {
					t.Fatalf("body = %q, want empty", lastBody)
				}
			} else {
				assertGagelistJSON(t, json.RawMessage(lastBody), test.body)
			}
			assertGagelistJSON(t, out, test.output)
		})
	}

	if tokenForm.Get("grant_type") != "password" || tokenForm.Get("client_id") != "cid" || tokenForm.Get("client_secret") != "secret" {
		t.Fatalf("token form = %v", tokenForm)
	}
}

func TestGagelistErrors(t *testing.T) {
	t.Parallel()
	tokenStatus := http.StatusOK
	apiStatus := http.StatusOK
	apiBody := `{"success":true,"data":{}}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/token" {
			if tokenStatus != http.StatusOK {
				w.WriteHeader(tokenStatus)
				_, _ = io.WriteString(w, `{"error":"bad client"}`)
				return
			}
			_, _ = io.WriteString(w, `{"access_token":"token"}`)
			return
		}
		w.WriteHeader(apiStatus)
		_, _ = io.WriteString(w, apiBody)
	})
	executor := &gagelistExecutor{client: server.Client(), apiURL: server.URL + "/GageList/api", tokenURL: server.URL + "/api/token"}
	credentials := `{"clientId":"cid","clientSecret":"secret"}`
	ctx := context.Background()

	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "gagelist.get_account_status", Credentials: ""})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "gagelist.get_account_status", Credentials: `{"clientId":"cid"}`})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "gagelist.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "gagelist.create_manufacturer", Input: map[string]any{}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "gagelist.update_manufacturer", Input: map[string]any{"id": float64(0), "name": "N"}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "gagelist.get_gage_record", Input: map[string]any{"id": "7"}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	apiStatus = http.StatusUnauthorized
	apiBody = `{"message":"unauthorized"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "gagelist.get_account_status", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	apiStatus = http.StatusForbidden
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "gagelist.get_account_status", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	apiStatus = http.StatusTooManyRequests
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "gagelist.get_account_status", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")
	apiStatus = http.StatusOK
	apiBody = `{"success":false,"message":"nope"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "gagelist.get_account_status", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	apiBody = `not json`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "gagelist.get_account_status", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	apiBody = `{"success":true,"data":"x"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "gagelist.get_gage_record", Input: map[string]any{"id": float64(1)}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	tokenStatus = http.StatusUnauthorized
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "gagelist.get_account_status", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	_, err = executor.QueryIdentity(ctx, credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	tokenStatus = http.StatusOK
	apiStatus = http.StatusUnauthorized
	_, err = executor.QueryIdentity(ctx, credentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestGagelistIdentityAndProxy(t *testing.T) {
	t.Parallel()
	apiBody := `{"success":true,"data":{"RequestedSite":{"Name":"Site"}}}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/token" {
			_, _ = io.WriteString(w, `{"access_token":"token"}`)
			return
		}
		_, _ = io.WriteString(w, apiBody)
	})
	executor := &gagelistExecutor{client: server.Client(), apiURL: server.URL + "/GageList/api", tokenURL: server.URL + "/api/token"}
	credentials := `{"clientId":"cid","clientSecret":"secret"}`

	identity, err := executor.QueryIdentity(context.Background(), credentials)
	if err != nil || identity != "gagelist:cid" {
		t.Fatalf("identity = %q, %v", identity, err)
	}

	proxy := &gagelistProxy{
		executor: executor,
		forward:  &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
	}
	_, err = proxy.Proxy(context.Background(), contract.ProxyRequest{Service: "gagelist", Method: http.MethodGet, Path: "no-slash", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "proxy_target_blocked")
	proxy.executor.apiURL = "http://8.8.8.8"
	_, err = proxy.Proxy(context.Background(), contract.ProxyRequest{Service: "gagelist", Method: http.MethodGet, Path: "no-slash", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = proxy.Proxy(context.Background(), contract.ProxyRequest{Service: "gagelist", Method: http.MethodGet, Path: "/anything", Credentials: ""})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func assertGagelistJSON(t *testing.T, got any, want string) {
	t.Helper()
	gotRaw, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal output: %v", err)
	}
	var gotValue, wantValue any
	if err := json.Unmarshal(gotRaw, &gotValue); err != nil {
		t.Fatalf("unmarshal output: %v", err)
	}
	if err := json.Unmarshal([]byte(want), &wantValue); err != nil {
		t.Fatalf("unmarshal expectation: %v", err)
	}
	if !reflect.DeepEqual(gotValue, wantValue) {
		t.Fatalf("output = %s, want %s", gotRaw, want)
	}
}
