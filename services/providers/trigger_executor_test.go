package providers

import (
	"context"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
)

type decodingTestSource struct {
	contract.TriggerSource
	decodes int
	err     error
}

func (s *decodingTestSource) Kind() string { return "test" }

func (s *decodingTestSource) DecodeReceive(payload map[string]any) (string, map[string]any, error) {
	s.decodes++
	if s.err != nil {
		return "", nil, s.err
	}
	id, _ := payload["deliveryId"].(string)
	return "dedupe:" + id, map[string]any{"decoded": payload}, nil
}

func TestTriggerExecutorReceiveDelegatesPayloadDecodingToSource(t *testing.T) {
	source := &decodingTestSource{}
	executor := &TriggerExecutor{
		Service:   "test",
		TriggerID: "test.on_event",
		Source:    source,
	}

	result, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "test.on_event",
		Operation: models.TriggerReceive,
		Input: map[string]any{
			"config":        map[string]any{"sourceId": "src-1"},
			"eventSourceId": "src-1",
			"rawBody":       `{"deliveryId":"d1","body":{"x":1}}`,
		},
	})
	if err != nil {
		t.Fatalf("receive: %v", err)
	}
	outcome := result.(map[string]any)
	if outcome["outcome"] != "event" || outcome["dedupeKey"] != "dedupe:d1" || source.decodes != 1 {
		t.Fatalf("outcome = %+v, decodes = %d", outcome, source.decodes)
	}
	decoded, ok := outcome["outputs"].(map[string]any)["decoded"].(map[string]any)
	if !ok || decoded["deliveryId"] != "d1" {
		t.Fatalf("decoded payload = %+v", outcome["outputs"])
	}

	source.decodes = 0
	wrongSource, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "test.on_event",
		Operation: models.TriggerReceive,
		Input: map[string]any{
			"config":        map[string]any{"sourceId": "src-1"},
			"eventSourceId": "src-2",
			"payload":       map[string]any{"deliveryId": "d1"},
		},
	})
	if err != nil || wrongSource.(map[string]any)["status"] != 404 || source.decodes != 0 {
		t.Fatalf("wrong source = %+v err = %v decodes = %d", wrongSource, err, source.decodes)
	}

	source.err = contract.Errorf(contract.ErrInvalidInput, "Invalid shared test event.")
	_, err = executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "test.on_event",
		Operation: models.TriggerReceive,
		Input:     map[string]any{"payload": map[string]any{"deliveryId": "d1"}},
	})
	if err == nil || !strings.Contains(err.Error(), "Invalid shared test event.") {
		t.Fatalf("decoder error = %v", err)
	}
}

func TestTriggerExecutorReceiveWithoutSourceDecoderKeepsSharedProtocol(t *testing.T) {
	executor := &TriggerExecutor{
		Service:   "test",
		TriggerID: "test.on_event",
		Source:    noDecoderTestSource{},
	}
	_, err := executor.Execute(context.Background(), contract.TriggerExecuteRequest{
		TriggerID: "test.on_event",
		Operation: models.TriggerReceive,
		Input:     map[string]any{"payload": map[string]any{"deliveryId": "d1", "body": map[string]any{}}},
	})
	if err == nil || !strings.Contains(err.Error(), "no shared event source decoder") {
		t.Fatalf("expected missing decoder error, got %v", err)
	}
}

type noDecoderTestSource struct {
	contract.TriggerSource
}

func (noDecoderTestSource) Kind() string { return "test" }
