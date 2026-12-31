package productivity

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

// TypeformTriggerExecutor handles typeform.on_form_response operations.
type TypeformTriggerExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
	trigger  *providers.TriggerExecutor
}

func NewTypeformTriggerExecutor() *TypeformTriggerExecutor {
	executor := &TypeformTriggerExecutor{client: http.DefaultClient, baseURL: typeformAPIBaseURL, tokenURL: "https://api.typeform.com/oauth/token"}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "typeform",
		TriggerID: "typeform.on_form_response",
		Reconcile: executor.reconcile,
		Receive:   executor.receive,
	}
	return executor
}

func (e *TypeformTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

func (e *TypeformTriggerExecutor) reconcile(ctx context.Context, req contract.TriggerExecuteRequest, state *contract.TriggerState) (any, error) {
	if state == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Typeform subscription state is missing.")
	}
	formID, _ := providers.TriggerInputConfig(req)["formId"].(string)
	if formID == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Choose a Typeform form.")
	}
	endpointURL, _ := req.Input["endpointUrl"].(string)
	callbackSecret, _ := req.Input["callbackSecret"].(string)
	active := providers.TriggerReconcileActive(req)
	// A stable tag makes retries update the same webhook after a lost response.
	hash := sha256.Sum256([]byte(endpointURL))
	tag := "oomol-" + hex.EncodeToString(hash[:])
	path := "/forms/" + url.PathEscape(formID) + "/webhooks/" + tag
	method := http.MethodPut
	var body any
	if active {
		body = map[string]any{
			"url":     endpointURL,
			"enabled": true,
			"secret":  callbackSecret,
			"event_types": map[string]any{
				"form_response":         true,
				"form_response_partial": false,
			},
		}
	} else {
		method = http.MethodDelete
	}
	_, status, err := e.call(ctx, req, method, path, body)
	if err != nil {
		return nil, err
	}
	if !(status >= 200 && status < 300) && !(!active && status == http.StatusNotFound) {
		message := "Typeform webhook operation failed (HTTP " + strconv.Itoa(status) + "). Check form access and webhook permissions."
		if status >= 400 && status < 500 && status != http.StatusTooManyRequests {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}
	subscription := map[string]any{}
	if active {
		subscription["tag"] = tag
	}
	if state.SaveSubscription != nil {
		if err := state.SaveSubscription(subscription, providers.TriggerNow(req).Add(24*time.Hour)); err != nil {
			return nil, err
		}
	}
	return map[string]any{"outcome": "ready"}, nil
}

func (e *TypeformTriggerExecutor) call(ctx context.Context, req contract.TriggerExecuteRequest, method, path string, body any) (any, int, error) {
	// Personal-access-token connections carry apiKey instead of OAuth
	// credentials; the token is used directly as a Bearer token.
	var tokenShape struct {
		AccessToken string `json:"accessToken"`
		APIKey      string `json:"apiKey"`
	}
	_ = json.Unmarshal([]byte(req.Credentials), &tokenShape)
	var token string
	var secrets []string
	if strings.TrimSpace(tokenShape.AccessToken) == "" && strings.TrimSpace(tokenShape.APIKey) != "" {
		token = strings.TrimSpace(tokenShape.APIKey)
		secrets = []string{token}
	} else {
		credential, err := providers.ReadOAuth2Credential(req.Credentials, "Typeform")
		if err != nil {
			return nil, 0, err
		}
		secrets = credential.Secrets()
		tokenEndpoint := e.tokenURL
		if credential.TokenURL != "" {
			tokenEndpoint = credential.TokenURL
		}
		token, err = providers.OAuth2AccessToken(ctx, e.client, "Typeform", providers.OAuth2TokenExchange{
			URL:        tokenEndpoint,
			AuthMethod: "form",
			GrantType:  "client_credentials",
		}, credential)
		if err != nil {
			return nil, 0, err
		}
		secrets = append(secrets, token)
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token}
	call := providers.ProviderCall{
		Method:  method,
		URL:     providers.ProviderURL(strings.TrimRight(e.baseURL, "/"), path, nil),
		Headers: headers,
	}
	if body != nil {
		headers["content-type"] = "application/json"
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, status, providers.ProviderRedactAll(err, secrets...)
	}
	var data any
	if len(strings.TrimSpace(string(raw))) > 0 {
		parsed, parseErr := providers.ProviderJSONValue(raw)
		if parseErr != nil {
			if status >= 200 && status < 300 {
				return nil, status, providers.ProviderRedactAll(parseErr, secrets...)
			}
		} else {
			data = parsed
		}
	}
	return data, status, nil
}

func (e *TypeformTriggerExecutor) receive(_ context.Context, req contract.TriggerExecuteRequest, _ *contract.TriggerState) (any, error) {
	callbackSecret, _ := req.Input["callbackSecret"].(string)
	signature := providers.TriggerInputHeader(req, "typeform-signature")
	if callbackSecret == "" || !strings.HasPrefix(signature, "sha256=") ||
		!providers.TriggerVerifyBase64HMAC(providers.TriggerInputRawBody(req), signature[len("sha256="):], callbackSecret) {
		return providers.TriggerReceiveRespond(http.StatusUnauthorized), nil
	}
	payload, ok := providers.TriggerMap(req.Input["payload"])
	if !ok || payload["event_type"] != "form_response" {
		return providers.TriggerReceiveIgnored("Only complete form responses are supported."), nil
	}
	response, responseOK := providers.TriggerMap(payload["form_response"])
	formID, _ := providers.TriggerInputConfig(req)["formId"].(string)
	if !responseOK || response["form_id"] != formID {
		return providers.TriggerReceiveIgnored("Typeform form does not match this subscription."), nil
	}
	eventID, eventOK := payload["event_id"].(string)
	token, tokenOK := response["token"].(string)
	submittedAt, submittedOK := response["submitted_at"].(string)
	answers, answersOK := response["answers"].([]any)
	definitionValid := true
	if definition, present := response["definition"]; present {
		_, definitionValid = providers.TriggerMap(definition)
	}
	if !eventOK || eventID == "" || !tokenOK || token == "" || !submittedOK || submittedAt == "" || !answersOK || !definitionValid {
		return providers.TriggerReceiveRespond(http.StatusBadRequest), nil
	}
	for _, answer := range answers {
		if _, ok := providers.TriggerMap(answer); !ok {
			return providers.TriggerReceiveRespond(http.StatusBadRequest), nil
		}
	}
	output := providers.TriggerCloneMap(response)
	output["eventId"] = eventID
	return providers.TriggerReceiveEvent(token, map[string]any{"response": output}), nil
}
