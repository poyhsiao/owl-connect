// Package owl is the Go SDK for the /v1 runtime API.
package owl

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Client calls the /v1 runtime API with one Workspace Runtime Token.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

// New returns a client for baseURL authenticating with token.
func New(baseURL, token string) *Client {
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), token: token, http: http.DefaultClient}
}

// Provider is one runtime catalog provider.
type Provider struct {
	Service     string   `json:"service"`
	DisplayName string   `json:"displayName"`
	Description string   `json:"description,omitempty"`
	AuthTypes   []string `json:"authTypes"`
	Actions     []Action `json:"actions,omitempty"`
}

// Action is one executable provider action.
type Action struct {
	ID             string         `json:"id"`
	Service        string         `json:"service"`
	Name           string         `json:"name"`
	Description    string         `json:"description,omitempty"`
	OperationType  string         `json:"operationType,omitempty"`
	RequiredScopes []string       `json:"requiredScopes,omitempty"`
	InputSchema    map[string]any `json:"inputSchema,omitempty"`
	OutputSchema   map[string]any `json:"outputSchema,omitempty"`
}

// Execution is one action result: the HTTP status and the raw JSON body the
// runtime returned.
type Execution struct {
	Status int
	Body   json.RawMessage
}

// Error is a non-2xx answer from the runtime API.
type Error struct {
	StatusCode int
	Code       string
	Message    string
}

func (e *Error) Error() string {
	return fmt.Sprintf("owl: %s (%s, HTTP %d)", e.Message, e.Code, e.StatusCode)
}

// Providers lists the migrated providers visible to the token's workspace.
func (c *Client) Providers(ctx context.Context) ([]Provider, error) {
	var providers []Provider
	_, err := c.request(ctx, http.MethodGet, "/v1/providers", nil, &providers)

	return providers, err
}

// Provider reads one provider by service name.
func (c *Client) Provider(ctx context.Context, service string) (Provider, error) {
	var provider Provider
	_, err := c.request(ctx, http.MethodGet, "/v1/providers/"+url.PathEscape(service), nil, &provider)

	return provider, err
}

// Actions lists the executable actions of the migrated providers.
func (c *Client) Actions(ctx context.Context) ([]Action, error) {
	var actions []Action
	_, err := c.request(ctx, http.MethodGet, "/v1/actions", nil, &actions)

	return actions, err
}

// Execute runs one action in the token's workspace. connection may be empty
// for the default connection, and input may be nil.
func (c *Client) Execute(ctx context.Context, actionID, connection string, input map[string]any) (Execution, error) {
	payload := map[string]any{}
	if connection != "" {
		payload["connection"] = connection
	}
	if input != nil {
		payload["input"] = input
	}
	var body json.RawMessage
	status, err := c.request(ctx, http.MethodPost, "/v1/actions/"+url.PathEscape(actionID), payload, &body)

	return Execution{Status: status, Body: body}, err
}

func (c *Client) request(ctx context.Context, method, path string, body, out any) (int, error) {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		reader = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return 0, err
	}
	request.Header.Set("Accept", "application/json")
	if c.token != "" {
		request.Header.Set("Authorization", "Bearer "+c.token)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.http.Do(request)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		return response.StatusCode, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return response.StatusCode, apiError(response.StatusCode, data)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return response.StatusCode, fmt.Errorf("owl: decode %s %s: %w", method, path, err)
		}
	}

	return response.StatusCode, nil
}

func apiError(status int, body []byte) error {
	var payload struct {
		ErrorCode string `json:"errorCode"`
		Error     string `json:"error"`
	}
	if err := json.Unmarshal(body, &payload); err != nil || payload.ErrorCode == "" {
		return &Error{StatusCode: status, Code: "http_error", Message: strings.TrimSpace(string(body))}
	}

	return &Error{StatusCode: status, Code: payload.ErrorCode, Message: payload.Error}
}
