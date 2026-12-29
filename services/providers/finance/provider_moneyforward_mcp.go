package finance

import (
	"context"
	"net/http"
	"regexp"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const moneyforwardMcpEndpoint = "https://beta.mcp.developers.biz.moneyforward.com/mcp/ca/v3"

var moneyforwardOfficeCodePattern = regexp.MustCompile(`^[0-9]{4}-[0-9]{4}$`)

type moneyforwardTool struct {
	name               string
	toolName           string
	isWrite            bool
	requiresOfficeCode bool
}

var moneyforwardTools = []moneyforwardTool{
	{"en_ja_dictionary", "mfc_ca_en_ja_dictionary", false, false},
	{"get_accessible_offices", "mfc_ca_getAccessibleOffices", false, false},
	{"get_accounts", "mfc_ca_getAccounts", false, true},
	{"get_connected_accounts", "mfc_ca_getConnectedAccounts", false, true},
	{"get_departments", "mfc_ca_getDepartments", false, true},
	{"get_journal_by_id", "mfc_ca_getJournalById", false, true},
	{"get_journals", "mfc_ca_getJournals", false, true},
	{"get_reports_transition_balance_sheet", "mfc_ca_getReportsTransitionBalanceSheet", false, true},
	{"get_reports_transition_profit_loss", "mfc_ca_getReportsTransitionProfitLoss", false, true},
	{"get_reports_trial_balance_balance_sheet", "mfc_ca_getReportsTrialBalanceBalanceSheet", false, true},
	{"get_reports_trial_balance_profit_loss", "mfc_ca_getReportsTrialBalanceProfitLoss", false, true},
	{"get_sub_accounts", "mfc_ca_getSubAccounts", false, true},
	{"get_taxes", "mfc_ca_getTaxes", false, true},
	{"get_term_settings", "mfc_ca_getTermSettings", false, true},
	{"get_trade_partners", "mfc_ca_getTradePartners", false, true},
	{"get_transactions", "mfc_ca_getTransactions", false, true},
	{"post_journals", "mfc_ca_postJournals", true, true},
	{"post_trade_partners", "mfc_ca_postTradePartners", true, true},
	{"post_transaction_journalize", "mfc_ca_postTransactionJournalize", true, true},
	{"post_transactions", "mfc_ca_postTransactions", true, true},
	{"put_journals", "mfc_ca_putJournals", true, true},
}

var moneyforwardToolByName = func() map[string]moneyforwardTool {
	out := make(map[string]moneyforwardTool, len(moneyforwardTools))
	for _, entry := range moneyforwardTools {
		out[entry.name] = entry
	}
	return out
}()

type moneyforwardMcpExecutor struct {
	client   *http.Client
	endpoint string
}

func NewMoneyforwardMcpExecutor() *moneyforwardMcpExecutor {
	return &moneyforwardMcpExecutor{client: http.DefaultClient, endpoint: moneyforwardMcpEndpoint}
}

func (e *moneyforwardMcpExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, _, err := providers.ResolveAPIKeySecret(req.Credentials, "Money Forward MCP", providers.APIKeyHeader("Mf-API-Key", ""))
	if err != nil {
		return nil, err
	}

	if req.ActionID == "moneyforward_mcp.list_tools" {
		return e.withSession(ctx, auth.HeaderValue, func(session *mcp.ClientSession) (any, error) {
			result, err := session.ListTools(ctx, nil)
			if err != nil {
				return nil, err
			}
			tools := make([]any, 0, len(result.Tools))
			for _, tool := range result.Tools {
				summary := map[string]any{"name": tool.Name, "inputSchema": tool.InputSchema}
				if tool.Description != "" {
					summary["description"] = tool.Description
				}
				tools = append(tools, summary)
			}
			return map[string]any{"tools": tools}, nil
		})
	}

	if req.ActionID == "moneyforward_mcp.current_office" {
		officeCode := providers.ProviderOptionalString(req.Input, "office_code")
		if !moneyforwardOfficeCodePattern.MatchString(officeCode) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "office_code is required in the form XXXX-XXXX.")
		}
		return e.withSession(ctx, auth.HeaderValue, func(session *mcp.ClientSession) (any, error) {
			return moneyforwardCallTool(ctx, session, "mfc_ca_currentOffice", map[string]any{"office_code": officeCode})
		})
	}

	entry, ok := moneyforwardToolByName[strings.TrimPrefix(req.ActionID, "moneyforward_mcp.")]
	if !ok || "moneyforward_mcp."+entry.name != req.ActionID {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	arguments := make(map[string]any, len(req.Input))
	for key, value := range req.Input {
		if value != nil {
			arguments[key] = value
		}
	}
	if entry.requiresOfficeCode {
		officeCode := providers.ProviderOptionalString(arguments, "office_code")
		if !moneyforwardOfficeCodePattern.MatchString(officeCode) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "office_code is required in the form XXXX-XXXX.")
		}
	}
	expectedName := providers.ProviderOptionalString(arguments, "expected_office_name")
	if entry.isWrite {
		if expectedName == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "expected_office_name is required for Money Forward writes.")
		}
	}
	delete(arguments, "expected_office_name")

	return e.withSession(ctx, auth.HeaderValue, func(session *mcp.ClientSession) (any, error) {
		if entry.isWrite {
			office, err := moneyforwardCallTool(ctx, session, "mfc_ca_currentOffice", map[string]any{
				"office_code": providers.ProviderOptionalString(req.Input, "office_code"),
			})
			if err != nil {
				return nil, err
			}
			record, ok := office.(map[string]any)
			if !ok || providers.ProviderOptionalString(record, "code") != providers.ProviderOptionalString(req.Input, "office_code") ||
				providers.ProviderOptionalString(record, "name") == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "Money Forward did not confirm the target office; nothing was written.")
			}
			if moneyforwardCanonicalOfficeName(providers.ProviderOptionalString(record, "name")) != moneyforwardCanonicalOfficeName(expectedName) {
				return nil, contract.Errorf(contract.ErrInvalidInput, "Office name mismatch: nothing was written.")
			}
		}
		return moneyforwardCallTool(ctx, session, entry.toolName, arguments)
	})
}

func (e *moneyforwardMcpExecutor) withSession(
	ctx context.Context,
	apiKey string,
	run func(*mcp.ClientSession) (any, error),
) (any, error) {
	return providers.MCPClient{
		Client:   e.client,
		Endpoint: e.endpoint,
		Headers:  map[string]string{"mf-api-key": apiKey},
		Label:    "Money Forward MCP",
	}.WithSession(ctx, run)
}

func moneyforwardCanonicalOfficeName(name string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(name)), " "))
}

func moneyforwardCallTool(ctx context.Context, session *mcp.ClientSession, toolName string, arguments map[string]any) (any, error) {
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
	if err != nil {
		return nil, err
	}
	if result.IsError {
		message := providers.MCPContentText(result)
		if strings.HasPrefix(message, "MCP error -32601:") || strings.HasPrefix(message, "MCP error -32602:") ||
			strings.HasPrefix(message, "Input validation error") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Money Forward MCP tool %s rejected the input: %s", toolName, message)
		}
		return nil, providers.MCPToolError("Money Forward MCP", toolName, result)
	}
	if result.StructuredContent != nil {
		return result.StructuredContent, nil
	}
	return map[string]any{"content": providers.MCPContentText(result)}, nil
}
