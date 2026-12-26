package providers

import (
	"encoding/json"
	"strings"

	"app/services/contract"
)

// ProviderOAuthCredential reads an OAuth2 access token (or a bearer API key)
// from a connection credential JSON object. The returned tokenType defaults to
// Bearer; values carries optional connection settings such as tenant or site.
func ProviderOAuthCredential(credentials, label string) (token, tokenType string, values map[string]string, err error) {
	if strings.TrimSpace(credentials) == "" {
		return "", "", nil, contract.Errorf(contract.ErrCredentialInvalid, "Connect %s with OAuth first.", label)
	}
	var record struct {
		AccessToken      string            `json:"accessToken"`
		AccessTokenSnake string            `json:"access_token"`
		OAuthToken       string            `json:"oauth_token"`
		APIKey           string            `json:"apiKey"`
		TokenType        string            `json:"tokenType"`
		Values           map[string]string `json:"values"`
		Metadata         map[string]string `json:"metadata"`
	}
	if err := json.Unmarshal([]byte(credentials), &record); err != nil {
		return "", "", nil, contract.Errorf(contract.ErrCredentialInvalid, "The %s Connection credential must be a JSON object.", label)
	}
	for _, candidate := range []string{record.AccessToken, record.AccessTokenSnake, record.OAuthToken, record.APIKey} {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			token = trimmed
			break
		}
	}
	if token == "" {
		return "", "", nil, contract.Errorf(contract.ErrCredentialInvalid, "The %s Connection credential needs an accessToken.", label)
	}
	tokenType = strings.TrimSpace(record.TokenType)
	if tokenType == "" {
		tokenType = "Bearer"
	}
	values = make(map[string]string, len(record.Values)+len(record.Metadata))
	for key, value := range record.Metadata {
		values[key] = value
	}
	for key, value := range record.Values {
		values[key] = value
	}

	return token, tokenType, values, nil
}
