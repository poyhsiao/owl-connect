package providers

import (
	"context"
	"testing"
	"time"

	"app/services/contract"
)

type minimalTestSource struct{}

func (minimalTestSource) Kind() string          { return "minimal" }
func (minimalTestSource) MaximumBodyBytes() int { return 64 * 1024 }
func (minimalTestSource) Managed() bool         { return false }
func (minimalTestSource) Initialize(map[string]any, string) (contract.TriggerSourceConfiguration, error) {
	return contract.TriggerSourceConfiguration{}, nil
}
func (minimalTestSource) Update(contract.TriggerSourceConfiguration, map[string]any) (contract.TriggerSourceConfiguration, error) {
	return contract.TriggerSourceConfiguration{}, nil
}
func (minimalTestSource) View(contract.TriggerSourceConfiguration, time.Time) map[string]any {
	return map[string]any{}
}
func (minimalTestSource) Ready(contract.TriggerSourceConfiguration, time.Time) bool { return true }
func (minimalTestSource) Receive(context.Context, contract.TriggerSourceConfiguration, []byte, map[string]string, time.Time, contract.TriggerSourceHooks) (contract.TriggerSourceReceiveResult, error) {
	return contract.TriggerSourceReceiveResult{}, nil
}
func (minimalTestSource) Matches(map[string]any, contract.TriggerSourceEvent) bool { return true }

type resourceTestSource struct {
	minimalTestSource
	subscriptions []contract.TriggerResourceSubscription
}

func (s resourceTestSource) Resources(contract.TriggerSourceConfiguration, map[string]any, string) ([]contract.TriggerResourceSubscription, error) {
	return s.subscriptions, nil
}

func TestExecuteTriggerSourcePrepareUsesOptionalResourceProvider(t *testing.T) {
	source := contract.TriggerSourceConfiguration{
		Identity:   "acct-1",
		EventTypes: []string{"item.created"},
		Config:     map[string]any{},
		State:      map[string]any{},
	}
	request := map[string]any{
		"action":      "prepare",
		"source":      source,
		"config":      map[string]any{"eventTypes": []any{"item.created"}},
		"endpointUrl": "https://example.test/hook",
	}

	cases := []struct {
		name     string
		source   contract.TriggerSource
		wantKeys []string
	}{
		{name: "without resource provider", source: minimalTestSource{}, wantKeys: []string{}},
		{name: "with resource provider", source: resourceTestSource{subscriptions: []contract.TriggerResourceSubscription{{Key: "topic:item.created"}}}, wantKeys: []string{"topic:item.created"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := ExecuteTriggerSourceOperation(context.Background(), tc.source, request, "acct-1", time.Unix(1700000000, 0), contract.TriggerSourceHooks{})
			if err != nil {
				t.Fatalf("prepare: %v", err)
			}
			subscriptions, ok := result.(map[string]any)["subscriptions"].([]contract.TriggerResourceSubscription)
			if !ok || subscriptions == nil || len(subscriptions) != len(tc.wantKeys) {
				t.Fatalf("subscriptions = %#v", result.(map[string]any)["subscriptions"])
			}
			for i, key := range tc.wantKeys {
				if subscriptions[i].Key != key {
					t.Fatalf("subscriptions[%d].Key = %q, want %q", i, subscriptions[i].Key, key)
				}
			}
		})
	}
}
