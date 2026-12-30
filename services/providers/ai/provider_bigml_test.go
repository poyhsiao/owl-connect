package ai

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
)

const bigmlTestCredentials = `{"apiKey":"test-key","username":"alice"}`

func newBigmlTestExecutor(t *testing.T, handler http.HandlerFunc) *bigmlExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBigmlExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestBigmlListQueryNormalizesProject(t *testing.T) {
	t.Parallel()

	for _, project := range []string{"abc", "project/abc"} {
		query, err := bigmlListQuery(map[string]any{"project": project})
		if err != nil {
			t.Fatalf("bigmlListQuery(%q): %v", project, err)
		}
		if got := query.Get("project"); got != "project/abc" {
			t.Fatalf("project for %q = %q", project, got)
		}
	}
}

func TestBigmlActions(t *testing.T) {
	t.Parallel()

	var gotQuery url.Values
	var gotMethod, gotPath string
	var gotBody map[string]any
	executor := newBigmlTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery, gotMethod, gotPath = r.URL.Query(), r.Method, r.URL.Path
		switch r.URL.Path {
		case "/model":
			_, _ = io.WriteString(w, `{"objects":[{"resource":"model/m1","name":"Churn","created":"2024-01-01","updated":"2024-01-02","project":"project/p1","status":{"code":5,"message":"done","progress":1}}],"meta":{"total_count":1,"limit":10,"offset":0,"next":"abc"}}`)
		case "/model/m1":
			_, _ = io.WriteString(w, `{"resource":"model/m1","name":"Churn","status":{"code":5},"objective_field":"000001","objective_field_name":"churn","input_fields":["000000","000002"],"fields":{"000000":{"name":"age"}},"fields_meta":{"count":2,"limit":10,"offset":0,"total":3}}`)
		case "/prediction":
			if r.Method == http.MethodPost {
				_ = json.NewDecoder(r.Body).Decode(&gotBody)
				_, _ = io.WriteString(w, `{"resource":"prediction/p1","name":"pred","status":{"code":5},"input_data":{"age":30},"output":"yes","prediction":{"churn":"yes"},"confidence":0.9,"objective_field_name":"churn"}`)
				return
			}
			_, _ = io.WriteString(w, `{"objects":[{"resource":"prediction/p1","status":{"code":4,"message":"running","progress":0.5},"output":1}],"meta":{"total_count":1,"limit":5,"offset":0}}`)
		case "/prediction/p1":
			if r.Method == http.MethodDelete {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			_, _ = io.WriteString(w, `{"resource":"prediction/p1","status":{"code":5},"output":1,"confidence":0.4}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"message":"missing"}}`)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bigml.list_models", Credentials: bigmlTestCredentials, Input: map[string]any{"limit": float64(10), "nameContains": " churn "}})
	if err != nil {
		t.Fatalf("list_models: %v", err)
	}
	if gotPath != "/model" || gotMethod != http.MethodGet {
		t.Fatalf("request = %s %s", gotMethod, gotPath)
	}
	if gotQuery.Get("api_key") != "test-key" || gotQuery.Get("username") != "alice" || gotQuery.Get("limit") != "10" || gotQuery.Get("name__icontains") != "churn" {
		t.Fatalf("query = %v", gotQuery)
	}
	models := out.(map[string]any)["models"].([]any)
	if models[0].(map[string]any)["state"] != "finished" || models[0].(map[string]any)["project"] != "project/p1" {
		t.Fatalf("models = %#v", models)
	}
	pagination := out.(map[string]any)["pagination"].(map[string]any)
	if pagination["nextOffset"] != 10 || pagination["previousOffset"] != nil {
		t.Fatalf("pagination = %#v", pagination)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bigml.get_model", Credentials: bigmlTestCredentials, Input: map[string]any{"modelId": "m1", "fieldLimit": float64(10)}})
	if err != nil {
		t.Fatalf("get_model: %v", err)
	}
	model := out.(map[string]any)["model"].(map[string]any)
	if model["objectiveField"] != "000001" || len(model["inputFields"].([]string)) != 2 {
		t.Fatalf("model = %#v", model)
	}
	if model["fieldPagination"].(map[string]any)["total"] != 3 {
		t.Fatalf("field pagination = %#v", model["fieldPagination"])
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bigml.create_prediction", Credentials: bigmlTestCredentials, Input: map[string]any{
		"modelId":         "model/m1",
		"inputData":       map[string]any{"age": float64(30)},
		"name":            " pred ",
		"project":         "p1",
		"tags":            []any{"a", " b "},
		"missingStrategy": float64(1),
		"explain":         true,
	}})
	if err != nil {
		t.Fatalf("create_prediction: %v", err)
	}
	if gotBody["model"] != "model/m1" || gotBody["project"] != "project/p1" || gotBody["missing_strategy"] != float64(1) || gotBody["explain"] != true {
		t.Fatalf("body = %#v", gotBody)
	}
	if tags := gotBody["tags"].([]any); len(tags) != 2 || tags[1] != "b" {
		t.Fatalf("tags = %#v", gotBody["tags"])
	}
	prediction := out.(map[string]any)["prediction"].(map[string]any)
	if prediction["output"] != "yes" || prediction["confidence"] != 0.9 || prediction["state"] != "finished" {
		t.Fatalf("prediction = %#v", prediction)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bigml.get_prediction", Credentials: bigmlTestCredentials, Input: map[string]any{"predictionId": "prediction/p1"}})
	if err != nil {
		t.Fatalf("get_prediction: %v", err)
	}
	if out.(map[string]any)["prediction"].(map[string]any)["output"] != float64(1) {
		t.Fatalf("prediction = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bigml.list_predictions", Credentials: bigmlTestCredentials})
	if err != nil {
		t.Fatalf("list_predictions: %v", err)
	}
	predictions := out.(map[string]any)["predictions"].([]any)
	if predictions[0].(map[string]any)["state"] != "summarized" {
		t.Fatalf("predictions = %#v", predictions)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bigml.delete_prediction", Credentials: bigmlTestCredentials, Input: map[string]any{"predictionId": "p1"}})
	if err != nil {
		t.Fatalf("delete_prediction: %v", err)
	}
	if out.(map[string]any)["deleted"] != true || out.(map[string]any)["resource"] != "prediction/p1" {
		t.Fatalf("delete = %#v", out)
	}
}

func TestBigmlCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := NewBigmlExecutor()
	for _, test := range []struct {
		name        string
		credentials string
	}{
		{"missing", ""},
		{"invalid json", "nope"},
		{"missing key", `{"username":"alice"}`},
		{"missing username", `{"apiKey":"key"}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bigml.list_models", Credentials: test.credentials})
			providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
		})
	}
}

func TestBigmlInputErrors(t *testing.T) {
	t.Parallel()

	executor := newBigmlTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing model id", "bigml.get_model", nil},
		{"wrong resource kind", "bigml.get_prediction", map[string]any{"predictionId": "model/m1"}},
		{"unsafe id", "bigml.get_prediction", map[string]any{"predictionId": "a/b/c"}},
		{"missing input data", "bigml.create_prediction", map[string]any{"modelId": "m1", "inputData": "nope"}},
		{"tags not array", "bigml.create_prediction", map[string]any{"modelId": "m1", "inputData": map[string]any{}, "tags": "a"}},
		{"limit not integer", "bigml.list_models", map[string]any{"limit": 1.5}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: test.action, Credentials: bigmlTestCredentials, Input: test.input})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestBigmlUpstreamError(t *testing.T) {
	t.Parallel()

	executor := newBigmlTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":{"message":"boom for test-key"}}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bigml.list_models", Credentials: bigmlTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if runtimeError, ok := err.(*contract.RuntimeError); !ok || runtimeError.Message != "boom for [REDACTED]" {
		t.Fatalf("error = %#v", err)
	}
}

func TestBigmlUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewBigmlExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bigml.nope", Credentials: bigmlTestCredentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

// providerTestContext builds the runtime context the generic proxy executor
// needs for its HTTP client.
func providerTestContext(t *testing.T) context.Context {
	t.Helper()

	cfg := config.FromEnv(config.NewEnv(map[string]string{"APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="}))

	return laraveltest.New(t, laravel.Options{Config: cfg}).Context()
}

func TestBigmlProxy(t *testing.T) {
	t.Parallel()

	var gotQuery url.Values
	var gotPath string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery, gotPath = r.URL.Query(), r.URL.Path
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	proxy := NewBigmlProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = func(string) ([]net.IP, error) { return []net.IP{net.ParseIP("93.184.216.34")}, nil }

	if _, err := proxy.Proxy(providerTestContext(t), contract.ProxyRequest{Path: "/model", Credentials: bigmlTestCredentials}); err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if gotPath != "/model" || gotQuery.Get("api_key") != "test-key" || gotQuery.Get("username") != "alice" {
		t.Fatalf("path = %q, query = %v", gotPath, gotQuery)
	}
}

func TestBigmlProxyRedactsEchoedCredentials(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"api_key":"test-key","username":"alice","url":"https://api.bigml.com/model?api_key=test-key&username=alice"}`)
	})
	proxy := NewBigmlProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = func(string) ([]net.IP, error) { return []net.IP{net.ParseIP("93.184.216.34")}, nil }

	response, err := proxy.Proxy(providerTestContext(t), contract.ProxyRequest{Path: "/model", Credentials: bigmlTestCredentials})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if strings.Contains(string(response.Body), "test-key") || strings.Contains(string(response.Body), "alice") {
		t.Fatalf("credentials leaked in response: %s", response.Body)
	}
}
