package connections

import (
	"time"
)

const (
	oauthTokenResponseMaxBytes = 1024 * 1024
	oauthTokenRequestTimeout   = 30 * time.Second
	// maxExpiresInSeconds rejects lifetimes that would overflow a time.Duration.
	maxExpiresInSeconds = 100 * 365 * 24 * 60 * 60
)

// OAuth2Credential is the encrypted credential payload of an OAuth2
// Connection (ADR-0005/#293). Runtime resolution adds the OAuth App client
// fields before handing it to a provider executor.
type OAuth2Credential struct {
	AuthType             string            `json:"authType"`
	AccessToken          string            `json:"accessToken"`
	RefreshToken         string            `json:"refreshToken,omitempty"`
	TokenType            string            `json:"tokenType"`
	ExpiresAt            string            `json:"expiresAt,omitempty"`
	ExpiresIn            int64             `json:"expiresIn,omitempty"`
	Scopes               []string          `json:"scopes,omitempty"`
	OAuthAuthorizationID string            `json:"oauthAuthorizationId"`
	OAuthAppID           int64             `json:"oauthAppId"`
	RefreshParameters    map[string]string `json:"oauthRefreshParameters,omitempty"`
}

// OAuthTokenResult is a normalized provider token response.
type OAuthTokenResult struct {
	AccessToken  string
	RefreshToken string
	TokenType    string
	ExpiresAt    *time.Time
	ExpiresIn    int64
	Scopes       []string
}

// OAuthTokenError is a provider token endpoint failure. Message is safe to
// persist or log: response bodies and request secrets are never included.
type OAuthTokenError struct {
	Status       int
	ProviderCode string
	Message      string
}

func (e *OAuthTokenError) Error() string { return e.Message }
