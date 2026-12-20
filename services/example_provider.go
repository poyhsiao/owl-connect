package services

import (
	"context"
	"fmt"

	"app/models"
)

// ExampleProvider is the Phase 0 no_auth provider used to prove the runtime
// pipeline end to end (ADR-0007 step 6). It is listed in
// docs/provider-readiness.md as the only ready provider.
func ExampleProvider() *Provider {
	return &Provider{
		Service:     "example",
		DisplayName: "範例 Provider",
		Description: "Phase 0 示範 provider，無需憑證。",
		AuthTypes:   []models.ConnectionAuthType{models.AuthNoAuth},
		Actions: []ActionDefinition{{
			ID:          "example.echo",
			Service:     "example",
			Name:        "echo",
			Description: "Echo the input back.",
		}},
		Triggers: []TriggerDefinition{{
			ID:          "example.event",
			Service:     "example",
			Name:        "event",
			Description: "示範事件觸發：poll / webhook / 查詢。",
			Operations:  exampleTriggerOperations,
		}},
		Executor:        exampleExecutor{},
		TriggerExecutor: exampleTriggerExecutor{},
		Proxy:           NewHTTPProxyExecutor(),
	}
}

var exampleTriggerOperations = []models.TriggerOperation{
	models.TriggerOptions,
	models.TriggerRead,
	models.TriggerReconcile,
	models.TriggerReceive,
	models.TriggerResource,
}

type exampleExecutor struct{}

func (exampleExecutor) Execute(_ context.Context, req ExecuteRequest) (any, error) {
	return map[string]any{
		"echo":       req.Input,
		"action":     req.ActionID,
		"connection": req.ConnectionName,
	}, nil
}

type exampleTriggerExecutor struct{}

func (exampleTriggerExecutor) Execute(_ context.Context, req TriggerExecuteRequest) (any, error) {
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
		return map[string]any{"trigger": req.TriggerID, "operations": exampleTriggerOperations}, nil
	default:
		return nil, runtimeErr(ErrTriggerOperationNotFound, "Trigger operation %q is not supported.", req.Operation)
	}
}
