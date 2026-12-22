package services

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
)

// identitySpec declares one provider identity query. identityRunner owns the
// flow, so a provider only describes where to call, how to authenticate, how
// to read an upstream error, and which fields name the account.
type identitySpec struct {
	Label string
	// Method defaults to GET.
	Method       string
	Path         string
	Body         any
	Injection    apiKeyInjection
	ErrorMessage func(raw []byte) string
	// PayloadError classifies a 2xx payload the provider reports as an error;
	// nil means the payload is read as the identity record.
	PayloadError func(payload any) error
	// Record selects the identity record from the payload. When nil the
	// payload itself must be the record.
	Record func(payload any) (map[string]any, error)
	// IdentityFields are tried in order; the first non-empty one is the
	// account identity.
	IdentityFields []string
	// AllowMissingIdentity stores a NULL provider account when no identity
	// field is present, for providers whose account type exposes none.
	AllowMissingIdentity bool
	InvalidResponse      string
	MissingIdentity      string
}

// identityRunner performs an identity query once: auth, call, classify,
// parse, extract, redact. A provider supplies only its identitySpec.
type identityRunner struct {
	client  *http.Client
	baseURL string
	spec    identitySpec
}

// QueryIdentity resolves the authenticated account of credential.
func (r identityRunner) QueryIdentity(ctx context.Context, credential string) (identity string, err error) {
	auth, secret, err := resolveAPIKeySecret(credential, r.spec.Label, r.spec.Injection)
	if err != nil {
		return "", err
	}
	// Every failure after a credential resolves may quote the secret, so
	// redaction happens once, at the end, instead of in each provider.
	defer func() {
		if err != nil {
			err = providerRedactError(err, secret)
		}
	}()

	requestURL := strings.TrimRight(r.baseURL, "/") + r.spec.Path
	headers := map[string]string{}
	switch {
	case auth.HeaderName != "":
		headers[auth.HeaderName] = auth.HeaderValue
	case auth.QueryName != "":
		parsed, parseErr := url.Parse(requestURL)
		if parseErr != nil {
			return "", parseErr
		}
		query := parsed.Query()
		query.Set(auth.QueryName, auth.QueryValue)
		parsed.RawQuery = query.Encode()
		requestURL = parsed.String()
	case auth.BodyName != "" || auth.PathValue != "":
		return "", contract.Errorf(contract.ErrProviderRequest, "%s identity query does not support this api key injection.", r.spec.Label)
	}

	method := r.spec.Method
	if method == "" {
		method = http.MethodGet
	}
	raw, status, err := doProviderCall(ctx, r.client, providerCall{
		Method:  method,
		URL:     requestURL,
		Body:    r.spec.Body,
		Headers: headers,
	})
	if err != nil {
		return "", err
	}

	payload, parseErr := providerJSONValueExact(raw)
	message := ""
	if r.spec.ErrorMessage != nil {
		message = r.spec.ErrorMessage(raw)
	}
	if err := identityStatusError(r.spec.Label, status, message); err != nil {
		return "", err
	}
	if parseErr != nil {
		return "", parseErr
	}
	if r.spec.PayloadError != nil {
		if err := r.spec.PayloadError(payload); err != nil {
			return "", err
		}
	}

	record, err := r.identityRecord(payload)
	if err != nil {
		return "", err
	}
	identity, ok := providerIdentity(record, r.spec.IdentityFields...)
	if !ok {
		if r.spec.AllowMissingIdentity {
			return "", nil
		}

		return "", contract.Errorf(contract.ErrProviderRequest, "%s", r.spec.MissingIdentity)
	}

	return identity, nil
}

func (r identityRunner) identityRecord(payload any) (map[string]any, error) {
	if r.spec.Record != nil {
		return r.spec.Record(payload)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", r.spec.InvalidResponse)
	}

	return record, nil
}
