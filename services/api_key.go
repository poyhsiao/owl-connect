package services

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
type apiKeyCredential struct {
	APIKey string `json:"apiKey"`
}

// apiKeyInjection describes where an api_key goes on an upstream request.
// Build one with apiKeyHeader, apiKeyQuery, apiKeyBasic, apiKeyJSONBody,
// apiKeyFormBody or apiKeyPath.
type apiKeyInjection struct {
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
func apiKeyHeader(name, prefix string) apiKeyInjection {
	return apiKeyInjection{header: name, prefix: prefix}
}

// apiKeyQuery injects the key as a query parameter.
func apiKeyQuery(name string) apiKeyInjection {
	return apiKeyInjection{query: name}
}

// apiKeyBasic injects HTTP Basic auth with the apiKey as username and suffix
// appended verbatim. apiKeyBasic(":") is the common base64("<apiKey>:"),
// apiKeyBasic("") encodes only the key, and apiKeyBasic(":secret") encodes
// "<apiKey>:secret".
func apiKeyBasic(suffix string) apiKeyInjection {
	return apiKeyInjection{basic: true, suffix: suffix}
}

// apiKeyJSONBody injects the key as a field of a JSON request body.
func apiKeyJSONBody(name string) apiKeyInjection {
	return apiKeyInjection{body: name}
}

// apiKeyFormBody injects the key as a field of an
// application/x-www-form-urlencoded request body.
func apiKeyFormBody(name string) apiKeyInjection {
	return apiKeyInjection{body: name, form: true}
}

// apiKeyPath embeds the key as a URL path segment. Build the URL with a
// {apiKey} placeholder and apply the resolved auth with apiKeyPathURL.
func apiKeyPath() apiKeyInjection {
	return apiKeyInjection{path: true}
}

// apiKeyAuth is one resolved injection: exactly one of the header, query,
// body or path fields is set. FormBody distinguishes a form-encoded body from
// a JSON body.
type apiKeyAuth struct {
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
func resolveAPIKey(credentials, label string, injection apiKeyInjection) (apiKeyAuth, error) {
	auth, _, err := resolveAPIKeySecret(credentials, label, injection)

	return auth, err
}

// resolveAPIKeySecret is resolveAPIKey plus the raw secret, for callers that
// also redact the secret from provider messages.
func resolveAPIKeySecret(credentials, label string, injection apiKeyInjection) (apiKeyAuth, string, error) {
	apiKey, err := parseAPIKeyCredential(credentials, label)
	if err != nil {
		return apiKeyAuth{}, "", err
	}

	switch {
	case injection.basic:
		raw := apiKey + injection.suffix
		return apiKeyAuth{
			HeaderName:  "Authorization",
			HeaderValue: "Basic " + base64.StdEncoding.EncodeToString([]byte(raw)),
		}, apiKey, nil
	case injection.query != "":
		return apiKeyAuth{QueryName: injection.query, QueryValue: apiKey}, apiKey, nil
	case injection.body != "":
		return apiKeyAuth{BodyName: injection.body, BodyValue: apiKey, FormBody: injection.form}, apiKey, nil
	case injection.path:
		return apiKeyAuth{PathValue: apiKey}, apiKey, nil
	default:
		return apiKeyAuth{HeaderName: injection.header, HeaderValue: injection.prefix + apiKey}, apiKey, nil
	}
}

// apiKeyPathURL replaces the {apiKey} placeholder in template with the
// URL path-escaped credential.
func apiKeyPathURL(template string, auth apiKeyAuth) string {
	return strings.ReplaceAll(template, "{apiKey}", url.PathEscape(auth.PathValue))
}

func parseAPIKeyCredential(credentials, label string) (string, error) {
	if strings.TrimSpace(credentials) == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The %s Connection has no api_key credential.", label)
	}

	var credential apiKeyCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The %s Connection credential must be JSON with an apiKey.", label)
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	if apiKey == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The %s Connection credential needs an apiKey.", label)
	}

	return apiKey, nil
}
