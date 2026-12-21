package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func cliServer(t *testing.T) *httptest.Server {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/providers":
			_, _ = w.Write([]byte(`[{"service":"example","displayName":"範例","authTypes":["no_auth"]}]`))
		case "/v1/actions":
			_, _ = w.Write([]byte(`[{"id":"example.echo","service":"example","name":"echo"}]`))
		case "/v1/actions/example.echo":
			_, _ = w.Write([]byte(`{"echo":{"hello":"world"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)

	return server
}

func TestRunListsAndExecutesAgainstServer(t *testing.T) {
	server := cliServer(t)
	base := []string{"-url", server.URL, "-token", "runtime-token"}

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"providers"}, "example\t範例"},
		{[]string{"actions"}, "example.echo\techo"},
		{[]string{"execute", "example.echo", "-connection", "default", "-input", `{"hello":"world"}`}, `{"echo":{"hello":"world"}}`},
	} {
		var stdout bytes.Buffer
		if err := run(context.Background(), append(append([]string{}, base...), tc.args...), &stdout, io.Discard); err != nil {
			t.Fatalf("%v: %v", tc.args, err)
		}
		if !strings.Contains(stdout.String(), tc.want) {
			t.Fatalf("%v output = %q, want %q", tc.args, stdout.String(), tc.want)
		}
	}
}

func TestRunRejectsMissingBaseURL(t *testing.T) {
	t.Setenv("OWL_BASE_URL", "")

	if err := run(context.Background(), []string{"providers"}, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "OWL_BASE_URL") {
		t.Fatalf("err = %v, want a missing base URL error", err)
	}
}
