package finance

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

func newRakurakuSeisanTestExecutor(t *testing.T, handler http.HandlerFunc) (*rakurakuSeisanExecutor, string) {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	client := server.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	upload := func(_ context.Context, _ *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
		return &models.FileRecord{Filename: filename, Mime: &mimeType, Size: int64(len(body))}, nil
	}
	executor := NewRakurakuSeisanExecutor(upload)
	executor.client = client

	return executor, fmt.Sprintf(`{"apiKey":"rakuraku-secret","baseUrl":%q}`, server.URL+"/companya/")
}

func TestRakurakuSeisanActions(t *testing.T) {
	t.Parallel()
	ctx := contract.WithNetworkPolicy(context.Background(), contract.NetworkPolicy{AllowPrivateNetwork: true})

	var csvCalled bool
	executor, credentials := newRakurakuSeisanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-RS-apitoken") != "rakuraku-secret" {
			t.Errorf("missing api token on %s", r.URL.Path)
		}
		switch r.URL.Path {
		case "/companya/api/v1/fileGenerate/12/result":
			w.Header().Set("content-disposition", `attachment; filename="journal.dat"`)
			w.Header().Set("content-type", "application/octet-stream")
			_, _ = w.Write([]byte("JOURNAL-DATA"))
		case "/companya/api/v1/csvimport":
			csvCalled = true
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("multipart parse: %v", err)
			}
			if r.FormValue("json") == "" || r.MultipartForm.File["uploadFile"] == nil {
				t.Errorf("csvimport missing fields: %v", r.MultipartForm)
			}
			w.Header().Set("content-type", "application/json")
			_, _ = w.Write([]byte(`{"processId":"proc-1"}`))
		case "/companya/api/v1/csvimportprocess/proc-1":
			w.Header().Set("content-type", "application/json")
			_, _ = w.Write([]byte(`{"processStatus":"completed","items":{"successCount":"3","failureCount":1}}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "rakuraku_seisan.download_journal_file", Credentials: credentials, Input: map[string]any{"fileGenerateId": "12"},
	})
	if err != nil {
		t.Fatalf("download_journal_file: %v", err)
	}
	file, _ := out.(map[string]any)["file"].(*models.FileRecord)
	if file == nil || file.Filename != "journal.dat" {
		t.Fatalf("download_journal_file: %#v", out)
	}

	fileServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("id,name\n1,Test\n"))
	}))
	t.Cleanup(fileServer.Close)
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "rakuraku_seisan.import_master_csv", Credentials: credentials,
		Input: map[string]any{"fileUrl": fileServer.URL, "masterId": 18, "duplicateKey": 1},
	})
	if err != nil {
		t.Fatalf("import_master_csv: %v", err)
	}
	if out.(map[string]any)["processId"] != "proc-1" || !csvCalled {
		t.Fatalf("import_master_csv: %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "rakuraku_seisan.get_import_status", Credentials: credentials, Input: map[string]any{"processId": "proc-1"},
	})
	if err != nil {
		t.Fatalf("get_import_status: %v", err)
	}
	record := out.(map[string]any)
	if record["processStatus"] != "completed" || record["successCount"] != 3 || record["failureCount"] != 1 {
		t.Fatalf("get_import_status: %#v", record)
	}
}

func TestRakurakuSeisanValidationAndErrors(t *testing.T) {
	t.Parallel()
	ctx := contract.WithNetworkPolicy(context.Background(), contract.NetworkPolicy{AllowPrivateNetwork: true})

	executor, credentials := newRakurakuSeisanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"status":"error","errors":{"code":"1","msg":"invalid rakuraku-secret"}}`))
	})

	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "rakuraku_seisan.get_import_status", Credentials: `{}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "rakuraku_seisan.get_import_status", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "rakuraku_seisan.import_master_csv", Credentials: credentials,
		Input: map[string]any{"fileUrl": "https://example.com/a.csv", "masterId": 18},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "rakuraku_seisan.get_import_status", Credentials: credentials, Input: map[string]any{"processId": "proc-1"},
	})
	if err == nil || strings.Contains(err.Error(), "rakuraku-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "rakuraku_seisan.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
