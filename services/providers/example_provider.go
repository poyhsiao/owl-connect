package providers

import (
	"context"
	"fmt"

	"app/models"
	"app/services/contract"
)

// ExampleProvider is the Phase 0 no_auth provider used to prove the runtime
// pipeline end to end (ADR-0007 step 6). It is listed in
// docs/provider-readiness.md as the only ready provider.
func ExampleProvider() *contract.Provider {
	return &contract.Provider{
		Service:     "example",
		DisplayName: "範例 Provider",
		Description: "Phase 0 示範 provider，無需憑證。",
		AuthTypes:   []models.ConnectionAuthType{models.AuthNoAuth},
		Auth:        []contract.AuthSetup{{Type: models.AuthNoAuth}},
		Actions: []contract.ActionDefinition{{
			ID:                  "example.echo",
			Service:             "example",
			Name:                "echo",
			Description:         "Echo the input back.",
			ProviderPermissions: []string{},
		}},
		Triggers: []contract.TriggerDefinition{{
			ID:          "example.event",
			Service:     "example",
			Name:        "event",
			Description: "示範事件觸發：poll / webhook / 查詢。",
			Operations:  ExampleTriggerOperations,
		}},
		Executor:        ExampleExecutor{},
		TriggerExecutor: ExampleTriggerExecutor{},
		Proxy:           NewHTTPProxyExecutor(),
	}
}

var ExampleTriggerOperations = []models.TriggerOperation{
	models.TriggerOptions,
	models.TriggerRead,
	models.TriggerReconcile,
	models.TriggerReceive,
	models.TriggerResource,
}

type ExampleExecutor struct{}

func (ExampleExecutor) Execute(_ context.Context, req contract.ExecuteRequest) (any, error) {
	return map[string]any{
		"echo":       req.Input,
		"action":     req.ActionID,
		"connection": req.ConnectionName,
	}, nil
}

type ExampleTriggerExecutor struct{}

func (ExampleTriggerExecutor) Execute(_ context.Context, req contract.TriggerExecuteRequest) (any, error) {
	switch req.Operation {
	case models.TriggerReceive:
		return map[string]any{"trigger": req.TriggerID, "received": req.Input}, nil
	case models.TriggerRead, models.TriggerReconcile:
		count := 1
		if v, ok := req.Input["count"].(float64); ok && v > 1 && v <= 200 {
			count = int(v)
		}
		events := make([]any, 0, count)
		for i := 1; i <= count; i++ {
			events = append(events, map[string]any{
				"id":     fmt.Sprintf("evt-%d", i),
				"cursor": fmt.Sprintf("cursor-%d", i),
			})
		}
		return map[string]any{
			"events":     events,
			"nextCursor": fmt.Sprintf("cursor-%d", count),
			"trigger":    req.TriggerID,
		}, nil
	case models.TriggerOptions, models.TriggerResource:
		return map[string]any{"trigger": req.TriggerID, "operations": ExampleTriggerOperations}, nil
	default:
		return nil, contract.Errorf(contract.ErrTriggerOperationNotFound, "Trigger operation %q is not supported.", req.Operation)
	}
}
