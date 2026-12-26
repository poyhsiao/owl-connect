package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const pkulawDefaultBaseURL = "https://apim-gateway.pkulaw.com"

var pkulawServerPaths = map[string]struct {
	path        string
	displayName string
}{
	"law-aggregate":      {"/mcp-law-agg/1.0.0/mcp", "法律智能檢索"},
	"law-keyword":        {"/mcp-law/mcp", "檢索法律法規-關鍵詞"},
	"law-semantic":       {"/mcp-law-search-service/mcp", "檢索法律法規-語義"},
	"case-keyword":       {"/mcp-case/mcp", "檢索司法案例-關鍵詞"},
	"case-semantic":      {"/mcp-case-search-service/mcp", "檢索司法案例-語義"},
	"case-number":        {"/case_number_recognition/mcp", "案號識別與溯源"},
	"law-recognition":    {"/law_recognition/mcp", "法條識別與溯源"},
	"fatiao":             {"/mcp-fatiao/mcp", "精準查找法條-關鍵詞"},
	"doc-link":           {"/add-doc-link/mcp", "法宝超鏈"},
	"citation-validator": {"/pku_citation_validator/mcp", "修正生成幻覺-法條"},
}

type pkulawExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPkulawExecutor() *pkulawExecutor {
	return &pkulawExecutor{client: http.DefaultClient, baseURL: pkulawDefaultBaseURL}
}

type pkulawCredential struct {
	APIKey   string `json:"apiKey"`
	Metadata struct {
		AvailableServers []string `json:"availableServers"`
	} `json:"metadata"`
}

func (e *pkulawExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential pkulawCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The PKULaw Connection credential needs an apiKey.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	aggregate := false
	for _, server := range credential.Metadata.AvailableServers {
		if server == "law-aggregate" {
			aggregate = true
			break
		}
	}

	var serverID, toolName string
	var arguments map[string]any
	switch req.ActionID {
	case "pkulaw.list_tools":
		serverID, _ = input["serverId"].(string)
		if _, ok := pkulawServerPaths[serverID]; !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "serverId is invalid.")
		}
	case "pkulaw.call_tool":
		serverID, _ = input["serverId"].(string)
		if _, ok := pkulawServerPaths[serverID]; !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "serverId is invalid.")
		}
		name, err := providers.ProviderInputString(input, "toolName")
		if err != nil {
			return nil, err
		}
		toolName = name
		if args, ok, err := providers.ProviderObject(input, "arguments"); err != nil {
			return nil, err
		} else if ok {
			arguments = args
		}
		if arguments == nil {
			arguments = map[string]any{}
		}
	case "pkulaw.search_law_articles":
		query, err := providers.ProviderInputString(input, "query")
		if err != nil {
			return nil, err
		}
		serverID, toolName = "law-semantic", "search_article"
		arguments = map[string]any{"text": strings.TrimSpace(query)}
		if aggregate {
			serverID = "law-aggregate"
			arguments = map[string]any{"query": strings.TrimSpace(query)}
		}
	case "pkulaw.get_law_article":
		title, err := providers.ProviderInputString(input, "title")
		if err != nil {
			return nil, err
		}
		number, err := providers.ProviderInputString(input, "number")
		if err != nil {
			return nil, err
		}
		serverID, toolName = "law-semantic", "get_article"
		if aggregate {
			serverID = "law-aggregate"
		}
		arguments = map[string]any{"title": strings.TrimSpace(title), "number": strings.TrimSpace(number)}
	case "pkulaw.search_laws":
		fields, err := pkulawSearchFields(input)
		if err != nil {
			return nil, err
		}
		serverID, toolName = "law-keyword", "get_law_list"
		arguments = map[string]any{"lawInput": map[string]any{"Title": fields["title"], "Fulltext": fields["fulltext"]}}
		if aggregate {
			serverID = "law-aggregate"
			arguments = fields
		}
	case "pkulaw.search_cases":
		text, err := providers.ProviderInputString(input, "text")
		if err != nil {
			return nil, err
		}
		serverID, toolName = "case-semantic", "search_case"
		if aggregate {
			serverID = "law-aggregate"
		}
		arguments = map[string]any{"text": strings.TrimSpace(text)}
	case "pkulaw.search_case_documents":
		fields, err := pkulawSearchFields(input)
		if err != nil {
			return nil, err
		}
		serverID, toolName = "case-keyword", "get_case_list"
		arguments = map[string]any{"caseInput": map[string]any{"Title": fields["title"], "Fulltext": fields["fulltext"]}}
		if aggregate {
			serverID = "law-aggregate"
			arguments = fields
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	server := pkulawServerPaths[serverID]
	endpoint := strings.TrimRight(e.baseURL, "/") + server.path
	client := providers.MCPClient{
		Client:   e.client,
		Endpoint: endpoint,
		Headers:  map[string]string{"authorization": "Bearer " + secret},
		Label:    "PKULaw",
		Timeout:  60 * time.Second,
	}
	run := func(session *mcp.ClientSession) (any, error) {
		tools, err := session.ListTools(ctx, nil)
		if err != nil {
			return nil, err
		}
		if req.ActionID == "pkulaw.list_tools" {
			out := make([]any, 0, len(tools.Tools))
			for _, tool := range tools.Tools {
				out = append(out, map[string]any{
					"name":        tool.Name,
					"description": tool.Description,
					"annotations": tool.Annotations,
					"inputSchema": tool.InputSchema,
				})
			}
			return map[string]any{"serverId": serverID, "displayName": server.displayName, "tools": out}, nil
		}
		var found *mcp.Tool
		for _, tool := range tools.Tools {
			if tool.Name == toolName {
				found = tool
				break
			}
		}
		if found == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "PKULaw MCP tool %s is not exposed by %s.", toolName, serverID)
		}
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
		if err != nil {
			return nil, err
		}
		if result.IsError {
			return nil, providers.MCPToolError("PKULaw", toolName, result)
		}
		return pkulawShapeResult(req.ActionID, result)
	}
	out, err := client.WithSession(ctx, run)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return out, nil
}

func pkulawSearchFields(input map[string]any) (map[string]any, error) {
	fields := map[string]any{}
	for _, key := range []string{"title", "fulltext"} {
		if value := strings.TrimSpace(providers.ProviderOptionalString(input, key)); value != "" {
			fields[key] = value
		}
	}
	if len(fields) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "title or fulltext is required.")
	}
	return fields, nil
}

func pkulawShapeResult(action string, result *mcp.CallToolResult) (any, error) {
	payload := pkulawParseContent(result)
	if action == "pkulaw.call_tool" {
		if result.StructuredContent != nil {
			return map[string]any{"result": result.StructuredContent}, nil
		}
		return map[string]any{"result": payload}, nil
	}
	switch action {
	case "pkulaw.search_law_articles":
		return map[string]any{"articles": pkulawCollection(payload, "articles")}, nil
	case "pkulaw.get_law_article":
		return map[string]any{"article": pkulawRecord(payload, "article")}, nil
	case "pkulaw.search_laws":
		return map[string]any{"laws": pkulawCollection(payload, "laws")}, nil
	default:
		return map[string]any{"cases": pkulawCollection(payload, "cases")}, nil
	}
}

func pkulawParseContent(result *mcp.CallToolResult) any {
	if result == nil || len(result.Content) == 0 {
		return result.StructuredContent
	}
	for _, item := range result.Content {
		if text, ok := item.(*mcp.TextContent); ok && text.Text != "" {
			var value any
			if err := json.Unmarshal([]byte(text.Text), &value); err == nil {
				return value
			}
			return text.Text
		}
	}
	return result.StructuredContent
}

func pkulawCollection(payload any, preferred string) []any {
	if items, ok := payload.([]any); ok {
		return items
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return []any{}
	}
	for _, key := range []string{preferred, "data", "Data", "results", "items", "result"} {
		if items, ok := record[key].([]any); ok {
			return items
		}
	}
	if _, hasMessage := record["Message"]; hasMessage {
		return []any{}
	}
	if _, hasMessage := record["message"]; hasMessage {
		return []any{}
	}
	if _, isContent := record["content"].([]any); isContent {
		return []any{}
	}
	return []any{record}
}

func pkulawRecord(payload any, preferred string) map[string]any {
	record, ok := payload.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	for _, key := range []string{preferred, "data", "result"} {
		if nested, ok := record[key].(map[string]any); ok {
			return nested
		}
	}
	if _, isContent := record["content"].([]any); isContent {
		return map[string]any{}
	}
	return record
}
