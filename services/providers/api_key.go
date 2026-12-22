package providers

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"

	"app/services/contract"
)

// The api_key Connection credential is JSON:
//
//	{"apiKey": "<secret>"}
//
// apiKey is the only field this contract defines. Provider-specific fields
// (baseUrl, region, subdomain, ...) may sit beside it in the same object; each
// executor decodes the fields it needs. Connections store the credential as
// opaque encrypted text, so the Connection API needs no schema change.
type APIKeyCredential struct {
	APIKey string `json:"apiKey"`
}

// apiKeyInjection describes where an api_key goes on an upstream request.
// Build one with apiKeyHeader, apiKeyQuery, apiKeyBasic, apiKeyJSONBody,
// apiKeyFormBody or apiKeyPath.
type APIKeyInjection struct {
	header string
	prefix string
	query  string
	basic  bool
	suffix string
	body   string
	form   bool
	path   bool
}

// apiKeyHeader injects "<prefix><apiKey>" into an HTTP header. Use
// apiKeyHeader("Authorization", "Bearer ") for Bearer auth, or an empty
// prefix for a raw key (for example "Authorization: <apiKey>").
func APIKeyHeader(name, prefix string) APIKeyInjection {
	return APIKeyInjection{header: name, prefix: prefix}
}

// apiKeyQuery injects the key as a query parameter.
func APIKeyQuery(name string) APIKeyInjection {
	return APIKeyInjection{query: name}
}

// apiKeyBasic injects HTTP Basic auth with the apiKey as username and suffix
// appended verbatim. apiKeyBasic(":") is the common base64("<apiKey>:"),
// apiKeyBasic("") encodes only the key, and apiKeyBasic(":secret") encodes
// "<apiKey>:secret".
func APIKeyBasic(suffix string) APIKeyInjection {
	return APIKeyInjection{basic: true, suffix: suffix}
}

// apiKeyJSONBody injects the key as a field of a JSON request body.
func APIKeyJSONBody(name string) APIKeyInjection {
	return APIKeyInjection{body: name}
}

// apiKeyFormBody injects the key as a field of an
// application/x-www-form-urlencoded request body.
func APIKeyFormBody(name string) APIKeyInjection {
	return APIKeyInjection{body: name, form: true}
}

// apiKeyPath embeds the key as a URL path segment. Build the URL with a
// {apiKey} placeholder and apply the resolved auth with apiKeyPathURL.
func APIKeyPath() APIKeyInjection {
	return APIKeyInjection{path: true}
}

// apiKeyAuth is one resolved injection: exactly one of the header, query,
// body or path fields is set. FormBody distinguishes a form-encoded body from
// a JSON body.
type APIKeyAuth struct {
	HeaderName  string
	HeaderValue string
	QueryName   string
	QueryValue  string
	BodyName    string
	BodyValue   string
	FormBody    bool
	PathValue   string
}

// resolveAPIKey parses an api_key credential and resolves it through
// injection. A missing credential, non-JSON, or blank apiKey is
// contract.ErrCredentialInvalid (connection_credential_invalid, HTTP 422), the same
// error the runtime already maps to the /v1 wire. label names the provider in
// error messages.
func ResolveAPIKey(credentials, label string, injection APIKeyInjection) (APIKeyAuth, error) {
	auth, _, err := ResolveAPIKeySecret(credentials, label, injection)

	return auth, err
}

// resolveAPIKeySecret is resolveAPIKey plus the raw secret, for callers that
// also redact the secret from provider messages.
func ResolveAPIKeySecret(credentials, label string, injection APIKeyInjection) (APIKeyAuth, string, error) {
	apiKey, err := ParseAPIKeyCredential(credentials, label)
	if err != nil {
		return APIKeyAuth{}, "", err
	}

	switch {
	case injection.basic:
		raw := apiKey + injection.suffix
		return APIKeyAuth{
			HeaderName:  "Authorization",
			HeaderValue: "Basic " + base64.StdEncoding.EncodeToString([]byte(raw)),
		}, apiKey, nil
	case injection.query != "":
		return APIKeyAuth{QueryName: injection.query, QueryValue: apiKey}, apiKey, nil
	case injection.body != "":
		return APIKeyAuth{BodyName: injection.body, BodyValue: apiKey, FormBody: injection.form}, apiKey, nil
	case injection.path:
		return APIKeyAuth{PathValue: apiKey}, apiKey, nil
	default:
		return APIKeyAuth{HeaderName: injection.header, HeaderValue: injection.prefix + apiKey}, apiKey, nil
	}
}

// apiKeyPathURL replaces the {apiKey} placeholder in template with the
// URL path-escaped credential.
func APIKeyPathURL(template string, auth APIKeyAuth) string {
	return strings.ReplaceAll(template, "{apiKey}", url.PathEscape(auth.PathValue))
}

func ParseAPIKeyCredential(credentials, label string) (string, error) {
	if strings.TrimSpace(credentials) == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The %s Connection has no api_key credential.", label)
	}

	var credential APIKeyCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The %s Connection credential must be JSON with an apiKey.", label)
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	if apiKey == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The %s Connection credential needs an apiKey.", label)
	}

	return apiKey, nil
}
