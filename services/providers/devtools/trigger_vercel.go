package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

var vercelTriggerEvents = []string{"deployment.ready", "deployment.error"}

// VercelTriggerExecutor handles vercel.on_deployment_event operations.
type VercelTriggerExecutor struct {
	client  *http.Client
	baseURL string
	trigger *providers.TriggerExecutor
}

func NewVercelTriggerExecutor() *VercelTriggerExecutor {
	executor := &VercelTriggerExecutor{client: http.DefaultClient, baseURL: vercelAPIBaseURL}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "vercel",
		TriggerID: "vercel.on_deployment_event",
		Reconcile: executor.reconcile,
		Receive:   executor.receive,
	}
	return executor
}

func (e *VercelTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

func (e *VercelTriggerExecutor) reconcile(ctx context.Context, req contract.TriggerExecuteRequest, state *contract.TriggerState) (any, error) {
	config := providers.TriggerInputConfig(req)
	teamID := providers.TriggerConfigString(config, "teamId")
	projectID := providers.TriggerConfigString(config, "projectId")
	endpointURL, _ := req.Input["endpointUrl"].(string)
	query := url.Values{"teamId": {teamID}}
	remove := func(id string) error {
		_, err := e.call(ctx, req, http.MethodDelete, "/v1/webhooks/"+url.PathEscape(id), query, nil)
		return err
	}
	clearSubscription := func() error {
		if state != nil && state.SaveSubscription != nil {
			return state.SaveSubscription(map[string]any{}, providers.TriggerNow(req))
		}
		return nil
	}
	return providers.ReconcileTriggerWebhook(ctx, req, providers.TriggerWebhookOperations{
		Find: func() ([]providers.TriggerManagedWebhook, error) {
			data, err := e.call(ctx, req, http.MethodGet, "/v1/webhooks", query, nil)
			if err != nil {
				return nil, err
			}
			items, ok := vercelWebhookList(data)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Vercel returned an invalid webhook list.")
			}
			var matches []map[string]any
			for _, item := range items {
				hook, ok := providers.TriggerMap(item)
				id, idOK := hook["id"].(string)
				hookURL, urlOK := hook["url"].(string)
				if !ok || !idOK || id == "" || !urlOK {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Vercel returned an invalid webhook list.")
				}
				if hookURL != endpointURL {
					continue
				}
				owner := hook["teamId"]
				if owner == nil {
					owner = hook["ownerId"]
				}
				if owner != teamID || !vercelSameStrings(hook["projectIds"], []string{projectID}) ||
					!vercelSameStrings(hook["events"], vercelTriggerEvents) {
					return nil, contract.Errorf(contract.ErrInvalidInput, "The Vercel webhook scope differs from this subscription. Restore its project and event settings.")
				}
				matches = append(matches, hook)
			}
			if len(matches) > 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "Multiple Vercel webhooks match this subscription. Remove duplicates before retrying.")
			}
			if len(matches) == 0 {
				return nil, nil
			}
			id, _ := matches[0]["id"].(string)
			savedID := providers.TriggerSubscriptionString(req, "hookId")
			savedSecret, err := providers.TriggerSubscriptionSecret(ctx, req)
			if err != nil {
				return nil, err
			}
			if savedID == id && savedSecret != "" {
				return []providers.TriggerManagedWebhook{{ID: id, Secret: savedSecret}}, nil
			}
			// Vercel returns the signing secret only on creation, so remove the
			// orphan and let the shared lifecycle recreate it. Persist the
			// cleared state before deleting so a failed save cannot leave an
			// uncertain creation flag with no remote hook.
			if err := clearSubscription(); err != nil {
				return nil, err
			}
			if err := remove(id); err != nil {
				return nil, err
			}
			return nil, nil
		},
		Create: func() (providers.TriggerManagedWebhook, error) {
			data, err := e.call(ctx, req, http.MethodPost, "/v1/webhooks", query, map[string]any{
				"url":        endpointURL,
				"events":     vercelTriggerEvents,
				"projectIds": []string{projectID},
			})
			if err != nil {
				return providers.TriggerManagedWebhook{}, err
			}
			outer, ok := providers.TriggerMap(data)
			if !ok {
				return providers.TriggerManagedWebhook{}, contract.Errorf(contract.ErrProviderRequest, "Vercel webhook creation returned no identity or secret.")
			}
			record := outer
			if nested, nestedOK := providers.TriggerMap(outer["webhook"]); nestedOK {
				record = nested
			}
			id, idOK := record["id"].(string)
			secret, secretOK := outer["secret"].(string)
			if !secretOK || secret == "" {
				secret, secretOK = record["secret"].(string)
			}
			if !idOK || id == "" || !secretOK || secret == "" {
				return providers.TriggerManagedWebhook{}, contract.Errorf(contract.ErrProviderRequest, "Vercel webhook creation returned no identity or secret.")
			}
			return providers.TriggerManagedWebhook{ID: id, Secret: secret}, nil
		},
		Remove: remove,
	})
}

// vercelWebhookList accepts both the bare array and the wrapped
// {"webhooks": [...]} envelope the Vercel API returns.
func vercelWebhookList(data any) ([]any, bool) {
	if items, ok := data.([]any); ok {
		return items, true
	}
	record, ok := providers.TriggerMap(data)
	if !ok {
		return nil, false
	}
	items, ok := record["webhooks"].([]any)
	return items, ok
}

func vercelSameStrings(raw any, want []string) bool {
	values, ok := providers.TriggerStringList(raw)
	if !ok || len(values) != len(want) {
		return false
	}
	for _, expected := range want {
		if !providers.TriggerContainsString(values, expected) {
			return false
		}
	}
	return true
}

func (e *VercelTriggerExecutor) call(ctx context.Context, req contract.TriggerExecuteRequest, method, path string, query url.Values, body any) (any, error) {
	secret, err := providers.ProviderAPIKey(req.Credentials, "Vercel", true)
	if err != nil {
		return nil, err
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     providers.ProviderURL(strings.TrimRight(e.baseURL, "/"), path, query),
		Headers: map[string]string{"accept": "application/json", "authorization": "Bearer " + secret},
	}
	if body != nil {
		call.Headers["content-type"] = "application/json"
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	if status >= 200 && status < 300 || method == http.MethodDelete && status == http.StatusNotFound {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return nil, nil
		}
		data, parseErr := providers.ProviderJSONValue(raw)
		if parseErr != nil {
			return nil, providers.ProviderRedactAll(parseErr, secret)
		}
		return data, nil
	}
	return nil, providers.ProviderRedactAll(providers.TriggerWebhookRequestError(method, status), secret)
}

func (e *VercelTriggerExecutor) receive(ctx context.Context, req contract.TriggerExecuteRequest, _ *contract.TriggerState) (any, error) {
	secret, err := providers.TriggerSubscriptionSecret(ctx, req)
	if err != nil || secret == "" {
		return providers.TriggerReceiveRespond(http.StatusServiceUnavailable), nil
	}
	if !providers.TriggerVerifyHMAC(providers.TriggerInputRawBody(req), providers.TriggerInputHeader(req, "x-vercel-signature"), secret, true) {
		return providers.TriggerReceiveRespond(http.StatusUnauthorized), nil
	}
	body, ok := providers.TriggerMap(req.Input["payload"])
	event, eventOK := body["type"].(string)
	if !ok || !eventOK || !providers.TriggerContainsString(vercelTriggerEvents, event) {
		return providers.TriggerReceiveIgnored("Vercel event does not match."), nil
	}
	config := providers.TriggerInputConfig(req)
	payload, payloadOK := providers.TriggerMap(body["payload"])
	team, teamOK := providers.TriggerMap(payload["team"])
	project, projectOK := providers.TriggerMap(payload["project"])
	if !payloadOK || !teamOK || team["id"] != providers.TriggerConfigString(config, "teamId") ||
		!projectOK || project["id"] != providers.TriggerConfigString(config, "projectId") {
		return providers.TriggerReceiveIgnored("Vercel project or Team does not match."), nil
	}
	target, hasTarget := payload["target"]
	environment := providers.TriggerConfigString(config, "environment")
	if environment == "production" && target != "production" ||
		environment == "preview" && (!hasTarget || target != nil) {
		return providers.TriggerReceiveIgnored("Vercel environment does not match."), nil
	}
	deliveryID, idOK := body["id"].(string)
	deployment, deploymentOK := providers.TriggerMap(payload["deployment"])
	deploymentID, depOK := deployment["id"].(string)
	if !idOK || deliveryID == "" || !deploymentOK || !depOK || deploymentID == "" {
		return providers.TriggerReceiveRespond(http.StatusBadRequest), nil
	}
	projectID, _ := project["id"].(string)
	return providers.TriggerReceiveEvent(deliveryID, map[string]any{
		"event":        event,
		"deliveryId":   deliveryID,
		"deploymentId": deploymentID,
		"projectId":    projectID,
		"body":         payload,
	}), nil
}
