package services

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
)

const api2pdfTestCredentials = `{"apiKey":"secret"}`

func newAPI2PDFTestExecutor(t *testing.T, handler http.HandlerFunc) *API2PDFExecutor {
	t.Helper()

	server := newProviderTestServer(t, handler)
	return &API2PDFExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestAPI2PDFMarkdownToPDF(t *testing.T) {
	t.Parallel()

	var request map[string]any
	executor := newAPI2PDFTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/chrome/pdf/markdown" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		for name, want := range map[string]string{
			"Authorization": "secret",
			"Accept":        "application/json",
			"Content-Type":  "application/json",
			"User-Agent":    providerUserAgent,
		} {
			if got := r.Header.Get(name); got != want {
				t.Errorf("%s = %q, want %q", name, got, want)
			}
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &request)

		_, _ = io.WriteString(w, `{"data":{"pdf":"https://tmp.api2pdf.test/a.pdf","success":true,"responseId":"resp_1","cost":0.02,"mbIn":1.5,"mbOut":2.5,"seconds":3.5}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "api2pdf.markdown_to_pdf",
		Credentials: api2pdfTestCredentials,
		Input: map[string]any{
			"markdown": "  # Title  ",
			"fileName": "report.pdf",
			"inline":   false,
			"options":  map[string]any{"printBackground": true},
		},
	})
	if err != nil {
		t.Fatalf("markdown_to_pdf: %v", err)
	}

	if request["markdown"] != "# Title" || request["fileName"] != "report.pdf" {
		t.Fatalf("request = %#v", request)
	}
	if inline, ok := request["inline"].(bool); !ok || inline {
		t.Fatalf("inline = %#v, want false", request["inline"])
	}
	if options, ok := request["options"].(map[string]any); !ok || options["printBackground"] != true {
		t.Fatalf("options = %#v", request["options"])
	}

	record := out.(map[string]any)
	for key, want := range map[string]any{
		"pdfUrl":     "https://tmp.api2pdf.test/a.pdf",
		"success":    true,
		"responseId": "resp_1",
		"cost":       0.02,
		"mbIn":       1.5,
		"mbOut":      2.5,
		"seconds":    3.5,
		"error":      nil,
	} {
		if record[key] != want {
			t.Errorf("%s = %#v, want %#v", key, record[key], want)
		}
	}
	if len(record) != 8 {
		t.Fatalf("output = %#v, want exactly the normalized fields", record)
	}
}

func TestAPI2PDFMarkdownToPDFOmitsAbsentOptions(t *testing.T) {
	t.Parallel()

	var request map[string]any
	executor := newAPI2PDFTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &request)
		_, _ = io.WriteString(w, `{"pdf":"https://tmp.api2pdf.test/a.pdf"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "api2pdf.markdown_to_pdf",
		Credentials: api2pdfTestCredentials,
		Input:       map[string]any{"markdown": "hello"},
	})
	if err != nil {
		t.Fatalf("markdown_to_pdf: %v", err)
	}

	for _, key := range []string{"fileName", "inline", "options"} {
		if _, ok := request[key]; ok {
			t.Errorf("request contains %s = %#v, want it omitted", key, request[key])
		}
	}
}

func TestAPI2PDFOutputNormalization(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		payload string
		want    map[string]any
	}{
		{
			name:    "top-level alternate keys",
			payload: `{"Pdf":"https://tmp.api2pdf.test/b.pdf","ResponseId":"resp_2","Cost":1,"MbIn":2,"MbOut":3,"Seconds":4,"Successful":true}`,
			want: map[string]any{
				"pdfUrl":     "https://tmp.api2pdf.test/b.pdf",
				"success":    true,
				"responseId": "resp_2",
				"cost":       float64(1),
				"mbIn":       float64(2),
				"mbOut":      float64(3),
				"seconds":    float64(4),
				"error":      nil,
			},
		},
		{
			name:    "fileUrl with explicit success false keeps error",
			payload: `{"fileUrl":"https://tmp.api2pdf.test/c.pdf","success":false,"error":"conversion rejected"}`,
			want:    nil,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newAPI2PDFTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, test.payload)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "api2pdf.markdown_to_pdf",
				Credentials: api2pdfTestCredentials,
				Input:       map[string]any{"markdown": "hello"},
			})
			if test.want == nil {
				requireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
				return
			}
			if err != nil {
				t.Fatalf("markdown_to_pdf: %v", err)
			}
			record := out.(map[string]any)
			for key, want := range test.want {
				if record[key] != want {
					t.Errorf("%s = %#v, want %#v", key, record[key], want)
				}
			}
		})
	}
}

func TestAPI2PDFInvalidResponses(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		payload string
	}{
		{name: "non-object JSON", payload: `["not","an","object"]`},
		{name: "missing pdf url", payload: `{"success":true}`},
		{name: "failed conversion without pdf", payload: `{"success":false,"message":"markdown rejected"}`},
		{name: "explicit failure", payload: `{"success":false,"pdf":"https://tmp.api2pdf.test/d.pdf"}`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newAPI2PDFTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, test.payload)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "api2pdf.markdown_to_pdf",
				Credentials: api2pdfTestCredentials,
				Input:       map[string]any{"markdown": "hello"},
			})
			requireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestAPI2PDFInputValidation(t *testing.T) {
	t.Parallel()

	executor := newAPI2PDFTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("validation failures must not reach the upstream")
	})

	for _, input := range []map[string]any{
		{},
		{"markdown": "   "},
		{"markdown": 42},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "api2pdf.markdown_to_pdf",
			Credentials: api2pdfTestCredentials,
			Input:       input,
		})
		requireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "api2pdf.unknown",
		Credentials: api2pdfTestCredentials,
		Input:       map[string]any{"markdown": "hello"},
	})
	requireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}

func TestAPI2PDFUpstreamErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status      int
		wantCode    string
		wantStatus  int
		wantMessage string
	}{
		{status: http.StatusBadRequest, wantCode: "provider_error", wantStatus: http.StatusBadRequest, wantMessage: "bad markdown"},
		{status: http.StatusNotFound, wantCode: "provider_error", wantStatus: http.StatusBadRequest, wantMessage: "bad markdown"},
		{status: http.StatusUnprocessableEntity, wantCode: "provider_error", wantStatus: http.StatusBadRequest, wantMessage: "bad markdown"},
		{status: http.StatusUnauthorized, wantCode: "provider_error", wantStatus: http.StatusBadGateway, wantMessage: "bad key"},
		{status: http.StatusForbidden, wantCode: "provider_error", wantStatus: http.StatusBadGateway, wantMessage: "bad key"},
		{status: http.StatusTooManyRequests, wantCode: "rate_limited", wantStatus: http.StatusTooManyRequests, wantMessage: "slow down"},
		{status: http.StatusInternalServerError, wantCode: "provider_error", wantStatus: http.StatusBadGateway, wantMessage: "upstream exploded"},
		{status: http.StatusBadGateway, wantCode: "provider_error", wantStatus: http.StatusBadGateway, wantMessage: "upstream exploded"},
	}

	for _, test := range tests {
		t.Run(http.StatusText(test.status), func(t *testing.T) {
			t.Parallel()

			executor := newAPI2PDFTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, `{"data":{"message":"`+test.wantMessage+`"}}`)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "api2pdf.markdown_to_pdf",
				Credentials: api2pdfTestCredentials,
				Input:       map[string]any{"markdown": "hello"},
			})
			requireRuntimeStatus(t, err, test.wantCode, test.wantStatus)

			var runtimeError *contract.RuntimeError
			if errors.As(err, &runtimeError) && runtimeError.Message != test.wantMessage {
				t.Errorf("message = %q, want %q", runtimeError.Message, test.wantMessage)
			}
		})
	}
}

func TestAPI2PDFCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newAPI2PDFTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("credential failures must not reach the upstream")
	})

	for _, credentials := range []string{"", "   ", "not json", `{"baseUrl":"https://example.test"}`, `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "api2pdf.markdown_to_pdf",
			Credentials: credentials,
			Input:       map[string]any{"markdown": "hello"},
		})
		requireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func requireRuntimeStatus(t *testing.T, err error, code string, status int) {
	t.Helper()

	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) {
		t.Fatalf("error = %v, want a contract.RuntimeError", err)
	}
	if runtimeError.Code != code || runtimeError.Status != status {
		t.Fatalf("error = %s/%d, want %s/%d (%s)", runtimeError.Code, runtimeError.Status, code, status, runtimeError.Message)
	}
}
