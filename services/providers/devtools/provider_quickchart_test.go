package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestQuickChartShortURLUsesChartCreate(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	body := `{"success":true,"url":"https://quickchart.io/chart/abc"}`
	var request map[string]any
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chart/create" || r.Method != http.MethodPost {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &request)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := QuickChartExecutor{Client: server.Client(), BaseURL: server.URL}

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "quickchart.create_chart_short_url",
		Input:    map[string]any{"chart": map[string]any{"type": "bar"}, "width": float64(300), "key": "secret"},
	})
	if err != nil {
		t.Fatalf("short url: %v", err)
	}
	if record := out.(map[string]any); record["success"] != true || record["url"] != "https://quickchart.io/chart/abc" {
		t.Fatalf("out = %#v", out)
	}
	if request["width"] != 300.0 || request["key"] != "secret" {
		t.Fatalf("request = %#v", request)
	}

	status, body = http.StatusUnprocessableEntity, `{"message":"chart is invalid"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "quickchart.create_chart_short_url",
		Input:    map[string]any{"chart": map[string]any{"type": "bar"}},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}
