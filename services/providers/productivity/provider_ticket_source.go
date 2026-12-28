package productivity

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const ticketSourceBaseURL = "https://api.ticketsource.io"

type ticketSourceExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTicketSourceExecutor() *ticketSourceExecutor {
	return &ticketSourceExecutor{client: http.DefaultClient, baseURL: ticketSourceBaseURL}
}

func (e *ticketSourceExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "TicketSource",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Message:  func(payload any, _ int) string { return providers.ProviderRESTPayloadMessage(payload) },
		Prepare: func(_ string, input map[string]any) (map[string]any, error) {
			prepared := map[string]any{}
			for key, value := range input {
				prepared[key] = value
			}
			if value, ok, err := providers.ProviderOptionalInt(input, "perPage"); err != nil {
				return nil, err
			} else if ok {
				prepared["per_page"] = value
			}
			return prepared, nil
		},
		Validate: func(action string, input map[string]any) error {
			if action != "ticket_source.list_events" {
				_, err := providers.ProviderInputString(input, "eventId")
				return err
			}
			return nil
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "TicketSource response must be an object.")
			}
			if action == "ticket_source.get_event" {
				return map[string]any{"event": ticketSourceResource(record["data"])}, nil
			}
			key := "events"
			switch action {
			case "ticket_source.list_event_venues":
				key = "venues"
			case "ticket_source.list_event_dates":
				key = "dates"
			}
			items, ok := record["data"].([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "TicketSource returned an invalid data list.")
			}
			resources := make([]any, 0, len(items))
			for _, item := range items {
				resources = append(resources, ticketSourceResource(item))
			}
			return map[string]any{key: resources, "links": record["links"], "meta": record["meta"]}, nil
		},
		Routes: map[string]providers.RESTRoute{
			"ticket_source.list_events":       {Path: "/events", Query: []string{"page", "per_page"}},
			"ticket_source.get_event":         {Path: "/events/{eventId}", PathParams: map[string]string{"eventId": "eventId"}},
			"ticket_source.list_event_venues": {Path: "/events/{eventId}/venues", PathParams: map[string]string{"eventId": "eventId"}, Query: []string{"page", "per_page"}},
			"ticket_source.list_event_dates":  {Path: "/events/{eventId}/dates", PathParams: map[string]string{"eventId": "eventId"}, Query: []string{"page", "per_page"}},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func ticketSourceResource(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	id, okID := record["id"].(string)
	resourceType, okType := record["type"].(string)
	attributes, okAttributes := record["attributes"].(map[string]any)
	links, okLinks := record["links"].(map[string]any)
	if !okID || !okType || !okAttributes || !okLinks {
		return nil
	}

	return map[string]any{"id": id, "type": resourceType, "attributes": attributes, "links": links}
}
