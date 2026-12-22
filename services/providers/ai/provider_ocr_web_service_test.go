package ai

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"reflect"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const ocrWebServiceTestCredentials = `{"username":"user","licenseCode":"license"}`

func ocrWebServiceTestAuthorization() string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte("user:license"))
}

func TestOcrWebServiceAccountInformation(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/restservices/getAccountInformation" || r.URL.RawQuery != "" {
			t.Errorf("request = %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
		}
		if got := r.Header.Get("authorization"); got != ocrWebServiceTestAuthorization() {
			t.Errorf("authorization = %q", got)
		}
		_, _ = io.WriteString(w, `{"AvailablePages":42,"MaxPages":100,"LastProcessingTime":" 2026-01-02 ","SubcriptionPlan":" Basic ","ExpirationDate":""}`)
	})
	executor := &ocrWebServiceExecutor{client: server.Client(), baseURL: server.URL + "/restservices", AllowPrivateNetwork: true}

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ocr_web_service.get_account_information",
		Input:       map[string]any{},
		Credentials: ocrWebServiceTestCredentials,
	})
	if err != nil {
		t.Fatalf("get account information: %v", err)
	}
	want := map[string]any{
		"availablePages":     42,
		"maxPages":           100,
		"lastProcessingTime": "2026-01-02",
		"subscriptionPlan":   "Basic",
		"expirationDate":     nil,
	}
	if !reflect.DeepEqual(out, want) {
		t.Fatalf("out = %#v, want %#v", out, want)
	}
}

func TestOcrWebServiceAccountInformationOmitsOptionalFields(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"SubscriptionPlan":"Pro","LastProcessingTime":null,"ExpirationDate":"2027-01-01"}`)
	})
	executor := &ocrWebServiceExecutor{client: server.Client(), baseURL: server.URL + "/restservices", AllowPrivateNetwork: true}

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ocr_web_service.get_account_information",
		Input:       map[string]any{},
		Credentials: ocrWebServiceTestCredentials,
	})
	if err != nil {
		t.Fatalf("get account information: %v", err)
	}
	want := map[string]any{
		"lastProcessingTime": nil,
		"subscriptionPlan":   "Pro",
		"expirationDate":     "2027-01-01",
	}
	if !reflect.DeepEqual(out, want) {
		t.Fatalf("out = %#v, want %#v", out, want)
	}
}

func TestOcrWebServiceProcessDocumentFromURL(t *testing.T) {
	t.Parallel()
	file := []byte("fake image bytes")
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/file" {
			_, _ = w.Write(file)
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/restservices/processDocument" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("authorization"); got != ocrWebServiceTestAuthorization() {
			t.Errorf("authorization = %q", got)
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != string(file) {
			t.Errorf("body = %q", body)
		}
		query := r.URL.Query()
		want := map[string]string{
			"description":  "task",
			"gettext":      "true",
			"getwords":     "false",
			"language":     "english,german",
			"newline":      "1",
			"outputformat": "pdf,txt",
			"pagerange":    "1,3",
			"tobw":         "true",
			"zone":         "0:10:20:30,5:6:7:8",
		}
		if len(query) != len(want) {
			t.Errorf("query = %v", query)
		}
		for name, value := range want {
			if got := query.Get(name); got != value {
				t.Errorf("query %s = %q, want %q", name, got, value)
			}
		}
		_, _ = io.WriteString(w, `{"OCRText":[["Hello","World"],"Solo",[null]],"AvailablePages":5,"ProcessedPages":2,"OutputFileUrl":"https://out.test/file","TaskDescription":"desc"}`)
	})
	executor := &ocrWebServiceExecutor{client: server.Client(), baseURL: server.URL + "/restservices", AllowPrivateNetwork: true}

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ocr_web_service.process_document_from_url",
		Input: map[string]any{
			"fileUrl":         server.URL + "/file",
			"languages":       []any{" english ", "german"},
			"pageRange":       " 1,3 ",
			"toBlackAndWhite": true,
			"zones": []any{
				map[string]any{"top": float64(0), "left": "10", "height": float64(20), "width": float64(30)},
				map[string]any{"top": float64(5), "left": float64(6), "height": float64(7), "width": float64(8)},
			},
			"outputFormats": []any{"pdf", "txt"},
			"returnText":    true,
			"returnWords":   false,
			"newline":       true,
			"description":   " task ",
		},
		Credentials: ocrWebServiceTestCredentials,
	})
	if err != nil {
		t.Fatalf("process document: %v", err)
	}
	want := map[string]any{
		"text":            "Hello\nWorld\nSolo\n",
		"ocrText":         [][]string{{"Hello", "World"}, {"Solo"}, {""}},
		"availablePages":  5,
		"processedPages":  2,
		"outputFileUrl":   "https://out.test/file",
		"taskDescription": "desc",
	}
	if !reflect.DeepEqual(out, want) {
		t.Fatalf("out = %#v, want %#v", out, want)
	}
}

func TestOcrWebServiceProcessDocumentValidation(t *testing.T) {
	t.Parallel()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/file":
			_, _ = io.WriteString(w, "file")
		case "/restservices/processDocument":
			_, _ = io.WriteString(w, `{}`)
		default:
			http.NotFound(w, r)
		}
	})
	executor := &ocrWebServiceExecutor{client: server.Client(), baseURL: server.URL + "/restservices", AllowPrivateNetwork: true}
	fileURL := server.URL + "/file"

	cases := []map[string]any{
		{"fileUrl": fileURL},
		{"fileUrl": fileURL, "returnText": false},
		{"fileUrl": fileURL, "outputFormats": []any{"pdf"}, "languages": []any{""}},
		{"fileUrl": fileURL, "outputFormats": []any{"pdf"}, "zones": []any{"bad"}},
		{"fileUrl": fileURL, "outputFormats": []any{"pdf"}, "zones": []any{map[string]any{"top": "x", "left": float64(1), "height": float64(1), "width": float64(1)}}},
	}
	for index, input := range cases {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "ocr_web_service.process_document_from_url",
			Input:       input,
			Credentials: ocrWebServiceTestCredentials,
		})
		if err == nil {
			t.Fatalf("case %d %#v: expected an error", index, input)
		}
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ocr_web_service.process_document_from_url",
		Input:       map[string]any{"fileUrl": server.URL + "/missing", "returnText": true},
		Credentials: ocrWebServiceTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestOcrWebServiceCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := &ocrWebServiceExecutor{client: http.DefaultClient, baseURL: "https://example.test/restservices", AllowPrivateNetwork: true}

	for _, credential := range []string{"", `{}`, `{"username":"user"}`, `{"licenseCode":"license"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "ocr_web_service.get_account_information",
			Credentials: credential,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestOcrWebServiceErrorMapping(t *testing.T) {
	t.Parallel()
	status := http.StatusUnauthorized
	body := `{"ErrorMessage":"license rejected"}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
	executor := &ocrWebServiceExecutor{client: server.Client(), baseURL: server.URL + "/restservices", AllowPrivateNetwork: true}
	request := contract.ExecuteRequest{
		ActionID:    "ocr_web_service.get_account_information",
		Credentials: ocrWebServiceTestCredentials,
	}

	_, err := executor.Execute(context.Background(), request)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status = http.StatusTooManyRequests
	_, err = executor.Execute(context.Background(), request)
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status = http.StatusBadRequest
	_, err = executor.Execute(context.Background(), request)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	status = http.StatusOK
	body = `{"ErrorMessage":"embedded failure"}`
	_, err = executor.Execute(context.Background(), request)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	body = `not json`
	_, err = executor.Execute(context.Background(), request)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestOcrWebServiceQueryIdentity(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/restservices/getAccountInformation" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"ErrorMessage":"bad license"}`)
			return
		}
		_, _ = io.WriteString(w, `{"AvailablePages":1}`)
	})
	executor := &ocrWebServiceExecutor{client: server.Client(), baseURL: server.URL + "/restservices", AllowPrivateNetwork: true}

	identity, err := executor.QueryIdentity(context.Background(), ocrWebServiceTestCredentials)
	if err != nil {
		t.Fatalf("query identity: %v", err)
	}
	if identity != "ocr_web_service:user" {
		t.Fatalf("identity = %q", identity)
	}

	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(context.Background(), ocrWebServiceTestCredentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestOcrWebServiceProxyValidatesCredential(t *testing.T) {
	t.Parallel()
	proxy := NewOcrWebServiceProxy()

	_, err := proxy.Proxy(context.Background(), contract.ProxyRequest{Service: "ocr_web_service", Method: http.MethodGet, Path: "/account", Credentials: `{"username":"user"}`})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
