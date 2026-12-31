package productivity

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

// AsanaTriggerExecutor handles asana.on_task_event operations.
type AsanaTriggerExecutor struct {
	client  *http.Client
	baseURL string
	trigger *providers.TriggerExecutor
}

func NewAsanaTriggerExecutor() *AsanaTriggerExecutor {
	executor := &AsanaTriggerExecutor{client: http.DefaultClient, baseURL: asanaAPIBaseURL}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "asana",
		TriggerID: "asana.on_task_event",
		Reconcile: executor.reconcile,
		Receive:   executor.receive,
	}
	return executor
}

func (e *AsanaTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

func asanaTransient(message string) error {
	return contract.Errorf(contract.ErrProviderRequest, "%s", message)
}

func (e *AsanaTriggerExecutor) reconcile(ctx context.Context, req contract.TriggerExecuteRequest, state *contract.TriggerState) (any, error) {
	config := providers.TriggerInputConfig(req)
	projectID := triggerStringValue(config["projectId"])
	selected, _ := providers.TriggerStringList(config["eventTypes"])
	if providers.TriggerContainsString(selected, "task.field_changed") {
		if _, ok := config["customFieldId"].(string); !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Select a custom field for task field changes.")
		}
	}
	endpointURL, _ := req.Input["endpointUrl"].(string)
	active := providers.TriggerReconcileActive(req)
	project, _, err := e.webhookCall(ctx, req, http.MethodGet, "/projects/"+url.PathEscape(projectID), url.Values{"opt_fields": {"workspace.gid"}}, nil)
	if err != nil {
		return nil, err
	}
	projectRecord, ok := providers.TriggerMap(project)
	projectData, dataOK := providers.TriggerMap(projectRecord["data"])
	workspaceRecord, workspaceOK := providers.TriggerMap(projectData["workspace"])
	workspace, _ := workspaceRecord["gid"].(string)
	if !ok || !dataOK || !workspaceOK || workspace == "" {
		return nil, asanaTransient("Asana returned no project workspace.")
	}
	remove := func(id string) error {
		_, _, err := e.webhookCall(ctx, req, http.MethodDelete, "/webhooks/"+url.PathEscape(id), nil, nil)
		return err
	}
	return providers.ReconcileTriggerWebhook(ctx, req, providers.TriggerWebhookOperations{
		Find: func() ([]providers.TriggerManagedWebhook, error) {
			savedSecret, err := providers.TriggerSubscriptionSecret(ctx, req)
			if err != nil {
				return nil, err
			}
			savedHookID := ""
			if state != nil && state.Subscription != nil {
				savedHookID, _ = state.Subscription["hookId"].(string)
			}
			found := []providers.TriggerManagedWebhook{}
			query := url.Values{}
			query.Set("workspace", workspace)
			query.Set("resource", projectID)
			query.Set("limit", "100")
			query.Set("opt_fields", "gid,target,resource.gid")
			seen := map[string]bool{}
			for page := 0; page < 100; page++ {
				response, _, err := e.webhookCall(ctx, req, http.MethodGet, "/webhooks", query, nil)
				if err != nil {
					return nil, err
				}
				record, ok := providers.TriggerMap(response)
				items, itemsOK := record["data"].([]any)
				if !ok || !itemsOK {
					return nil, asanaTransient("Asana returned an invalid webhook list.")
				}
				for _, item := range items {
					hook, hookOK := providers.TriggerMap(item)
					target, targetOK := hook["target"].(string)
					gid, gidOK := hook["gid"].(string)
					if !hookOK || !targetOK || !gidOK {
						return nil, asanaTransient("Asana returned an invalid webhook.")
					}
					if target != endpointURL {
						continue
					}
					resource, resourceOK := providers.TriggerMap(hook["resource"])
					if !resourceOK || resource["gid"] != projectID {
						return nil, contract.Errorf(contract.ErrInvalidInput, "Asana webhook project does not match.")
					}
					secret := ""
					if savedHookID == gid {
						secret = savedSecret
					}
					found = append(found, providers.TriggerManagedWebhook{ID: gid, Secret: secret})
				}
				next, present := record["next_page"]
				if !present || next == nil {
					break
				}
				nextRecord, nextOK := providers.TriggerMap(next)
				offset, offsetOK := nextRecord["offset"].(string)
				if !nextOK || !offsetOK || seen[offset] {
					return nil, asanaTransient("Asana webhook pagination did not advance.")
				}
				seen[offset] = true
				query.Set("offset", offset)
				if page == 99 {
					return nil, contract.Errorf(contract.ErrInvalidInput, "The Asana webhook list exceeds 10000 entries.")
				}
			}
			if len(found) == 1 && found[0].Secret == "" && active {
				// Recover the unique owned orphan by deleting it before recreating its unreadable secret.
				if err := remove(found[0].ID); err != nil {
					return nil, err
				}
				if state != nil && state.SaveSubscription != nil {
					if err := state.SaveSubscription(map[string]any{}, providers.TriggerNow(req)); err != nil {
						return nil, err
					}
				}
				return []providers.TriggerManagedWebhook{}, nil
			}
			return found, nil
		},
		Create: func() (providers.TriggerManagedWebhook, error) {
			response, hookSecret, err := e.webhookCall(ctx, req, http.MethodPost, "/webhooks", nil, map[string]any{
				"data": map[string]any{
					"resource": projectID,
					"target":   endpointURL,
					"filters": []any{
						map[string]any{"resource_type": "task", "action": "added"},
						map[string]any{"resource_type": "task", "action": "changed", "fields": []any{"completed", "custom_fields"}},
					},
				},
			})
			if err != nil {
				return providers.TriggerManagedWebhook{}, err
			}
			record, ok := providers.TriggerMap(response)
			data, dataOK := providers.TriggerMap(record["data"])
			gid, gidOK := data["gid"].(string)
			// Asana returns the signing secret in the X-Hook-Secret response
			// header; the body field is only a fallback for shapes that
			// surface headers in the payload.
			secret := hookSecret
			if secret == "" {
				secret, _ = record["X-Hook-Secret"].(string)
			}
			if !ok || !dataOK || !gidOK || secret == "" {
				return providers.TriggerManagedWebhook{}, asanaTransient("Asana webhook creation returned no identity or signing secret.")
			}
			return providers.TriggerManagedWebhook{ID: gid, Secret: secret}, nil
		},
		Remove: remove,
	})
}

func (e *AsanaTriggerExecutor) webhookCall(ctx context.Context, req contract.TriggerExecuteRequest, method, path string, query url.Values, body any) (any, string, error) {
	data, status, secret, header, err := e.call(ctx, req, method, path, query, body)
	hookSecret := header.Get("X-Hook-Secret")
	if err != nil {
		return nil, hookSecret, err
	}
	if status >= 200 && status < 300 {
		return data, hookSecret, nil
	}
	if method == http.MethodDelete && status == http.StatusNotFound {
		return nil, hookSecret, nil
	}
	return nil, hookSecret, providers.ProviderRedactAll(providers.TriggerWebhookRequestError(method, status), secret, hookSecret)
}

func (e *AsanaTriggerExecutor) call(ctx context.Context, req contract.TriggerExecuteRequest, method, path string, query url.Values, body any) (any, int, string, http.Header, error) {
	secret, tokenType, _, err := providers.ProviderOAuthCredential(req.Credentials, "Asana")
	if err != nil {
		return nil, 0, "", nil, err
	}
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}
	var responseHeader http.Header
	call := providers.ProviderCall{
		Method:         method,
		URL:            providers.ProviderURL(strings.TrimRight(e.baseURL, "/"), path, query),
		Headers:        headers,
		ResponseHeader: &responseHeader,
	}
	if body != nil {
		headers["content-type"] = "application/json"
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, status, secret, responseHeader, providers.ProviderRedactAll(err, secret)
	}
	var data any
	if len(strings.TrimSpace(string(raw))) == 0 {
		return data, status, secret, responseHeader, nil
	}
	parsed, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		if status >= 200 && status < 300 {
			return nil, status, secret, responseHeader, providers.ProviderRedactAll(parseErr, secret)
		}
		return nil, status, secret, responseHeader, nil
	}
	return parsed, status, secret, responseHeader, nil
}

func asanaCanonicalEventIdentities(rawBody []byte, count int) []string {
	canonical, ok := providers.TriggerCanonicalJSON(rawBody)
	if !ok {
		return nil
	}
	var decoded struct {
		Events []json.RawMessage `json:"events"`
	}
	if err := json.Unmarshal(canonical, &decoded); err != nil || len(decoded.Events) != count {
		return nil
	}
	identities := make([]string, len(decoded.Events))
	for index, raw := range decoded.Events {
		identities[index] = string(raw)
	}
	return identities
}

func (e *AsanaTriggerExecutor) receive(ctx context.Context, req contract.TriggerExecuteRequest, _ *contract.TriggerState) (any, error) {
	secret, err := providers.TriggerSubscriptionSecret(ctx, req)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return providers.TriggerReceiveRespond(http.StatusServiceUnavailable), nil
	}
	if !providers.TriggerVerifyHMAC(providers.TriggerInputRawBody(req), providers.TriggerInputHeader(req, "x-hook-signature"), secret, false) {
		return providers.TriggerReceiveRespond(http.StatusUnauthorized), nil
	}
	payload, ok := providers.TriggerMap(req.Input["payload"])
	config := providers.TriggerInputConfig(req)
	projectID, _ := config["projectId"].(string)
	rawItems, eventsOK := payload["events"].([]any)
	if !ok || !eventsOK {
		return providers.TriggerReceiveRespond(http.StatusBadRequest), nil
	}
	selected, _ := providers.TriggerStringList(config["eventTypes"])
	canonicalIdentities := asanaCanonicalEventIdentities(providers.TriggerInputRawBody(req), len(rawItems))
	eventsOut := []any{}
	identities := []string{}
	for index, item := range rawItems {
		record, recordOK := providers.TriggerMap(item)
		resource, resourceOK := providers.TriggerMap(record["resource"])
		if !recordOK || !resourceOK || resource["resource_type"] != "task" {
			continue
		}
		resourceGID, gidOK := resource["gid"].(string)
		_, createdOK := record["created_at"].(string)
		if !gidOK || !createdOK {
			return providers.TriggerReceiveRespond(http.StatusBadRequest), nil
		}
		// An empty or non-string identifier cannot satisfy the reference
		// typeof checks below and simply never matches a configured event.
		eventName := ""
		parent, _ := providers.TriggerMap(record["parent"])
		if record["action"] == "added" && parent["gid"] == projectID {
			eventName = "task.added"
		}
		change, changeOK := providers.TriggerMap(record["change"])
		if record["action"] == "changed" && changeOK {
			if change["field"] == "completed" {
				eventName = "task.completed"
			}
			if change["field"] == "custom_fields" {
				newValue, _ := providers.TriggerMap(change["new_value"])
				if newValue["gid"] == config["customFieldId"] {
					eventName = "task.field_changed"
				}
			}
		}
		if eventName == "" || !providers.TriggerContainsString(selected, eventName) {
			continue
		}
		data, status, _, _, err := e.call(ctx, req, http.MethodGet, "/tasks/"+url.PathEscape(resourceGID), url.Values{"opt_fields": {"gid,name,completed,memberships.project.gid,custom_fields"}}, nil)
		if err != nil {
			return nil, err
		}
		if status == http.StatusNotFound {
			continue
		}
		if status < 200 || status >= 300 {
			// Matches the reference: any other lookup failure is transient so
			// webhook delivery is retried instead of dropped as permanent.
			return nil, asanaTransient(fmt.Sprintf("Asana task lookup failed (HTTP %d).", status))
		}
		taskRecord, taskOK1 := providers.TriggerMap(data)
		task, taskOK2 := providers.TriggerMap(taskRecord["data"])
		memberships, membershipsOK := task["memberships"].([]any)
		if !taskOK1 || !taskOK2 || !membershipsOK {
			return nil, asanaTransient("Asana returned invalid task details.")
		}
		member := false
		for _, entry := range memberships {
			entryRecord, _ := providers.TriggerMap(entry)
			memberProject, _ := providers.TriggerMap(entryRecord["project"])
			if memberProject["gid"] == projectID {
				member = true
				break
			}
		}
		if !member {
			continue
		}
		if eventName == "task.completed" && task["completed"] != true {
			continue
		}
		eventsOut = append(eventsOut, map[string]any{"event": eventName, "task": task, "change": record})
		if canonicalIdentities != nil {
			identities = append(identities, canonicalIdentities[index])
		} else {
			identities = append(identities, marshalTriggerValue(record))
		}
	}
	if len(eventsOut) == 0 {
		return providers.TriggerReceiveIgnored("No matching project task changes."), nil
	}
	sort.Strings(identities)
	digest := sha256.Sum256([]byte(marshalTriggerValue(identities)))
	return providers.TriggerReceiveEvent(hex.EncodeToString(digest[:]), map[string]any{
		"projectId": projectID,
		"events":    eventsOut,
	}), nil
}
