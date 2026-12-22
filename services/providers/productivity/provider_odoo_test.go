package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

type odooRPC struct {
	Service string `json:"service"`
	Method  string `json:"method"`
	Args    []any  `json:"args"`
}

func odooTestServer(t *testing.T, handle func(rpc odooRPC) (any, error)) *httptest.Server {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/jsonrpc" || r.Method != http.MethodPost {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		var envelope struct {
			JSONRPC string  `json:"jsonrpc"`
			Method  string  `json:"method"`
			Params  odooRPC `json:"params"`
			ID      int     `json:"id"`
		}
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &envelope); err != nil {
			t.Errorf("body: %v", err)
		}
		response := map[string]any{"jsonrpc": "2.0", "id": envelope.ID}
		result, err := handle(envelope.Params)
		if err != nil {
			response["error"] = map[string]any{"data": map[string]any{"name": "odoo.exceptions.UserError", "message": err.Error()}}
		} else {
			response["result"] = result
		}
		_ = json.NewEncoder(w).Encode(response)
	}))
	t.Cleanup(server.Close)

	return server
}

func TestOdooNormalizesBaseURL(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		value    string
		private  bool
		want     string
		wantCode string
	}{
		{name: "https", value: "https://93.184.216.34/", want: "https://93.184.216.34"},
		{name: "path", value: "https://93.184.216.34/odoo/", want: "https://93.184.216.34/odoo"},
		{name: "http blocked", value: "http://mycompany.odoo.com", wantCode: "connection_credential_invalid"},
		{name: "http allowed", value: "http://mycompany.odoo.com", private: true, want: "http://mycompany.odoo.com"},
		{name: "query", value: "https://mycompany.odoo.com?x=1", wantCode: "connection_credential_invalid"},
		{name: "private blocked", value: "https://127.0.0.1", wantCode: "connection_credential_invalid"},
		{name: "loopback hostname blocked", value: "https://localhost", wantCode: "connection_credential_invalid"},
		{name: "private allowed", value: "https://127.0.0.1", private: true, want: "https://127.0.0.1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			executor := &odooExecutor{AllowPrivateNetwork: tt.private}
			got, err := executor.normalizeBaseURL(tt.value)
			if tt.wantCode != "" {
				providertest.AssertRuntimeCode(t, err, tt.wantCode)
				return
			}
			if err != nil {
				t.Fatalf("normalizeBaseURL() = %v", err)
			}
			if got != tt.want {
				t.Fatalf("normalized = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestOdooActions(t *testing.T) {
	t.Parallel()
	var calls []odooRPC
	results := map[string]any{
		"search":         []any{float64(1), float64(2)},
		"read":           []any{map[string]any{"id": float64(1)}},
		"search_read":    []any{map[string]any{"id": float64(1)}},
		"search_count":   float64(2),
		"fields_get":     map[string]any{"name": map[string]any{"type": "char"}},
		"create":         float64(9),
		"write":          true,
		"unlink":         true,
		"action_confirm": true,
	}
	server := odooTestServer(t, func(rpc odooRPC) (any, error) {
		if rpc.Service == "common" {
			return float64(7), nil
		}
		calls = append(calls, rpc)
		method := rpc.Method
		if method == "execute_kw" {
			method = rpc.Args[4].(string)
		}
		return results[method], nil
	})
	executor := &odooExecutor{client: server.Client(), AllowPrivateNetwork: true}
	credentials := `{"baseUrl":"` + server.URL + `","database":"db","username":"user","password":"pass"}`
	ctx := context.Background()

	run := func(action string, input map[string]any) any {
		t.Helper()
		out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: action, Input: input, Credentials: credentials})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		return out
	}

	run("odoo.search", map[string]any{"model": "res.partner", "domain": []any{[]any{"is_company", "=", true}}})
	last := calls[len(calls)-1]
	if last.Method != "execute_kw" || last.Args[4] != "search" {
		t.Fatalf("call = %#v", last)
	}
	kwargs := last.Args[6].(map[string]any)
	if kwargs["limit"] != float64(100) {
		t.Fatalf("kwargs = %#v", kwargs)
	}

	out := run("odoo.search_read", map[string]any{"model": "res.partner", "domain": []any{}, "limit": float64(5), "offset": float64(2), "order": "name asc"})
	if _, ok := out.(map[string]any)["records"].([]any); !ok {
		t.Fatalf("out = %#v", out)
	}
	kwargs = calls[len(calls)-1].Args[6].(map[string]any)
	if kwargs["limit"] != float64(5) || kwargs["offset"] != float64(2) || kwargs["order"] != "name asc" {
		t.Fatalf("kwargs = %#v", kwargs)
	}

	run("odoo.read", map[string]any{"model": "res.partner", "ids": []any{float64(1), float64(2)}, "fields": []any{"name"}})
	run("odoo.search_count", map[string]any{"model": "res.partner", "domain": []any{}})
	run("odoo.fields_get", map[string]any{"model": "res.partner", "attributes": []any{"string"}})
	run("odoo.create", map[string]any{"model": "res.partner", "values": map[string]any{"name": "Acme"}})
	run("odoo.write", map[string]any{"model": "res.partner", "ids": []any{float64(1)}, "values": map[string]any{"name": "Acme"}})
	run("odoo.unlink", map[string]any{"model": "res.partner", "ids": []any{float64(1)}})
	run("odoo.execute_kw", map[string]any{"model": "sale.order", "method": "action_confirm", "args": []any{[]any{float64(1)}}})
	if calls[len(calls)-1].Args[4] != "action_confirm" {
		t.Fatalf("call = %#v", calls[len(calls)-1])
	}

	_, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "odoo.read",
		Input:       map[string]any{"model": "res.partner", "ids": []any{}},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestOdooIdentityAndErrors(t *testing.T) {
	t.Parallel()
	authenticate := func(rpc odooRPC) (any, error) {
		if rpc.Service == "common" {
			return float64(7), nil
		}
		return nil, nil
	}
	server := odooTestServer(t, authenticate)
	executor := &odooExecutor{client: server.Client(), AllowPrivateNetwork: true}
	credentials := `{"baseUrl":"` + server.URL + `","database":"db","username":"user","password":"pass"}`

	identity, err := executor.QueryIdentity(context.Background(), credentials)
	if err != nil {
		t.Fatalf("identity: %v", err)
	}
	if want := server.URL + "/jsonrpc:db:7"; identity != want {
		t.Fatalf("identity = %q, want %q", identity, want)
	}

	badAuth := odooTestServer(t, func(odooRPC) (any, error) { return false, nil })
	badExecutor := &odooExecutor{client: badAuth.Client(), AllowPrivateNetwork: true}
	badCredentials := `{"baseUrl":"` + badAuth.URL + `","database":"db","username":"user","password":"bad"}`
	_, err = badExecutor.QueryIdentity(context.Background(), badCredentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	errorServer := odooTestServer(t, func(rpc odooRPC) (any, error) {
		if rpc.Service == "common" {
			return float64(7), nil
		}
		return nil, errOdooUserError
	})
	errorExecutor := &odooExecutor{client: errorServer.Client(), AllowPrivateNetwork: true}
	errorCredentials := `{"baseUrl":"` + errorServer.URL + `","database":"db","username":"user","password":"pass"}`
	_, err = errorExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "odoo.unlink",
		Input:       map[string]any{"model": "res.partner", "ids": []any{float64(1)}},
		Credentials: errorCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

var errOdooUserError = &odooTestError{message: "invalid record"}

type odooTestError struct{ message string }

func (e *odooTestError) Error() string { return e.message }
