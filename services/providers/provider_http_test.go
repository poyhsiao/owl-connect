package providers

import (
	"app/services/contract"
	"errors"
	"io"
	"net/http"
	"testing"

	"app/services/providers/providertest"
)

func TestDoProviderCallMaxResponseBytes(t *testing.T) {
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "0123456789")
	})

	raw, status, err := DoProviderCall(t.Context(), server.Client(), ProviderCall{
		Method:           http.MethodGet,
		URL:              server.URL,
		MaxResponseBytes: 10,
	})
	if err != nil || status != http.StatusOK || string(raw) != "0123456789" {
		t.Fatalf("doProviderCall() = %q, status %d, err %v", raw, status, err)
	}

	_, _, err = DoProviderCall(t.Context(), server.Client(), ProviderCall{
		Method:           http.MethodGet,
		URL:              server.URL,
		MaxResponseBytes: 9,
	})
	if err == nil {
		t.Fatal("doProviderCall() accepted a response over MaxResponseBytes")
	}
}

func TestProviderStatusErrorNeverReturnsSuccessStatus(t *testing.T) {
	t.Parallel()

	for _, status := range []int{http.StatusOK, http.StatusCreated, http.StatusNoContent, http.StatusNotModified} {
		var runtimeError *contract.RuntimeError
		if err := ProviderStatusError(status, "upstream error payload"); !errors.As(err, &runtimeError) {
			t.Fatalf("ProviderStatusError(%d) = %v", status, err)
		} else if runtimeError.Status == status || runtimeError.Status != http.StatusBadGateway {
			t.Fatalf("ProviderStatusError(%d).Status = %d", status, runtimeError.Status)
		}
	}
}

func TestDoProviderCallBody(t *testing.T) {
	type request struct {
		body        string
		contentType string
	}
	received := make(chan request, 1)
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		received <- request{body: string(raw), contentType: r.Header.Get("content-type")}
		w.WriteHeader(http.StatusOK)
	})

	var nilMap map[string]any
	var nilSlice []string
	var nilPointer *struct{ Name string }
	type payload struct{ Name string }

	cases := []struct {
		name        string
		body        any
		wantBody    string
		wantContent string
	}{
		{name: "nil interface", body: nil},
		{name: "typed nil map", body: nilMap},
		{name: "typed nil slice", body: nilSlice},
		{name: "typed nil pointer", body: nilPointer},
		{name: "non-nil map", body: map[string]any{"name": "owl"}, wantBody: `{"name":"owl"}`, wantContent: "application/json"},
		{name: "non-nil pointer", body: &payload{Name: "owl"}, wantBody: `{"Name":"owl"}`, wantContent: "application/json"},
		{name: "explicit empty map", body: map[string]any{}, wantBody: `{}`, wantContent: "application/json"},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			_, status, err := DoProviderCall(t.Context(), server.Client(), ProviderCall{
				Method: http.MethodPost,
				URL:    server.URL,
				Body:   test.body,
			})
			if err != nil || status != http.StatusOK {
				t.Fatalf("doProviderCall() = status %d, err %v", status, err)
			}
			got := <-received
			if got.body != test.wantBody {
				t.Errorf("body = %q, want %q", got.body, test.wantBody)
			}
			if got.contentType != test.wantContent {
				t.Errorf("content-type = %q, want %q", got.contentType, test.wantContent)
			}
		})
	}
}
