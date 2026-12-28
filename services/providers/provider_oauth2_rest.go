package providers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
)

// OAuth2Credential carries the client credentials used to mint a bearer token.
// An explicit accessToken bypasses the token exchange when the caller already
// holds a user token.
type OAuth2Credential struct {
	ClientID     string         `json:"clientId"`
	ClientSecret string         `json:"clientSecret"`
	AccessToken  string         `json:"accessToken"`
	TokenURL     string         `json:"tokenUrl"`
	Extra        map[string]any `json:"-"`
}

// ReadOAuth2Credential parses a JSON connection credential, validating that it
// holds either an accessToken or a clientId/clientSecret pair.
func ReadOAuth2Credential(credentials, label string) (OAuth2Credential, error) {
	text := strings.TrimSpace(credentials)
	if text == "" {
		return OAuth2Credential{}, contract.Errorf(contract.ErrCredentialInvalid, "The %s Connection credential is required.", label)
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(text), &raw); err != nil || raw == nil {
		return OAuth2Credential{}, contract.Errorf(contract.ErrCredentialInvalid, "The %s Connection credential must be a JSON object.", label)
	}
	var credential OAuth2Credential
	if err := json.Unmarshal([]byte(text), &credential); err != nil {
		return OAuth2Credential{}, contract.Errorf(contract.ErrCredentialInvalid, "The %s Connection credential must be a JSON object.", label)
	}
	credential.Extra = raw
	credential.ClientID = strings.TrimSpace(credential.ClientID)
	credential.ClientSecret = strings.TrimSpace(credential.ClientSecret)
	credential.AccessToken = strings.TrimSpace(credential.AccessToken)
	credential.TokenURL = strings.TrimSpace(credential.TokenURL)
	if credential.AccessToken == "" && (credential.ClientID == "" || credential.ClientSecret == "") {
		return OAuth2Credential{}, contract.Errorf(contract.ErrCredentialInvalid, "The %s Connection credential needs clientId and clientSecret.", label)
	}

	return credential, nil
}

func (c OAuth2Credential) Secrets() []string {
	return []string{c.ClientID, c.ClientSecret, c.AccessToken}
}

// OAuth2TokenExchange describes the provider's OAuth2 token endpoint.
type OAuth2TokenExchange struct {
	URL        string
	AuthMethod string // "basic" puts credentials in the Authorization header; otherwise form fields
	GrantType  string
	Form       url.Values
	Headers    map[string]string
	TokenKeys  []string
}

// OAuth2AccessToken exchanges client credentials for a bearer token, or
// returns the credential's explicit accessToken when one is provided.
func OAuth2AccessToken(ctx context.Context, client *http.Client, label string, exchange OAuth2TokenExchange, credential OAuth2Credential) (string, error) {
	secrets := credential.Secrets()
	if credential.AccessToken != "" {
		return credential.AccessToken, nil
	}
	target := exchange.URL
	if target == "" {
		target = credential.TokenURL
	}
	if target == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The %s Connection credential needs a token endpoint.", label)
	}
	form := url.Values{"grant_type": {defaultOAuth2GrantType(exchange.GrantType)}}
	for key, values := range exchange.Form {
		form[key] = append([]string(nil), values...)
	}
	headers := map[string]string{
		"accept":       "application/json",
		"content-type": "application/x-www-form-urlencoded",
	}
	for key, value := range exchange.Headers {
		headers[key] = value
	}
	if strings.EqualFold(exchange.AuthMethod, "basic") {
		headers["authorization"] = "Basic " + base64.StdEncoding.EncodeToString([]byte(credential.ClientID+":"+credential.ClientSecret))
	} else {
		form.Set("client_id", credential.ClientID)
		form.Set("client_secret", credential.ClientSecret)
	}

	raw, status, err := DoProviderCall(ctx, client, ProviderCall{Method: http.MethodPost, URL: target, Form: form, Headers: headers})
	if err != nil {
		return "", ProviderRedactAll(err, secrets...)
	}
	if status < 200 || status >= 300 {
		return "", ProviderRedactAll(ProviderUpstreamError(raw, status, "", label), secrets...)
	}
	record, err := ProviderJSONObjectExact(raw, label+" access token response")
	if err != nil {
		return "", ProviderRedactAll(err, secrets...)
	}
	keys := exchange.TokenKeys
	if len(keys) == 0 {
		keys = []string{"access_token"}
	}
	for _, key := range keys {
		if token, _ := record[key].(string); strings.TrimSpace(token) != "" {
			return strings.TrimSpace(token), nil
		}
	}

	return "", contract.Errorf(contract.ErrProviderRequest, "%s access token is missing.", label)
}

func defaultOAuth2GrantType(grantType string) string {
	if strings.TrimSpace(grantType) == "" {
		return "client_credentials"
	}
	return grantType
}

// OAuth2Route describes one action's HTTP request against an OAuth2 API.
type OAuth2Route struct {
	Method     string
	Path       string            // {field} placeholders are URL-escaped input strings
	Query      map[string]string // input field -> query parameter name
	QueryConst url.Values
	Body       map[string]string // input field -> JSON body field name
	BodyConst  map[string]any
	Headers    map[string]string
	Required   []string
	BuildBody  func(input map[string]any) (any, error)
}

// OAuth2CallRoute validates input, builds the request described by route, and
// performs it with bearer authentication, redacting credential secrets.
func OAuth2CallRoute(ctx context.Context, client *http.Client, label, baseURL, token string, route OAuth2Route, input map[string]any, secrets ...string) (any, error) {
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range route.Required {
		if err := requireOAuth2InputField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path
	for field := range input {
		placeholder := "{" + field + "}"
		if !strings.Contains(path, placeholder) {
			continue
		}
		text, err := ProviderInputString(input, field)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, placeholder, url.PathEscape(text))
	}
	if strings.Contains(path, "{") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "A required path parameter is missing.")
	}

	query := url.Values{}
	for key, values := range route.QueryConst {
		query[key] = append([]string(nil), values...)
	}
	for field, name := range route.Query {
		value, ok := input[field]
		if !ok || value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			if strings.TrimSpace(typed) == "" {
				continue
			}
			query.Set(name, typed)
		case bool:
			query.Set(name, strconv.FormatBool(typed))
		case float64:
			query.Set(name, strconv.FormatFloat(typed, 'f', -1, 64))
		case int:
			query.Set(name, strconv.Itoa(typed))
		default:
			query.Set(name, ProviderStringValue(value))
		}
	}

	call := ProviderCall{
		Method: route.Method,
		URL:    ProviderURL(baseURL, path, query),
	}
	if call.Method == "" {
		call.Method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token}
	for key, value := range route.Headers {
		headers[key] = value
	}
	call.Headers = headers

	if route.BuildBody != nil {
		body, err := route.BuildBody(input)
		if err != nil {
			return nil, err
		}
		if ProviderBodyPresent(body) {
			call.Body = body
			call.Headers["content-type"] = "application/json"
		}
	} else {
		body := map[string]any{}
		for key, value := range route.BodyConst {
			body[key] = value
		}
		for field, name := range route.Body {
			if value, ok := input[field]; ok && value != nil {
				body[name] = value
			}
		}
		if len(body) > 0 {
			call.Body = body
			call.Headers["content-type"] = "application/json"
		}
	}

	raw, status, err := DoProviderCall(ctx, client, call)
	if err != nil {
		return nil, ProviderRedactAll(err, secrets...)
	}
	if status < 200 || status >= 300 {
		return nil, ProviderRedactAll(ProviderUpstreamError(raw, status, "", label), secrets...)
	}
	value, err := ProviderJSONValue(raw)
	if err != nil {
		return nil, ProviderRedactAll(err, secrets...)
	}

	return value, nil
}

// OAuth2Action is a compact declarative description of one OAuth2 API action.
type OAuth2Action struct {
	Method     string
	Path       string
	Required   []string
	Query      []string
	QueryMap   map[string]string
	Body       []string
	BodyObject string
	QueryConst url.Values
	Headers    map[string]string
	BuildBody  func(input map[string]any) (any, error)
}

// OAuth2Execute builds an OAuth2Route from action and performs the call.
func OAuth2Execute(ctx context.Context, client *http.Client, label, baseURL, token string, action OAuth2Action, input map[string]any, secrets ...string) (any, error) {
	route := OAuth2Route{
		Method:     action.Method,
		Path:       action.Path,
		Required:   action.Required,
		QueryConst: action.QueryConst,
		Headers:    action.Headers,
		BuildBody:  action.BuildBody,
	}
	if action.QueryMap != nil {
		route.Query = action.QueryMap
	} else {
		route.Query = map[string]string{}
		for _, field := range action.Query {
			route.Query[field] = field
		}
	}
	if action.BodyObject != "" {
		field := action.BodyObject
		route.BuildBody = func(input map[string]any) (any, error) { return input[field], nil }
	} else {
		route.Body = map[string]string{}
		for _, field := range action.Body {
			route.Body[field] = field
		}
	}

	return OAuth2CallRoute(ctx, client, label, baseURL, token, route, input, secrets...)
}

func requireOAuth2InputField(input map[string]any, field string) error {
	value, ok := input[field]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
		}
	}
	return nil
}
