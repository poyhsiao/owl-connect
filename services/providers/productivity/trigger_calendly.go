package productivity

import (
	"context"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/models"
	"app/services/contract"
	"app/services/providers"
)

const calendlyWebhookSubscriptionsPrefix = "https://api.calendly.com/webhook_subscriptions/"

// CalendlyTriggerExecutor handles calendly.on_booking_event operations.
type CalendlyTriggerExecutor struct {
	client  *http.Client
	baseURL string
	trigger *providers.TriggerExecutor
}

func NewCalendlyTriggerExecutor() *CalendlyTriggerExecutor {
	executor := &CalendlyTriggerExecutor{client: http.DefaultClient, baseURL: calendlyAPIBaseURL}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "calendly",
		TriggerID: "calendly.on_booking_event",
		Reconcile: executor.reconcile,
		Receive:   executor.receive,
	}
	return executor
}

func (e *CalendlyTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

func calendlyTransient(message string) error {
	return contract.Errorf(contract.ErrProviderRequest, "%s", message)
}

func calendlyWebhookID(uri any) (string, error) {
	text, ok := uri.(string)
	if !ok || !strings.HasPrefix(text, calendlyWebhookSubscriptionsPrefix) {
		return "", calendlyTransient("Calendly returned an invalid subscription URI.")
	}
	id := strings.TrimPrefix(text, calendlyWebhookSubscriptionsPrefix)
	if id == "" || strings.ContainsAny(id, "/?#") {
		return "", calendlyTransient("Calendly returned an invalid subscription identity.")
	}
	return id, nil
}

func (e *CalendlyTriggerExecutor) reconcile(ctx context.Context, req contract.TriggerExecuteRequest, _ *contract.TriggerState) (any, error) {
	// OAuth subscriptions use the application signing key; signing_key cannot override it.
	if req.AuthType != models.AuthAPIKey {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Calendly Triggers require a Personal Access Token connection. OAuth application signing keys are not configured by this deployment.")
	}
	current, err := e.call(ctx, req, http.MethodGet, "/users/me", nil, nil)
	if err != nil {
		return nil, err
	}
	currentRecord, ok := providers.TriggerMap(current)
	resource, resourceOK := providers.TriggerMap(currentRecord["resource"])
	userURI, _ := resource["uri"].(string)
	organization, _ := resource["current_organization"].(string)
	if !ok || !resourceOK || userURI == "" || organization == "" {
		return nil, calendlyTransient("Calendly returned an invalid current user.")
	}
	config := providers.TriggerInputConfig(req)
	scope := triggerStringValue(config["scope"])
	events, _ := providers.TriggerStringList(config["eventTypes"])
	endpointURL, _ := req.Input["endpointUrl"].(string)
	callbackSecret, _ := req.Input["callbackSecret"].(string)
	active := providers.TriggerReconcileActive(req)
	query := url.Values{}
	query.Set("organization", organization)
	query.Set("scope", scope)
	query.Set("count", "100")
	if scope == "user" {
		query.Set("user", userURI)
	}
	return providers.ReconcileTriggerWebhook(ctx, req, providers.TriggerWebhookOperations{
		Find: func() ([]providers.TriggerManagedWebhook, error) {
			found := []providers.TriggerManagedWebhook{}
			seen := map[string]bool{}
			pageQuery := url.Values{}
			for key, values := range query {
				pageQuery[key] = append([]string(nil), values...)
			}
			for page := 0; page < 100; page++ {
				response, err := e.call(ctx, req, http.MethodGet, "/webhook_subscriptions", pageQuery, nil)
				if err != nil {
					return nil, err
				}
				result, ok := providers.TriggerMap(response)
				collection, collectionOK := result["collection"].([]any)
				pagination, paginationOK := providers.TriggerMap(result["pagination"])
				if !ok || !collectionOK || !paginationOK {
					return nil, calendlyTransient("Calendly returned an invalid webhook page.")
				}
				for _, item := range collection {
					record, recordOK := providers.TriggerMap(item)
					callbackURL, urlOK := record["callback_url"].(string)
					if !recordOK || !urlOK {
						return nil, calendlyTransient("Calendly returned an invalid webhook.")
					}
					if callbackURL != endpointURL {
						continue
					}
					if record["organization"] != organization || record["scope"] != scope || (scope == "user" && record["user"] != userURI) {
						return nil, contract.Errorf(contract.ErrInvalidInput, "Calendly webhook scope differs from this subscription.")
					}
					if active && record["state"] != "active" {
						return nil, contract.Errorf(contract.ErrInvalidInput, "Calendly disabled this webhook. Restore it or remove the owned webhook before retrying.")
					}
					if active {
						hookEvents, eventsOK := providers.TriggerStringList(record["events"])
						if !eventsOK || len(hookEvents) != len(events) || !calendlyEventsCover(hookEvents, events) {
							return nil, contract.Errorf(contract.ErrInvalidInput, "Calendly webhook events differ from this subscription. Remove the owned webhook before retrying.")
						}
					}
					id, err := calendlyWebhookID(record["uri"])
					if err != nil {
						return nil, err
					}
					found = append(found, providers.TriggerManagedWebhook{ID: id})
				}
				next, present := pagination["next_page_token"]
				if !present || next == nil {
					return found, nil
				}
				token, tokenOK := next.(string)
				if !tokenOK || token == "" || seen[token] {
					return nil, calendlyTransient("Calendly webhook pagination did not advance.")
				}
				seen[token] = true
				pageQuery.Set("page_token", token)
			}
			return nil, contract.Errorf(contract.ErrInvalidInput, "The Calendly webhook list exceeds 10000 entries.")
		},
		Create: func() (providers.TriggerManagedWebhook, error) {
			body := map[string]any{
				"url":          endpointURL,
				"events":       events,
				"organization": organization,
				"scope":        scope,
				"signing_key":  callbackSecret,
			}
			if scope == "user" {
				body["user"] = userURI
			}
			response, err := e.call(ctx, req, http.MethodPost, "/webhook_subscriptions", nil, body)
			if err != nil {
				return providers.TriggerManagedWebhook{}, err
			}
			result, ok := providers.TriggerMap(response)
			resource, resourceOK := providers.TriggerMap(result["resource"])
			if !ok || !resourceOK {
				return providers.TriggerManagedWebhook{}, calendlyTransient("Calendly webhook creation returned no resource.")
			}
			id, err := calendlyWebhookID(resource["uri"])
			if err != nil {
				return providers.TriggerManagedWebhook{}, err
			}
			return providers.TriggerManagedWebhook{ID: id}, nil
		},
		Remove: func(id string) error {
			_, err := e.call(ctx, req, http.MethodDelete, "/webhook_subscriptions/"+url.PathEscape(id), nil, nil)
			return err
		},
	})
}

func calendlyEventsCover(hookEvents, configured []string) bool {
	for _, event := range configured {
		if !providers.TriggerContainsString(hookEvents, event) {
			return false
		}
	}
	return true
}

func (e *CalendlyTriggerExecutor) call(ctx context.Context, req contract.TriggerExecuteRequest, method, path string, query url.Values, body any) (any, error) {
	secret, tokenType, _, err := providers.ProviderOAuthCredential(req.Credentials, "Calendly")
	if err != nil {
		return nil, err
	}
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}
	call := providers.ProviderCall{
		Method:  method,
		URL:     providers.ProviderURL(strings.TrimRight(e.baseURL, "/"), path, query),
		Headers: headers,
	}
	if body != nil {
		headers["content-type"] = "application/json"
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	if status >= 200 && status < 300 {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return nil, nil
		}
		data, parseErr := providers.ProviderJSONValue(raw)
		if parseErr != nil {
			return nil, providers.ProviderRedactAll(parseErr, secret)
		}
		return data, nil
	}
	if method == http.MethodDelete && status == http.StatusNotFound {
		return nil, nil
	}
	return nil, providers.ProviderRedactAll(providers.TriggerWebhookRequestError(method, status), secret)
}

func (e *CalendlyTriggerExecutor) receive(ctx context.Context, req contract.TriggerExecuteRequest, _ *contract.TriggerState) (any, error) {
	callbackSecret, _ := req.Input["callbackSecret"].(string)
	signature := providers.TriggerInputHeader(req, "calendly-webhook-signature")
	parts := []string{}
	if signature != "" {
		for _, part := range strings.Split(signature, ",") {
			parts = append(parts, strings.TrimSpace(part))
		}
	}
	timestamps := []string{}
	for _, part := range parts {
		if strings.HasPrefix(part, "t=") {
			timestamps = append(timestamps, part)
		}
	}
	valid := false
	if len(timestamps) == 1 && callbackSecret != "" {
		timestamp := timestamps[0][len("t="):]
		if seconds, err := strconv.ParseFloat(timestamp, 64); err == nil && seconds == math.Trunc(seconds) &&
			math.Abs(float64(providers.TriggerNow(req).UnixMilli())/1000-seconds) <= 180 {
			signed := append([]byte(timestamp+"."), providers.TriggerInputRawBody(req)...)
			for _, part := range parts {
				if strings.HasPrefix(part, "v1=") && providers.TriggerVerifyHMAC(signed, part[len("v1="):], callbackSecret, false) {
					valid = true
					break
				}
			}
		}
	}
	if !valid {
		return providers.TriggerReceiveRespond(http.StatusUnauthorized), nil
	}
	payload, ok := providers.TriggerMap(req.Input["payload"])
	event, _ := payload["event"].(string)
	events, _ := providers.TriggerStringList(providers.TriggerInputConfig(req)["eventTypes"])
	if !ok || event == "" || !providers.TriggerContainsString(events, event) {
		return providers.TriggerReceiveIgnored("Calendly event does not match."), nil
	}
	inner, innerOK := providers.TriggerMap(payload["payload"])
	inviteeURI, uriOK := inner["uri"].(string)
	createdAt, createdOK := payload["created_at"].(string)
	if !innerOK || !uriOK || inviteeURI == "" || !createdOK || createdAt == "" {
		return providers.TriggerReceiveRespond(http.StatusBadRequest), nil
	}
	dedupeKey := marshalTriggerValue([]any{event, inviteeURI, createdAt})
	return providers.TriggerReceiveEvent(dedupeKey, map[string]any{
		"event":      event,
		"inviteeUri": inviteeURI,
		"createdAt":  createdAt,
		"body":       inner,
	}), nil
}
