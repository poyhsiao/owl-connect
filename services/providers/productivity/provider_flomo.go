package productivity

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const flomoMcpEndpoint = "https://flomoapp.com/mcp"

var flomoToolNames = map[string]string{
	"create_memo":      "memo_create",
	"memo_update":      "memo_update",
	"memo_search":      "memo_search",
	"memo_batch_get":   "memo_batch_get",
	"memo_recommended": "memo_recommended",
	"tag_tree":         "tag_tree",
	"tag_search":       "tag_search",
	"tag_rename":       "tag_rename",
	"memory_user":      "memory_user",
	"memory_context":   "memory_context",
	"get_daily_review": "get_daily_review",
	"get_format_guide": "get_format_guide",
	"get_tag_guide":    "get_tag_guide",
}

type flomoCredential struct {
	Token  string `json:"token"`
	APIKey string `json:"apiKey"`
}

type flomoExecutor struct {
	client      *http.Client
	endpoint    string
	webhookHost string
}

func NewFlomoExecutor() *flomoExecutor {
	return &flomoExecutor{client: http.DefaultClient, endpoint: flomoMcpEndpoint}
}

func (e *flomoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readFlomoCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	action := strings.TrimPrefix(req.ActionID, "flomo.")
	toolName, ok := flomoToolNames[action]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if credential.Token == "" {
		if action != "create_memo" {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "The flomo Connection needs a custom_credential token for %s.", action)
		}
		webhook, err := parseFlomoWebhookURL(credential.APIKey)
		if err != nil {
			return nil, err
		}
		if e.webhookHost != "" {
			parsed, _ := url.Parse(webhook)
			parsed.Scheme, parsed.Host = "http", e.webhookHost
			webhook = parsed.String()
		}
		content, err := providers.ProviderInputString(req.Input, "content")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"content": content}
		if req.Input["contentType"] == "markdown" || req.Input["format"] == "markdown" {
			body["content_type"] = "markdown"
		}
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method: http.MethodPost,
			URL:    webhook,
			Body:   body,
		})
		if err != nil {
			return nil, providers.ProviderRedactError(err, credential.APIKey)
		}
		if status < 200 || status >= 300 {
			message := providers.ProviderErrorDetail(raw, status)
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, fmt.Sprintf("flomo webhook request failed with HTTP %d: %s", status, message)), credential.APIKey)
		}
		return providers.ProviderJSONValue(raw)
	}

	arguments := flomoToolArguments(action, req.Input)
	out, err := providers.MCPClient{
		Client:   e.client,
		Endpoint: e.endpoint,
		Headers:  map[string]string{"Authorization": "Bearer " + credential.Token},
		Label:    "flomo MCP",
	}.WithSession(ctx, func(session *mcp.ClientSession) (any, error) {
		return flomoCallTool(ctx, session, toolName, arguments)
	})

	return out, providers.ProviderRedactError(err, credential.Token)
}

func flomoCallTool(ctx context.Context, session *mcp.ClientSession, toolName string, arguments map[string]any) (any, error) {
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
	if err != nil {
		return nil, err
	}
	if result.IsError {
		return nil, providers.MCPToolError("flomo MCP", toolName, result)
	}
	if result.StructuredContent != nil {
		return result.StructuredContent, nil
	}

	return result, nil
}

func readFlomoCredential(raw string) (flomoCredential, error) {
	var credential flomoCredential
	if strings.TrimSpace(raw) == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The flomo Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(raw), &credential); err != nil {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The flomo Connection credential must be a JSON object.")
	}
	credential.Token = strings.TrimSpace(credential.Token)
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	if credential.Token == "" && credential.APIKey == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The flomo Connection needs a token or an apiKey webhook URL.")
	}

	return credential, nil
}

func parseFlomoWebhookURL(value string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Scheme != "https" || parsed.Host != "flomoapp.com" ||
		!strings.HasPrefix(parsed.Path, "/iwh/") || len(parsed.Path) <= len("/iwh/") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "flomo incoming webhook URL must start with https://flomoapp.com/iwh/")
	}

	return parsed.String(), nil
}

func flomoToolArguments(action string, input map[string]any) map[string]any {
	arguments := make(map[string]any, len(input))
	for key, value := range input {
		if key != "contentType" {
			arguments[key] = value
		}
	}
	if action == "create_memo" && input["format"] == nil && input["contentType"] == "markdown" {
		arguments["format"] = "markdown"
	}

	return arguments
}
