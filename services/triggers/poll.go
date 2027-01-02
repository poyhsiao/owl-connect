package triggers

import (
	"encoding/json"

	"app/services/contract"
)

// maximumCheckpointBytes is the ADR-0008 persisted checkpoint ceiling.
const maximumCheckpointBytes = 64 * 1024

// maximumDedupeKeyBytes is the poll dedupe key ceiling.
const maximumDedupeKeyBytes = 1024

type PollPage struct {
	Output     any
	HasMore    bool
	Checkpoint string
}

// Derives full-page checkpoints from the 100th event so a stale nextCursor
// cannot skip events (ADR-0008).
func normalizePollPage(out any) (PollPage, error) {
	record, ok := out.(map[string]any)
	if !ok {
		return PollPage{Output: out}, nil
	}
	events, hasEvents := record["events"].([]any)
	if hasEvents {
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
	checkpoint, err := encodedCheckpoint(record["checkpoint"])
	if err != nil {
		return PollPage{}, err
	}
	if hasEvents && len(events) >= maxEventsPerPoll {
		last, _ := events[maxEventsPerPoll-1].(map[string]any)
		cursor, _ := last["cursor"].(string)
		if len(events) > maxEventsPerPoll {
			record["events"] = events[:maxEventsPerPoll]
			record["hasMore"] = true
			if cursor != "" {
				record["nextCursor"] = cursor
			} else {
				delete(record, "nextCursor")
			}
		}
		if cursor != "" {
			checkpoint = cursor
		} else if len(events) > maxEventsPerPoll {
			checkpoint = ""
		} else if next, ok := record["nextCursor"].(string); ok {
			checkpoint = next
		}
	} else if next, ok := record["nextCursor"].(string); ok && next != "" {
		checkpoint = next
	}
	if len(checkpoint) > maximumCheckpointBytes {
		return PollPage{}, contract.Errorf(contract.ErrInvalidInput, "Trigger checkpoint exceeds 64 KiB.")
	}
	return PollPage{Output: record, HasMore: record["hasMore"] == true, Checkpoint: checkpoint}, nil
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
