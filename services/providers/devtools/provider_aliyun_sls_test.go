package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const aliyunSLSCredentials = `{"accessKeyId":"LTAI_SLS","accessKeySecret":"sls-secret-value","endpoint":"cn-hangzhou.log.aliyuncs.com"}`

func newAliyunSLSTestExecutor(t *testing.T, handler http.HandlerFunc) *aliyunSLSExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAliyunSLSExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestAliyunSLSActions(t *testing.T) {
	t.Parallel()
	executor := newAliyunSLSTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("authorization"), "LOG LTAI_SLS:") {
			t.Errorf("authorization = %q", r.Header.Get("authorization"))
		}
		switch r.URL.Path {
		case "/":
			_, _ = w.Write([]byte(`{"projects":[{"projectName":"proj-a","region":"cn-hangzhou","status":"Normal"}],"count":1,"total":1}`))
		case "/proj-a/logstores":
			_, _ = w.Write([]byte(`{"logstores":["app","nginx"],"count":2,"total":2}`))
		default:
			if r.URL.Query().Get("type") == "histogram" {
				w.Header().Set("x-log-progress", "Complete")
				_, _ = w.Write([]byte(`{"histograms":[{"from":1,"to":2,"count":3,"progress":"Complete"}]}`))
				return
			}
			w.Header().Set("x-log-progress", "Complete")
			_, _ = w.Write([]byte(`{"progress":"Complete","logs":[{"__time__":1,"message":"hello"}]}`))
		}
	})
	ctx := context.Background()
	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "aliyun_sls.list_projects", Credentials: aliyunSLSCredentials, Input: map[string]any{},
	})
	if err != nil {
		t.Fatalf("list_projects: %v", err)
	}
	if len(out.(map[string]any)["projects"].([]any)) != 1 {
		t.Fatalf("list_projects = %#v", out)
	}
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "aliyun_sls.list_projects_across_regions", Credentials: aliyunSLSCredentials,
		Input: map[string]any{"endpoints": []any{"cn-hangzhou.log.aliyuncs.com"}},
	})
	if err != nil || out.(map[string]any)["total"].(int) != 1 {
		t.Fatalf("list_projects_across_regions = %#v, %v", out, err)
	}
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "aliyun_sls.list_logstores", Credentials: aliyunSLSCredentials,
		Input: map[string]any{"project": "proj-a"},
	})
	if err != nil || out.(map[string]any)["count"].(int) != 2 {
		t.Fatalf("list_logstores = %#v, %v", out, err)
	}
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "aliyun_sls.query_logs", Credentials: aliyunSLSCredentials,
		Input: map[string]any{"project": "proj-a", "logstore": "app", "from": 1.0, "to": 10.0},
	})
	if err != nil || out.(map[string]any)["count"].(int) != 1 {
		t.Fatalf("query_logs = %#v, %v", out, err)
	}
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "aliyun_sls.get_histograms", Credentials: aliyunSLSCredentials,
		Input: map[string]any{"project": "proj-a", "logstore": "app", "from": 1.0, "to": 10.0},
	})
	if err != nil || out.(map[string]any)["count"].(int) != 3 {
		t.Fatalf("get_histograms = %#v, %v", out, err)
	}
}

func TestAliyunSLSErrors(t *testing.T) {
	t.Parallel()
	executor := newAliyunSLSTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"sls-secret-value rejected"}`))
	})
	ctx := context.Background()
	_, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "aliyun_sls.list_projects", Credentials: aliyunSLSCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "sls-secret-value") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "aliyun_sls.list_projects"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "aliyun_sls.query_logs", Credentials: aliyunSLSCredentials, Input: map[string]any{"project": "p"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "aliyun_sls.unknown", Credentials: aliyunSLSCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
