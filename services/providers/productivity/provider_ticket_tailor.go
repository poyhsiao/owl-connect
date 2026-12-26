package productivity

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const ticketTailorBaseURL = "https://api.tickettailor.com"

type ticketTailorExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTicketTailorExecutor() *ticketTailorExecutor {
	return &ticketTailorExecutor{client: http.DefaultClient, baseURL: ticketTailorBaseURL}
}

func (e *ticketTailorExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Ticket Tailor",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyBasic(":"),
		Message: func(payload any, _ int) string { return providers.ProviderRESTPayloadMessage(payload) },
		Validate: func(action string, input map[string]any) error {
			key := map[string]string{
				"ticket_tailor.get_event":         "event_id",
				"ticket_tailor.get_order":         "order_id",
				"ticket_tailor.get_issued_ticket": "issued_ticket_id",
			}[action]
			if key == "" {
				return nil
			}
			_, err := providers.ProviderInputString(input, key)
			return err
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Ticket Tailor response must be an object.")
			}
			switch action {
			case "ticket_tailor.get_event", "ticket_tailor.get_order", "ticket_tailor.get_issued_ticket":
				return record, nil
			}
			items, ok := record["data"].([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Ticket Tailor list response data must be an array.")
			}
			record["data"] = items

			return record, nil
		},
		Routes: map[string]providers.RESTRoute{
			"ticket_tailor.list_events": {
				Path: "/v1/events",
				Query: []string{
					"starting_after", "ending_before", "limit", "start_at", "start_at.gt", "start_at.gte",
					"start_at.lt", "start_at.lte", "end_at", "end_at.gt", "end_at.gte", "end_at.lt",
					"end_at.lte", "status", "name", "venue",
				},
			},
			"ticket_tailor.get_event": {Path: "/v1/events/{event_id}", PathParams: map[string]string{"event_id": "event_id"}},
			"ticket_tailor.list_orders": {
				Path: "/v1/orders",
				Query: []string{
					"starting_after", "ending_before", "limit", "created_at", "created_at.gt", "created_at.gte",
					"created_at.lt", "created_at.lte", "name", "email", "txn_id", "barcode", "event_id",
					"event_series_id", "status", "store_id", "referral_tag",
				},
			},
			"ticket_tailor.get_order": {Path: "/v1/orders/{order_id}", PathParams: map[string]string{"order_id": "order_id"}},
			"ticket_tailor.list_issued_tickets": {
				Path: "/v1/issued_tickets",
				Query: []string{
					"starting_after", "ending_before", "limit", "event_id", "event_series_id", "order_id",
					"barcode", "name", "email", "reference", "status", "created_at", "created_at.gt",
					"created_at.gte", "created_at.lt", "created_at.lte",
				},
			},
			"ticket_tailor.get_issued_ticket": {Path: "/v1/issued_tickets/{issued_ticket_id}", PathParams: map[string]string{"issued_ticket_id": "issued_ticket_id"}},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}
