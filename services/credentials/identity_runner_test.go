package credentials

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"app/services/contract"
)

type testInjection struct {
	header string
	body   bool
}

func testRunner(t *testing.T, spec IdentitySpec, call func(context.Context, IdentityCall) ([]byte, int, error)) IdentityRunner {
	t.Helper()

	return IdentityRunner{
		Spec: spec,
		ResolveAuth: func(_ string, injection any) (IdentityAuth, string, error) {
			resolved, _ := injection.(testInjection)
			if resolved.body {
				return IdentityAuth{BodyName: "apiKey", BodyValue: "secret"}, "secret", nil
			}

			return IdentityAuth{HeaderName: resolved.header, HeaderValue: "Bearer secret"}, "secret", nil
		},
		Call: func(ctx context.Context, _ *http.Client, request IdentityCall) ([]byte, int, error) {
			return call(ctx, request)
		},
		RedactError: func(err error, secret string) error {
			var runtimeError *contract.RuntimeError
			if errors.As(err, &runtimeError) {
				redacted := *runtimeError
				redacted.Message = "redacted:" + secret

				return &redacted
			}

			return err
		},
		StatusError: func(status int, message string) error {
			return &contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: message}
		},
	}
}

func TestIdentityRunnerResolvesIdentity(t *testing.T) {
	var request IdentityCall
	runner := testRunner(t, IdentitySpec{
		Label:          "Example",
		Path:           "/identity",
		Injection:      testInjection{header: "Authorization"},
		IdentityFields: []string{"id", "email"},
	}, func(_ context.Context, call IdentityCall) ([]byte, int, error) {
		request = call

		return []byte(`{"id":9007199254740993,"email":"person@example.com"}`), http.StatusOK, nil
	})

	identity, err := runner.QueryIdentity(context.Background(), "secret")
	if err != nil {
		t.Fatalf("query identity: %v", err)
	}
	if identity != "9007199254740993" {
		t.Fatalf("identity = %q, want the exact numeric id", identity)
	}
	if request.Method != http.MethodGet || request.URL != "/identity" || request.Headers["Authorization"] != "Bearer secret" {
		t.Fatalf("request = %+v, want GET /identity with the resolved header", request)
	}
}

func TestIdentityRunnerClassifiesResponses(t *testing.T) {
	for _, test := range []struct {
		name       string
		status     int
		body       string
		spec       IdentitySpec
		wantCode   string
		wantID     string
		wantRedact bool
	}{
		{name: "accepted", status: http.StatusOK, body: `{"email":"person@example.com"}`, spec: IdentitySpec{IdentityFields: []string{"id", "email"}}, wantID: "person@example.com"},
		{name: "unauthorized", status: http.StatusUnauthorized, body: `{"message":"bad key"}`, wantCode: contract.ErrCredentialInvalid.Code, wantRedact: true},
		{name: "forbidden", status: http.StatusForbidden, body: `{"message":"blocked"}`, wantCode: contract.ErrCredentialInvalid.Code, wantRedact: true},
		{name: "server error", status: http.StatusInternalServerError, body: `{"message":"boom"}`, wantCode: "provider_error", wantRedact: true},
		{name: "non JSON", status: http.StatusOK, body: `not json`, wantCode: "provider_error"},
		{name: "missing identity", status: http.StatusOK, body: `{"unrelated":"value"}`, wantCode: "provider_error"},
		{name: "allowed missing identity", status: http.StatusOK, body: `{"unrelated":"value"}`, spec: IdentitySpec{AllowMissingIdentity: true}},
	} {
		t.Run(test.name, func(t *testing.T) {
			runner := testRunner(t, test.spec, func(context.Context, IdentityCall) ([]byte, int, error) {
				return []byte(test.body), test.status, nil
			})

			identity, err := runner.QueryIdentity(context.Background(), "secret")
			if test.wantCode == "" {
				if err != nil || identity != test.wantID {
					t.Fatalf("identity = %q, err = %v; want %q", identity, err, test.wantID)
				}

				return
			}
			var runtimeError *contract.RuntimeError
			if !errors.As(err, &runtimeError) || runtimeError.Code != test.wantCode {
				t.Fatalf("err = %v, want code %s", err, test.wantCode)
			}
			if test.wantRedact && runtimeError.Message != "redacted:secret" {
				t.Fatalf("message = %q, want the secret redacted", runtimeError.Message)
			}
		})
	}
}

// An injection the runner cannot place on the request must fail instead of
// sending the call without its credential.
func TestIdentityRunnerRejectsUnsupportedInjection(t *testing.T) {
	called := false
	runner := testRunner(t, IdentitySpec{Label: "Example", Path: "/identity", Injection: testInjection{body: true}}, func(context.Context, IdentityCall) ([]byte, int, error) {
		called = true

		return nil, http.StatusOK, nil
	})

	if _, err := runner.QueryIdentity(context.Background(), "secret"); err == nil {
		t.Fatal("err = nil, want the unsupported injection to fail")
	}
	if called {
		t.Fatal("the runner sent the call without its credential")
	}
}

func TestIdentityRunnerReturnsCallError(t *testing.T) {
	want := errors.New("boom")
	runner := testRunner(t, IdentitySpec{}, func(context.Context, IdentityCall) ([]byte, int, error) {
		return nil, 0, want
	})

	if _, err := runner.QueryIdentity(context.Background(), "secret"); !errors.Is(err, want) {
		t.Fatalf("err = %v, want boom", err)
	}
}
