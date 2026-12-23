package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	agentearthBaseURL        = "https://agentearth.ai/agent-api/v1/tool"
	agentearthExecuteTimeout = 5 * time.Minute
)

var agentearthEndpoints = map[string]string{
	"get_account":     "account",
	"recommend_tools": "recommend",
	"list_tools":      "list",
	"get_tool_detail": "detail",
	"execute_tool":    "execute",
}

// agentearthExecutor implements AgentEarth tool discovery and execution.
type agentearthExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAgentearthExecutor() *agentearthExecutor {
	return &agentearthExecutor{client: http.DefaultClient, baseURL: agentearthBaseURL}
}

func (e *agentearthExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	name := strings.TrimPrefix(req.ActionID, "agentearth.")
	endpoint, ok := agentearthEndpoints[name]
	if !ok || !strings.HasPrefix(req.ActionID, "agentearth.") {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "AgentEarth", providers.APIKeyHeader("X-Api-Key", ""))
	if err != nil {
		return nil, err
	}

	execute := name == "execute_tool"
	post := execute || name == "recommend_tools"
	query := url.Values{}
	switch {
	case execute:
		toolURL, err := providers.ProviderInputString(req.Input, "tool_url")
		if err != nil {
			return nil, err
		}
		query, err = agentearthExecutionQuery(toolURL)
		if err != nil {
			return nil, err
		}
	case !post:
		for key, value := range req.Input {
			if text, ok := agentearthQueryValue(value); ok {
				query.Set(key, text)
			}
		}
	}

	target := e.baseURL + "/" + endpoint
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}

	var body any
	if execute {
		params, _ := req.Input["params"].(map[string]any)
		if params == nil {
			params = map[string]any{}
		}
		body = map[string]any{"params": params}
	} else if post {
		body = req.Input
	}

	call := providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
		Body:   body,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
			"accept":        "application/json",
			"content-type":  "application/json",
		},
	}
	if post {
		call.Method = http.MethodPost
	}
	if execute {
		call.Timeout = agentearthExecuteTimeout
	}

	raw, status, err := providers.DoProviderCall(ctx, agentearthClient(e.client), call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}

	payload, _ := providers.ProviderJSONValue(raw)
	envelope, _ := payload.(map[string]any)
	success := false
	if code, ok := agentearthNumber(envelope["error_no"]); ok && code == 0 {
		success = true
	}
	if status < 200 || status >= 300 || !success {
		message := ""
		if envelope != nil {
			if text, ok := envelope["error_msg"].(string); ok {
				message = text
			}
		}
		if message == "" {
			message = fmt.Sprintf("HTTP %d; invalid or unsuccessful response", status)
		}
		message = providers.ProviderRedactKey(message, auth.HeaderValue)
		if status >= 200 && status < 300 {
			status = http.StatusBadGateway
		}
		return nil, providers.ProviderStatusError(status, message)
	}

	return envelope, nil
}

// agentearthExecutionQuery validates a discovered execution URL and returns its
// query so the request reaches the same tool without trusting the caller's host.
func agentearthExecutionQuery(value string) (url.Values, error) {
	parsed, err := url.Parse(value)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "tool_url must be an AgentEarth execution URL.")
	}
	if parsed.Scheme != "https" || parsed.Host != "agentearth.ai" || parsed.Path != "/agent-api/v1/tool/execute" ||
		parsed.User != nil || parsed.Fragment != "" || parsed.RawFragment != "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "tool_url must use the official AgentEarth HTTPS execution endpoint without credentials or fragments.")
	}

	return parsed.Query(), nil
}

func agentearthClient(client *http.Client) *http.Client {
	if client == nil {
		client = http.DefaultClient
	}
	redirect := *client
	redirect.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}

	return &redirect
}

func agentearthNumber(value any) (float64, bool) {
	switch number := value.(type) {
	case float64:
		return number, true
	case int:
		return float64(number), true
	case json.Number:
		parsed, err := number.Float64()
		return parsed, err == nil
	default:
		return 0, false
	}
}

func agentearthQueryValue(value any) (string, bool) {
	switch typed := value.(type) {
	case nil:
		return "null", true
	case string:
		return typed, true
	case bool:
		return strconv.FormatBool(typed), true
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	case int:
		return strconv.Itoa(typed), true
	case json.Number:
		return typed.String(), true
	default:
		return fmt.Sprint(typed), true
	}
}

// agentearthProxy forwards caller requests to the AgentEarth tool API with the
// connection's key, reusing the bounded generic proxy.
type agentearthProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewAgentearthProxy() *agentearthProxy {
	return &agentearthProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "X-Api-Key", apiKey
			},
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json", "content-type": "application/json"}
			},
		},
	}
}

func (p *agentearthProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "AgentEarth")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": agentearthBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The AgentEarth Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
