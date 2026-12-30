package connections

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"app/services/contract"
)

var (
	errOAuthInvalidURL       = errors.New("oauth endpoint url is invalid")
	errOAuthTimeout          = errors.New("oauth endpoint request timed out")
	errOAuthTransport        = errors.New("oauth endpoint request failed without an HTTP response")
	errOAuthReadBody         = errors.New("oauth endpoint response body could not be read")
	errOAuthResponseTooLarge = errors.New("oauth endpoint response exceeds the size limit")
)

// doOAuthEndpointRequest is the single HTTP core for OAuth2 token and
// revocation endpoints: client authentication (Basic/post/none), body
// encoding, redirect blocking, timeout and bounded response reading.
func doOAuthEndpointRequest(
	ctx context.Context,
	target string,
	auth *contract.OAuth2AuthDefinition,
	clientID, secret string,
	fields map[string]string,
	jsonBody bool,
	timeout time.Duration,
	maxBytes int,
) (int, []byte, error) {
	headers := map[string]string{
		"accept":     "application/json",
		"user-agent": "Owl Connect",
	}
	var requestFields *contract.OAuthTokenRequestFields
	if auth != nil {
		requestFields = auth.TokenRequestFields
	}
	var clientSecretField *contract.OAuthFieldName
	if requestFields != nil {
		clientSecretField = requestFields.ClientSecret
	}
	if clientID != "" && auth != nil {
		switch auth.TokenEndpointAuthMethod {
		case "client_secret_basic":
			credential := url.QueryEscape(clientID) + ":" + url.QueryEscape(secret)
			headers["authorization"] = "Basic " + base64.StdEncoding.EncodeToString([]byte(credential))
		case "client_secret_post":
			if name, ok := clientSecretField.Resolve("client_secret"); ok {
				fields[name] = secret
			}
		}
	}

	contentType := "application/x-www-form-urlencoded"
	var body io.Reader
	if jsonBody {
		raw, err := json.Marshal(fields)
		if err != nil {
			return 0, nil, errOAuthInvalidURL
		}
		body = bytes.NewReader(raw)
		contentType = "application/json"
	} else {
		form := url.Values{}
		for key, value := range fields {
			form.Set(key, value)
		}
		body = strings.NewReader(form.Encode())
	}

	requestCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, target, body)
	if err != nil {
		return 0, nil, errOAuthInvalidURL
	}
	request.Header.Set("content-type", contentType)
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	client := *http.DefaultClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(request)
	if err != nil {
		if requestCtx.Err() != nil {
			return 0, nil, errOAuthTimeout
		}
		return 0, nil, errOAuthTransport
	}
	defer response.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(response.Body, int64(maxBytes)+1))
	if err != nil {
		return response.StatusCode, nil, fmt.Errorf("%w: %v", errOAuthReadBody, err)
	}
	if len(raw) > maxBytes {
		return response.StatusCode, nil, fmt.Errorf("%w: %d bytes", errOAuthResponseTooLarge, len(raw))
	}

	return response.StatusCode, raw, nil
}
