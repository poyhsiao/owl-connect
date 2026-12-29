package triggers

import (
	"encoding/json"

	"app/services/contract"
)

// maximumCheckpointBytes is the ADR-0008 persisted checkpoint ceiling.
const maximumCheckpointBytes = 64 * 1024

// maximumDedupeKeyBytes is the poll dedupe key ceiling.
const maximumDedupeKeyBytes = 1024

// limitPollOutput enforces the ADR-0008 page limits: at most 100 events per
// page, a checkpoint of at most 64 KiB, and dedupe keys of 1..1024 bytes.
func limitPollOutput(out any) (any, error) {
	record, ok := out.(map[string]any)
	if !ok {
		return out, nil
	}
	if events, ok := record["events"].([]any); ok {
		for _, item := range events {
			event, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if err := validateDedupeKey(event["dedupeKey"]); err != nil {
				return nil, err
			}
		}
		if len(events) > maxEventsPerPoll {
			record["events"] = events[:maxEventsPerPoll]
			record["hasMore"] = true
			if last, ok := events[maxEventsPerPoll-1].(map[string]any); ok {
				if cursor, ok := last["cursor"].(string); ok && cursor != "" {
					record["nextCursor"] = cursor
				}
			}
		}
	}
	if err := validateDedupeKey(record["dedupeKey"]); err != nil {
		return nil, err
	}
	if checkpoint, ok := record["checkpoint"]; ok {
		encoded, err := json.Marshal(checkpoint)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid poll checkpoint.")
		}
		if len(encoded) > maximumCheckpointBytes {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Trigger checkpoint exceeds 64 KiB.")
		}
	}
	return record, nil
}

func validateDedupeKey(value any) error {
	if value == nil {
		return nil
	}
	key, ok := value.(string)
	if !ok || len(key) == 0 || len(key) > maximumDedupeKeyBytes {
		return contract.Errorf(contract.ErrInvalidInput, "Listener page identity must contain between 1 and 1024 bytes.")
	}
	return nil
}
