package triggers

import (
	"encoding/json"

	"app/services/contract"
)

// maximumCheckpointBytes is the ADR-0008 persisted checkpoint ceiling.
const maximumCheckpointBytes = 64 * 1024

// maximumDedupeKeyBytes is the poll dedupe key ceiling.
const maximumDedupeKeyBytes = 1024

// PollPage is the bounded result of one trigger read and the continuation
// checkpoint derived from that bounded page (ADR-0008).
type PollPage struct {
	Output     any
	HasMore    bool
	Checkpoint string
}

// normalizePollPage enforces the ADR-0008 page limits in one place: at most
// 100 events, dedupe keys of 1..1024 bytes and a checkpoint of at most 64 KiB.
// A truncated page derives its checkpoint from the 100th event so an upstream
// nextCursor past the page cannot skip events.
func normalizePollPage(out any) (PollPage, error) {
	record, ok := out.(map[string]any)
	if !ok {
		return PollPage{Output: out}, nil
	}
	if events, ok := record["events"].([]any); ok {
		for _, item := range events {
			event, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if err := validateDedupeKey(event["dedupeKey"]); err != nil {
				return PollPage{}, err
			}
		}
	}
	if err := validateDedupeKey(record["dedupeKey"]); err != nil {
		return PollPage{}, err
	}
	if _, err := encodedCheckpoint(record["checkpoint"]); err != nil {
		return PollPage{}, err
	}

	cursor := ""
	if events, ok := record["events"].([]any); ok && len(events) > maxEventsPerPoll {
		record["events"] = events[:maxEventsPerPoll]
		record["hasMore"] = true
		last, _ := events[maxEventsPerPoll-1].(map[string]any)
		cursor, _ = last["cursor"].(string)
		if cursor != "" {
			record["nextCursor"] = cursor
		} else {
			delete(record, "nextCursor")
		}
	} else if next, ok := record["nextCursor"].(string); ok {
		cursor = next
	} else {
		cursor, _ = encodedCheckpoint(record["checkpoint"])
	}
	if err := validateCheckpointSize(cursor); err != nil {
		return PollPage{}, err
	}
	return PollPage{Output: record, HasMore: record["hasMore"] == true, Checkpoint: cursor}, nil
}

func encodedCheckpoint(value any) (string, error) {
	if value == nil {
		return "", nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "Invalid poll checkpoint.")
	}
	if len(encoded) > maximumCheckpointBytes {
		return "", contract.Errorf(contract.ErrInvalidInput, "Trigger checkpoint exceeds 64 KiB.")
	}
	if string(encoded) == "null" {
		return "", nil
	}
	return string(encoded), nil
}

func validateCheckpointSize(cursor string) error {
	if len(cursor) > maximumCheckpointBytes {
		return contract.Errorf(contract.ErrInvalidInput, "Trigger checkpoint exceeds 64 KiB.")
	}
	return nil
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
