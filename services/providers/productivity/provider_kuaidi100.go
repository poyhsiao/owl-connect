package productivity

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/services/contract"
	"app/services/providers"
)

const kuaidi100MCPEndpoint = "https://api.kuaidi100.com/mcp/streamable"

// kuaidi100Executor implements the Kuaidi100 MCP tool actions.
type kuaidi100Executor struct {
	client   *http.Client
	endpoint string
}

func NewKuaidi100Executor() *kuaidi100Executor {
	return &kuaidi100Executor{client: http.DefaultClient, endpoint: kuaidi100MCPEndpoint}
}

func (e *kuaidi100Executor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "Kuaidi100")
	if err != nil {
		return nil, err
	}
	toolName, args, err := kuaidi100Arguments(req.ActionID, req.Input, secret)
	if err != nil {
		return nil, err
	}

	endpoint := e.endpoint
	if !strings.Contains(endpoint, "key=") {
		if strings.Contains(endpoint, "?") {
			endpoint += "&key=" + providers.JSEncode(secret)
		} else {
			endpoint += "?key=" + providers.JSEncode(secret)
		}
	}
	out, err := providers.MCPClient{
		Client:   e.client,
		Endpoint: endpoint,
		Headers:  map[string]string{"responseFormat": "json"},
		Label:    "Kuaidi100",
	}.WithSession(ctx, func(session *mcp.ClientSession) (any, error) {
		result, callErr := session.CallTool(ctx, &mcp.CallToolParams{Name: toolName, Arguments: args})
		if callErr != nil {
			return nil, callErr
		}
		if result.IsError {
			return nil, providers.MCPToolError("Kuaidi100", toolName, result)
		}
		if result.StructuredContent != nil {
			return result.StructuredContent, nil
		}
		text := providers.MCPContentText(result)
		if text == "" {
			return map[string]any{"result": result.Content}, nil
		}
		var value any
		if json.Unmarshal([]byte(text), &value) == nil {
			if object, ok := value.(map[string]any); ok {
				return object, nil
			}
		}

		return map[string]any{"result": text}, nil
	})

	return out, providers.ProviderRedactError(err, secret)
}

func kuaidi100Arguments(actionID string, input map[string]any, secret string) (string, map[string]any, error) {
	if !strings.HasPrefix(actionID, "kuaidi100.") {
		return "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", actionID)
	}
	tool := strings.TrimPrefix(actionID, "kuaidi100.")
	args := map[string]any{"responseFormat": "json"}
	required := func(field string) (string, error) {
		value, err := providers.ProviderInputString(input, field)
		if err != nil {
			return "", err
		}
		return value, nil
	}
	optional := func(field string) {
		if value := strings.TrimSpace(providers.ProviderOptionalString(input, field)); value != "" {
			args[field] = value
		}
	}

	switch tool {
	case "query_trace":
		value, err := required("trackingNumber")
		if err != nil {
			return "", nil, err
		}
		args["kuaidiNum"] = value
		optional("phone")
	case "auto_number":
		value, err := required("trackingNumber")
		if err != nil {
			return "", nil, err
		}
		args["kuaidiNum"] = value
	case "estimate_price":
		for from, to := range map[string]string{"carrier": "kuaidicom", "senderAddress": "sendAddr", "recipientAddress": "recAddr"} {
			value, err := required(from)
			if err != nil {
				return "", nil, err
			}
			args[to] = value
		}
		weight, ok, err := providers.ProviderOptionalNumber(input, "weightKg")
		if err != nil {
			return "", nil, err
		}
		if !ok || weight <= 0 {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "weightKg must be a positive number.")
		}
		args["weight"] = fmt.Sprint(weight)
	case "order_price":
		for from, to := range map[string]string{"senderAddress": "sendManPrintAddr", "recipientAddress": "recManPrintAddr"} {
			value, err := required(from)
			if err != nil {
				return "", nil, err
			}
			args[to] = value
		}
		args["key"] = secret
		if carrier := providers.ProviderOptionalString(input, "carrier"); carrier != "" {
			args["kuaidicom"] = carrier
		}
		if weight, ok, err := providers.ProviderOptionalNumber(input, "weightKg"); err == nil && ok {
			args["weight"] = fmt.Sprint(weight)
		}
		optional("serviceType")
	case "create_order":
		for from, to := range map[string]string{"carrier": "kuaidicom", "itemName": "cargo"} {
			value, err := required(from)
			if err != nil {
				return "", nil, err
			}
			args[to] = value
		}
		sender, _ := input["sender"].(map[string]any)
		recipient, _ := input["recipient"].(map[string]any)
		if sender == nil || recipient == nil {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "sender and recipient are required.")
		}
		for from, to := range map[string]string{"name": "sendManName", "mobile": "sendManMobile", "address": "sendManPrintAddr"} {
			value, err := providers.ProviderInputString(sender, from)
			if err != nil {
				return "", nil, contract.Errorf(contract.ErrInvalidInput, "sender.%s is required.", from)
			}
			args[to] = value
		}
		for from, to := range map[string]string{"name": "recManName", "mobile": "recManMobile", "address": "recManPrintAddr"} {
			value, err := providers.ProviderInputString(recipient, from)
			if err != nil {
				return "", nil, contract.Errorf(contract.ErrInvalidInput, "recipient.%s is required.", from)
			}
			args[to] = value
		}
		if weight, ok, err := providers.ProviderOptionalNumber(input, "weightKg"); err == nil && ok {
			args["weight"] = fmt.Sprint(weight)
		}
		args["key"] = secret
		for from, to := range map[string]string{
			"payment": "payment", "pickupDay": "dayType", "pickupStartTime": "pickupStartTime",
			"pickupEndTime": "pickupEndTime", "remark": "remark",
		} {
			if value := providers.ProviderOptionalString(input, from); value != "" {
				args[to] = value
			}
		}
	case "query_order":
		value, err := required("orderId")
		if err != nil {
			return "", nil, err
		}
		args["orderId"] = value
		if include, ok := input["includeTracking"].(bool); ok {
			args["includeTrace"] = fmt.Sprint(include)
		}
		optional("phone")
		args["key"] = secret
	case "cancel_order":
		for _, field := range []string{"orderId", "reason"} {
			value, err := required(field)
			if err != nil {
				return "", nil, err
			}
			if field == "orderId" {
				args["orderId"] = value
			} else {
				args["cancelMsg"] = value
			}
		}
		args["key"] = secret
	case "estimate_time", "estimate_time_with_logistic":
		for from, to := range map[string]string{"carrier": "kuaidicom", "origin": "from", "destination": "to"} {
			value, err := required(from)
			if err != nil {
				return "", nil, err
			}
			args[to] = value
		}
		optional("orderTime")
		if tool == "estimate_time" {
			if value := providers.ProviderOptionalString(input, "productType"); value != "" {
				args["expType"] = value
			}
		} else if trajectory, ok := input["trajectory"]; ok {
			encoded, err := json.Marshal(trajectory)
			if err != nil {
				return "", nil, contract.Errorf(contract.ErrInvalidInput, "trajectory is not JSON serializable.")
			}
			args["logistic"] = string(encoded)
		}
	default:
		return "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", actionID)
	}

	return tool, args, nil
}
