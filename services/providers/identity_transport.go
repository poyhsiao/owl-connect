package providers

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/credentials"
)

// NewIdentityRunner wires the provider HTTP framework into the leaf identity
// runner. credentials owns the flow; the root supplies auth resolution, the
// bounded HTTP call, error redaction and status mapping.
func NewIdentityRunner(client *http.Client, baseURL string, spec credentials.IdentitySpec) credentials.IdentityRunner {
	return credentials.IdentityRunner{
		Client:  client,
		BaseURL: baseURL,
		Spec:    spec,
		ResolveAuth: func(credential string, injection any) (credentials.IdentityAuth, string, error) {
			keyInjection, ok := injection.(APIKeyInjection)
			if !ok {
				return credentials.IdentityAuth{}, "", contract.Errorf(contract.ErrProviderRequest, "%s identity query has an unsupported api key injection.", spec.Label)
			}
			auth, secret, err := ResolveAPIKeySecret(credential, spec.Label, keyInjection)
			if err != nil {
				return credentials.IdentityAuth{}, "", err
			}

			return credentials.IdentityAuth{
				HeaderName:  auth.HeaderName,
				HeaderValue: auth.HeaderValue,
				QueryName:   auth.QueryName,
				QueryValue:  auth.QueryValue,
				BodyName:    auth.BodyName,
				BodyValue:   auth.BodyValue,
				PathValue:   auth.PathValue,
			}, secret, nil
		},
		Call: func(ctx context.Context, client *http.Client, call credentials.IdentityCall) ([]byte, int, error) {
			return DoProviderCall(ctx, client, ProviderCall{
				Method:  call.Method,
				URL:     call.URL,
				Body:    call.Body,
				Headers: call.Headers,
			})
		},
		RedactError: ProviderRedactError,
		StatusError: ProviderStatusError,
	}
}

// IdentityStatusError classifies an identity query response: a rejected
// credential is contract.ErrCredentialInvalid, any other non-2xx stays a provider error.
func IdentityStatusError(label string, status int, message string) error {
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s rejected the credential: %s", label, message)
	}
	if status < 200 || status >= 300 {
		return ProviderStatusError(status, message)
	}

	return nil
}
