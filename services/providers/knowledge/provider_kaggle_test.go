package knowledge

import (
	"context"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const kaggleTestCredentials = `{"apiKey":"secret","username":"Ada"}`

func newKaggleTestExecutor(t *testing.T, handler http.HandlerFunc) *KaggleExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &KaggleExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestKaggleActions(t *testing.T) {
	t.Parallel()

	executor := newKaggleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		want := "Basic " + base64.StdEncoding.EncodeToString([]byte("ada:secret"))
		if got := r.Header.Get("Authorization"); got != want {
			t.Errorf("Authorization = %q, want %q", got, want)
		}
		switch r.URL.Path {
		case "/competitions/list":
			if r.URL.Query().Get("search") != "titanic" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"competitions":[{"ref":"titanic"}],"nextPageToken":"n2"}`))
		case "/datasets/list":
			_, _ = w.Write([]byte(`{"datasets":[{"ref":"data"}]}`))
		case "/kernels/list":
			_, _ = w.Write([]byte(`{"kernels":[{"ref":"kernel"}]}`))
		case "/models/list":
			_, _ = w.Write([]byte(`{"models":[{"ref":"model"}]}`))
		default:
			t.Errorf("path = %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kaggle.list_competitions", Credentials: kaggleTestCredentials,
		Input: map[string]any{"search": "titanic", "group": "general"},
	})
	if err != nil || out.(map[string]any)["nextPageToken"] != "n2" {
		t.Fatalf("list_competitions = %#v, %v", out, err)
	}
	for _, action := range []string{"kaggle.list_datasets", "kaggle.list_kernels", "kaggle.list_models"} {
		out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: kaggleTestCredentials,
		})
		if err != nil || len(out.(map[string]any)[strings.TrimPrefix(action, "kaggle.list_")].([]any)) != 1 {
			t.Fatalf("%s = %#v, %v", action, out, err)
		}
	}
}

func TestKaggleValidationCredentialAndErrors(t *testing.T) {
	t.Parallel()

	executor := newKaggleTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":401,"message":"token secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kaggle.list_competitions", Credentials: kaggleTestCredentials, Input: map[string]any{"group": "invalid"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	for _, credentials := range []string{"", "not json", `{"apiKey":"secret"}`, `{"apiKey":"","username":"ada"}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "kaggle.list_datasets", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kaggle.list_datasets", Credentials: kaggleTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "kaggle.unknown", Credentials: kaggleTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
}
