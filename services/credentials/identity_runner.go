package credentials

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
)

// IdentitySpec declares one provider identity query. IdentityRunner owns the
// flow, so a provider only describes where to call, how to authenticate, how
// to read an upstream error, and which fields name the account.
type IdentitySpec struct {
	Label string
	// Method defaults to GET.
	Method string
	Path   string
	Body   any
	// Injection is interpreted by the runner's AuthResolver. Provider specs
	// put their API-key injection here.
	Injection    any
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

// IdentityAuth is one resolved credential injection. Exactly one of the
// header, query, body or path fields is set.
type IdentityAuth struct {
	HeaderName  string
	HeaderValue string
	QueryName   string
	QueryValue  string
	BodyName    string
	BodyValue   string
	PathValue   string
}

// IdentityCall is one HTTP request made by an identity query.
type IdentityCall struct {
	Method  string
	URL     string
	Body    any
	Headers map[string]string
}

// IdentityRunner performs an identity query once: auth, call, classify,
// parse, extract, redact. A provider supplies only its IdentitySpec; the
// caller supplies the provider HTTP framework through the function fields so
// this package stays a leaf.
type IdentityRunner struct {
	Client  *http.Client
	BaseURL string
	Spec    IdentitySpec
	// ResolveAuth parses the credential and applies the spec's injection. The
	// returned secret is redacted from any later error.
	ResolveAuth func(credential string, injection any) (IdentityAuth, string, error)
	// Call performs the provider HTTP request.
	Call func(ctx context.Context, client *http.Client, call IdentityCall) (raw []byte, status int, err error)
	// RedactError removes the credential secret from a provider error.
	RedactError func(err error, secret string) error
	// StatusError maps a non-2xx upstream status onto the wire error. A
	// rejected credential must stay contract.ErrCredentialInvalid.
	StatusError func(status int, message string) error
}

// QueryIdentity resolves the authenticated account of credential.
func (r IdentityRunner) QueryIdentity(ctx context.Context, credential string) (identity string, err error) {
	auth, secret, err := r.ResolveAuth(credential, r.Spec.Injection)
	if err != nil {
		return "", err
	}
	// Every failure after a credential resolves may quote the secret, so
	// redaction happens once, at the end, instead of in each provider.
	defer func() {
		if err != nil && r.RedactError != nil {
			err = r.RedactError(err, secret)
		}
	}()

	requestURL := strings.TrimRight(r.BaseURL, "/") + r.Spec.Path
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
		return "", contract.Errorf(contract.ErrProviderRequest, "%s identity query does not support this api key injection.", r.Spec.Label)
	}

	method := r.Spec.Method
	if method == "" {
		method = http.MethodGet
	}
	raw, status, err := r.Call(ctx, r.Client, IdentityCall{
		Method:  method,
		URL:     requestURL,
		Body:    r.Spec.Body,
		Headers: headers,
	})
	if err != nil {
		return "", err
	}

	payload, parseErr := jsonValueExact(raw)
	message := ""
	if r.Spec.ErrorMessage != nil {
		message = r.Spec.ErrorMessage(raw)
	}
	if status < 200 || status >= 300 {
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "%s rejected the credential: %s", r.Spec.Label, message)
		}
		if r.StatusError != nil {
			return "", r.StatusError(status, message)
		}

		return "", contract.Errorf(contract.ErrProviderRequest, "%s identity query failed with HTTP %d.", r.Spec.Label, status)
	}
	if parseErr != nil {
		return "", parseErr
	}
	if r.Spec.PayloadError != nil {
		if err := r.Spec.PayloadError(payload); err != nil {
			return "", err
		}
	}

	record, err := r.identityRecord(payload)
	if err != nil {
		return "", err
	}
	identity, ok := ProviderIdentity(record, r.Spec.IdentityFields...)
	if !ok {
		if r.Spec.AllowMissingIdentity {
			return "", nil
		}

		return "", contract.Errorf(contract.ErrProviderRequest, "%s", r.Spec.MissingIdentity)
	}

	return identity, nil
}

func (r IdentityRunner) identityRecord(payload any) (map[string]any, error) {
	if r.Spec.Record != nil {
		return r.Spec.Record(payload)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", r.Spec.InvalidResponse)
	}

	return record, nil
}

// jsonValueExact decodes JSON while preserving numeric precision, so a large
// numeric account id is not rounded through float64.
func jsonValueExact(raw []byte) (any, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}

	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "The provider returned invalid JSON.")
	}

	return value, nil
}
