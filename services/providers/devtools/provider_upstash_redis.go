package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const upstashRedisHostnameSuffix = ".upstash.io"

type upstashRedisCredential struct {
	RestURL   string `json:"restUrl"`
	RestToken string `json:"restToken"`
}

// upstashRedisExecutor implements the Upstash Redis REST command surface and
// the PING credential identity query.
type upstashRedisExecutor struct {
	client *http.Client
	// hostSuffix overrides the upstash.io allow-list in tests.
	hostSuffix string
}

func NewUpstashRedisExecutor() *upstashRedisExecutor {
	return &upstashRedisExecutor{client: http.DefaultClient}
}

func (e *upstashRedisExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	restURL, token, err := e.readCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "upstash_redis.get":
		key, err := providers.ProviderInputString(req.Input, "key")
		if err != nil {
			return nil, err
		}
		result, err := e.command(ctx, restURL, token, []any{"GET", key}, false)
		if err != nil {
			return nil, err
		}
		if result == nil {
			return map[string]any{"value": nil}, nil
		}
		value, ok := result.(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Upstash Redis returned an invalid GET result.")
		}
		return map[string]any{"value": value}, nil
	case "upstash_redis.set":
		command, err := upstashRedisSetCommand(req.Input)
		if err != nil {
			return nil, err
		}
		result, err := e.command(ctx, restURL, token, command, false)
		if err != nil {
			return nil, err
		}
		if result != nil && result != "OK" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Upstash Redis returned an invalid SET result.")
		}
		return map[string]any{"stored": result == "OK"}, nil
	case "upstash_redis.delete":
		key, err := providers.ProviderInputString(req.Input, "key")
		if err != nil {
			return nil, err
		}
		deleted, err := e.booleanCommand(ctx, restURL, token, "DEL", key)
		if err != nil {
			return nil, err
		}
		return map[string]any{"deleted": deleted}, nil
	case "upstash_redis.exists":
		key, err := providers.ProviderInputString(req.Input, "key")
		if err != nil {
			return nil, err
		}
		exists, err := e.booleanCommand(ctx, restURL, token, "EXISTS", key)
		if err != nil {
			return nil, err
		}
		return map[string]any{"exists": exists}, nil
	case "upstash_redis.expire":
		key, err := providers.ProviderInputString(req.Input, "key")
		if err != nil {
			return nil, err
		}
		seconds, err := upstashRedisPositiveInteger(req.Input, "expirationSeconds", 0)
		if err != nil {
			return nil, err
		}
		updated, err := e.booleanCommand(ctx, restURL, token, "EXPIRE", key, seconds)
		if err != nil {
			return nil, err
		}
		return map[string]any{"updated": updated}, nil
	case "upstash_redis.ttl":
		key, err := providers.ProviderInputString(req.Input, "key")
		if err != nil {
			return nil, err
		}
		result, err := e.command(ctx, restURL, token, []any{"TTL", key}, false)
		if err != nil {
			return nil, err
		}
		ttl, err := upstashRedisIntegerResult(result, "TTL")
		if err != nil {
			return nil, err
		}
		return map[string]any{"ttlSeconds": ttl}, nil
	case "upstash_redis.scan":
		command, err := upstashRedisScanCommand(req.Input)
		if err != nil {
			return nil, err
		}
		result, err := e.command(ctx, restURL, token, command, false)
		if err != nil {
			return nil, err
		}
		cursor, keys, err := upstashRedisScanResult(result)
		if err != nil {
			return nil, err
		}
		return map[string]any{"nextCursor": cursor, "keys": keys, "complete": cursor == "0"}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity runs PING to prove the REST token works and reports the
// database host as the account identity.
func (e *upstashRedisExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	restURL, token, err := e.readCredential(credential)
	if err != nil {
		return "", err
	}
	result, err := e.command(ctx, restURL, token, []any{"PING"}, true)
	if err != nil {
		return "", err
	}
	if result != "PONG" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Upstash Redis returned an invalid PING result.")
	}

	return "upstash_redis:" + restURL.Hostname(), nil
}

func (e *upstashRedisExecutor) readCredential(credentials string) (*url.URL, string, error) {
	if strings.TrimSpace(credentials) == "" {
		return nil, "", contract.Errorf(contract.ErrCredentialInvalid, "The Upstash Redis Connection credential is required.")
	}
	var credential upstashRedisCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return nil, "", contract.Errorf(contract.ErrCredentialInvalid, "The Upstash Redis Connection credential must be a JSON object.")
	}
	restURL, err := e.normalizeRestURL(credential.RestURL)
	if err != nil {
		return nil, "", err
	}
	token := strings.TrimSpace(credential.RestToken)
	if token == "" {
		return nil, "", contract.Errorf(contract.ErrCredentialInvalid, "The Upstash Redis Connection credential needs restToken.")
	}

	return restURL, token, nil
}

// normalizeRestURL accepts only an https root URL on an official upstash.io
// host: no credentials, port, path, query, or fragment.
func (e *upstashRedisExecutor) normalizeRestURL(value string) (*url.URL, error) {
	suffix := e.hostSuffix
	if suffix == "" {
		suffix = upstashRedisHostnameSuffix
	}
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Upstash Redis Connection credential needs restUrl.")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Upstash Redis Connection restUrl must be an absolute https URL.")
	}
	switch {
	case parsed.Scheme != "https":
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Upstash Redis Connection restUrl must use https.")
	case parsed.User != nil:
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Upstash Redis Connection restUrl must not include credentials.")
	case parsed.Port() != "":
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Upstash Redis Connection restUrl must not include a port.")
	case parsed.Path != "" && parsed.Path != "/":
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Upstash Redis Connection restUrl must not include a path.")
	case parsed.RawQuery != "" || parsed.Fragment != "":
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Upstash Redis Connection restUrl must not include a query or fragment.")
	case !strings.HasSuffix(strings.ToLower(parsed.Hostname()), suffix):
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Upstash Redis Connection restUrl must use an official upstash.io endpoint.")
	}
	parsed.Path = ""

	return parsed, nil
}

func (e *upstashRedisExecutor) booleanCommand(ctx context.Context, restURL *url.URL, token, name, key string, extra ...int) (bool, error) {
	command := []any{name, key}
	for _, value := range extra {
		command = append(command, value)
	}
	result, err := e.command(ctx, restURL, token, command, false)
	if err != nil {
		return false, err
	}
	value, err := upstashRedisIntegerResult(result, name)
	if err != nil {
		return false, err
	}
	if value != 0 && value != 1 {
		return false, contract.Errorf(contract.ErrProviderRequest, "Upstash Redis returned an invalid %s result.", name)
	}

	return value == 1, nil
}

// command runs one Redis command through the REST API. validate maps a
// rejected token onto contract.ErrCredentialInvalid so the identity query can tell a
// bad credential from a transient failure.
func (e *upstashRedisExecutor) command(ctx context.Context, restURL *url.URL, token string, command []any, validate bool) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     restURL.String(),
		Body:    command,
		Headers: map[string]string{"authorization": "Bearer " + token},
	})
	if err != nil {
		return nil, err
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	record, _ := payload.(map[string]any)
	message := ""
	if record != nil {
		if text, ok := record["error"].(string); ok {
			message = text
		} else if text, ok := record["message"].(string); ok {
			message = text
		}
	}
	if status < 200 || status >= 300 {
		if message == "" {
			message = fmt.Sprintf("Upstash Redis request failed with HTTP %d.", status)
		}
		if upstashRedisQuotaMessage(message) {
			return nil, &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
		}
		if validate && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	if parseErr != nil {
		return nil, parseErr
	}
	if record == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Upstash Redis response must be an object.")
	}
	if message != "" {
		if upstashRedisQuotaMessage(message) {
			return nil, &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}
	result, ok := record["result"]
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Upstash Redis response is missing result.")
	}

	return result, nil
}

// upstashRedisQuotaMessage: Upstash reports quota and throttling as Redis
// errors inside a 400 response, so the message is the only retry signal.
func upstashRedisQuotaMessage(message string) bool {
	normalized := strings.ToLower(message)

	return strings.Contains(normalized, "limit exceeded") || strings.Contains(normalized, "connections exceeded")
}

func upstashRedisSetCommand(input map[string]any) ([]any, error) {
	key, err := providers.ProviderInputString(input, "key")
	if err != nil {
		return nil, err
	}
	value, ok := input["value"].(string)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "value must be a string.")
	}
	command := []any{"SET", key, value}
	if seconds, ok, err := providers.ProviderOptionalInt(input, "expirationSeconds"); err != nil {
		return nil, err
	} else if ok {
		if seconds < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "expirationSeconds must be greater than zero.")
		}
		command = append(command, "EX", seconds)
	}
	if condition := strings.TrimSpace(providers.ProviderOptionalString(input, "condition")); condition != "" {
		if condition != "NX" && condition != "XX" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "condition must be NX or XX.")
		}
		command = append(command, condition)
	}

	return command, nil
}

func upstashRedisScanCommand(input map[string]any) ([]any, error) {
	cursor := strings.TrimSpace(providers.ProviderOptionalString(input, "cursor"))
	if cursor == "" {
		cursor = "0"
	}
	command := []any{"SCAN", cursor}
	if match := strings.TrimSpace(providers.ProviderOptionalString(input, "match")); match != "" {
		command = append(command, "MATCH", match)
	}
	if count, ok, err := providers.ProviderOptionalInt(input, "count"); err != nil {
		return nil, err
	} else if ok {
		if count < 1 || count > 1000 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "count must be between 1 and 1000.")
		}
		command = append(command, "COUNT", count)
	}

	return command, nil
}

func upstashRedisPositiveInteger(input map[string]any, name string, maximum int) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	if value < 1 || (maximum > 0 && value > maximum) {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be greater than zero.", name)
	}

	return value, nil
}

func upstashRedisIntegerResult(result any, command string) (int, error) {
	value, ok := result.(float64)
	if !ok || value != float64(int(value)) {
		return 0, contract.Errorf(contract.ErrProviderRequest, "Upstash Redis returned an invalid %s result.", command)
	}

	return int(value), nil
}

func upstashRedisScanResult(result any) (string, []string, error) {
	pair, ok := result.([]any)
	if !ok || len(pair) != 2 {
		return "", nil, contract.Errorf(contract.ErrProviderRequest, "Upstash Redis returned an invalid SCAN result.")
	}
	cursor := ""
	switch value := pair[0].(type) {
	case string:
		cursor = value
	case float64:
		cursor = strconv.FormatFloat(value, 'f', -1, 64)
	default:
		return "", nil, contract.Errorf(contract.ErrProviderRequest, "Upstash Redis returned an invalid SCAN result.")
	}
	rawKeys, ok := pair[1].([]any)
	if !ok {
		return "", nil, contract.Errorf(contract.ErrProviderRequest, "Upstash Redis returned an invalid SCAN result.")
	}
	keys := make([]string, 0, len(rawKeys))
	for _, rawKey := range rawKeys {
		key, ok := rawKey.(string)
		if !ok {
			return "", nil, contract.Errorf(contract.ErrProviderRequest, "Upstash Redis returned an invalid SCAN key.")
		}
		keys = append(keys, key)
	}

	return cursor, keys, nil
}

// upstashRedisProxy forwards caller requests to the database REST URL with the
// stored token, reusing the bounded generic proxy.
type upstashRedisProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewUpstashRedisProxy() *upstashRedisProxy {
	return &upstashRedisProxy{forward: providers.NewHTTPProxyExecutor()}
}

func (p *upstashRedisProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	restURL, token, err := (&upstashRedisExecutor{}).readCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": restURL.String(), "apiKey": token})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Upstash Redis Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
