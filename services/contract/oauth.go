package contract

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// OAuthFieldName is a provider-declared OAuth parameter name. A string renames
// the parameter, JSON false suppresses it, and an absent field keeps the
// standard name.
type OAuthFieldName struct {
	Name     string
	Disabled bool
	Set      bool
}

// Resolve returns the parameter name to send and whether it is sent at all.
func (f *OAuthFieldName) Resolve(fallback string) (string, bool) {
	if f == nil || !f.Set {
		return fallback, true
	}
	if f.Disabled {
		return "", false
	}

	return f.Name, true
}

func (f *OAuthFieldName) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("false")) {
		f.Disabled, f.Name, f.Set = true, "", true

		return nil
	}
	var name string
	if err := json.Unmarshal(trimmed, &name); err != nil {
		return fmt.Errorf("OAuth parameter name must be a string or false: %w", err)
	}
	f.Name, f.Disabled, f.Set = name, false, true

	return nil
}

func (f OAuthFieldName) MarshalJSON() ([]byte, error) {
	if f.Disabled {
		return []byte("false"), nil
	}

	return json.Marshal(f.Name)
}

// OAuth2AuthDefinition is the catalog metadata for a provider's OAuth2 flow
// (ADR-0005/0007). It is the local counterpart of the upstream auth
// definition and never holds credentials.
type OAuth2AuthDefinition struct {
	Type                           string                           `json:"type"`
	AuthorizationURL               string                           `json:"authorizationUrl"`
	TokenURL                       string                           `json:"tokenUrl"`
	RefreshTokenURL                string                           `json:"refreshTokenUrl,omitempty"`
	RevocationURL                  string                           `json:"revocationUrl,omitempty"`
	Scopes                         []string                         `json:"scopes"`
	OptionalScopes                 []string                         `json:"optionalScopes,omitempty"`
	AuthorizationOptions           []OAuthAuthorizationOption       `json:"authorizationOptions,omitempty"`
	ScopeSeparator                 string                           `json:"scopeSeparator,omitempty"`
	TokenEndpointAuthMethod        string                           `json:"tokenEndpointAuthMethod"`
	TokenRequestFormat             string                           `json:"tokenRequestFormat,omitempty"`
	TokenRequestFields             *OAuthTokenRequestFields         `json:"tokenRequestFields,omitempty"`
	TokenResponseEnvelope          *OAuthTokenResponseEnvelope      `json:"tokenResponseEnvelope,omitempty"`
	PKCE                           *OAuthPKCE                       `json:"pkce,omitempty"`
	AuthorizationParams            map[string]string                `json:"authorizationParams,omitempty"`
	TokenRequestCallbackParameters []string                         `json:"tokenRequestCallbackParameters,omitempty"`
	AuthorizationRequestFields     *OAuthAuthorizationRequestFields `json:"authorizationRequestFields,omitempty"`
	ClientConfigFields             []OAuthClientConfigField         `json:"clientConfigFields,omitempty"`
	ClientSetup                    *OAuthClientSetup                `json:"clientSetup,omitempty"`
}

// OAuthAuthorizationOption is one selectable provider-native OAuth scope.
type OAuthAuthorizationOption struct {
	ID              string   `json:"id"`
	Label           string   `json:"label"`
	Description     string   `json:"description"`
	Required        bool     `json:"required"`
	DefaultSelected bool     `json:"defaultSelected"`
	Risk            string   `json:"risk"`
	Requires        []string `json:"requires,omitempty"`
}

// OAuthPKCE declares the proof-key mode a provider requires.
type OAuthPKCE struct {
	Method string `json:"method"`
}

// OAuthTokenRequestFields renames or suppresses standard token request fields.
type OAuthTokenRequestFields struct {
	GrantType         *OAuthFieldName                 `json:"grantType,omitempty"`
	Code              *OAuthFieldName                 `json:"code,omitempty"`
	RedirectURI       *OAuthFieldName                 `json:"redirectUri,omitempty"`
	RefreshToken      *OAuthFieldName                 `json:"refreshToken,omitempty"`
	ClientID          *OAuthFieldName                 `json:"clientId,omitempty"`
	ClientSecret      *OAuthFieldName                 `json:"clientSecret,omitempty"`
	AuthorizationCode *OAuthAuthorizationCodeFields   `json:"authorizationCode,omitempty"`
	Refresh           *OAuthRefreshTokenRequestFields `json:"refresh,omitempty"`
}

// OAuthAuthorizationCodeFields overrides the authorization-code grant fields.
type OAuthAuthorizationCodeFields struct {
	GrantType   *OAuthFieldName `json:"grantType,omitempty"`
	Code        *OAuthFieldName `json:"code,omitempty"`
	RedirectURI *OAuthFieldName `json:"redirectUri,omitempty"`
	State       *OAuthFieldName `json:"state,omitempty"`
}

// OAuthRefreshTokenRequestFields overrides the refresh-token grant fields.
type OAuthRefreshTokenRequestFields struct {
	GrantType    *OAuthFieldName `json:"grantType,omitempty"`
	RefreshToken *OAuthFieldName `json:"refreshToken,omitempty"`
}

// OAuthTokenResponseEnvelope unwraps a provider payload around the token.
type OAuthTokenResponseEnvelope struct {
	DataField    string `json:"dataField"`
	CodeField    string `json:"codeField,omitempty"`
	SuccessCode  *int   `json:"successCode,omitempty"`
	MessageField string `json:"messageField,omitempty"`
}

// OAuthAuthorizationRequestFields renames or suppresses authorization request
// parameters.
type OAuthAuthorizationRequestFields struct {
	ClientID     *OAuthFieldName `json:"clientId,omitempty"`
	RedirectURI  *OAuthFieldName `json:"redirectUri,omitempty"`
	ResponseType *OAuthFieldName `json:"responseType,omitempty"`
	State        *OAuthFieldName `json:"state,omitempty"`
	Scope        *OAuthFieldName `json:"scope,omitempty"`
}

// OAuthClientConfigField is one extra field a provider requires in its OAuth
// app configuration.
type OAuthClientConfigField struct {
	Key          string `json:"key"`
	Label        string `json:"label"`
	InputType    string `json:"inputType"`
	Required     bool   `json:"required"`
	Secret       bool   `json:"secret"`
	Placeholder  string `json:"placeholder,omitempty"`
	Description  string `json:"description,omitempty"`
	Location     string `json:"location,omitempty"`
	DefaultValue string `json:"defaultValue,omitempty"`
}

// OAuthClientSetup is provider-written guidance for registering the OAuth app.
type OAuthClientSetup struct {
	DocsURL string   `json:"docsUrl,omitempty"`
	Steps   []string `json:"steps"`
}
