package providers

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
)

// TriggerMap reads a JSON object value.
func TriggerMap(value any) (map[string]any, bool) {
	object, ok := value.(map[string]any)
	return object, ok && object != nil
}

// TriggerStringList reads an array of strings.
func TriggerStringList(value any) ([]string, bool) {
	items, ok := value.([]any)
	if !ok {
		if strings, ok := value.([]string); ok {
			return append([]string(nil), strings...), true
		}
		return nil, false
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			return nil, false
		}
		out = append(out, text)
	}
	return out, true
}

// TriggerStringMap reads an object whose values are strings.
func TriggerStringMap(value any) (map[string]string, bool) {
	object, ok := TriggerMap(value)
	if !ok {
		return nil, false
	}
	out := make(map[string]string, len(object))
	for key, item := range object {
		text, ok := item.(string)
		if !ok || len(text) > 8192 {
			return nil, false
		}
		name := strings.ToLower(key)
		if _, duplicate := out[name]; duplicate {
			return nil, false
		}
		out[name] = text
	}
	return out, true
}

// TriggerInt64 reads an integer JSON number.
func TriggerInt64(value any) (int64, bool) {
	switch v := value.(type) {
	case float64:
		if v == float64(int64(v)) {
			return int64(v), true
		}
	case int64:
		return v, true
	case int:
		return int64(v), true
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n, true
		}
	}
	return 0, false
}

// TriggerCloneMap deep-copies a JSON-compatible map through JSON so callers
// cannot alias nested state.
func TriggerCloneMap(value map[string]any) map[string]any {
	if value == nil {
		return map[string]any{}
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return map[string]any{}
	}
	return out
}

// TriggerVerifyHMAC verifies a hex HMAC-SHA256 (or SHA-1) signature.
func TriggerVerifyHMAC(body []byte, signature, secret string, useSHA1 bool) bool {
	if secret == "" || signature == "" {
		return false
	}
	lower := strings.ToLower(signature)
	var expected string
	if useSHA1 {
		if len(lower) != 40 {
			return false
		}
		mac := hmac.New(sha1.New, []byte(secret))
		mac.Write(body)
		expected = hex.EncodeToString(mac.Sum(nil))
	} else {
		if len(lower) != 64 {
			return false
		}
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		expected = hex.EncodeToString(mac.Sum(nil))
	}
	return subtle.ConstantTimeCompare([]byte(lower), []byte(expected)) == 1
}

// TriggerVerifyBase64HMAC verifies a base64-encoded HMAC-SHA256 signature.
func TriggerVerifyBase64HMAC(body []byte, signature, secret string) bool {
	if secret == "" || signature == "" {
		return false
	}
	candidate, err := base64.StdEncoding.DecodeString(signature)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return subtle.ConstantTimeCompare(candidate, mac.Sum(nil)) == 1
}

// triggerCanonicalMaxDepth bounds nesting so a small payload cannot force
// unbounded recursion while a provider signature is canonicalized.
const triggerCanonicalMaxDepth = 512

type triggerCanonicalValue struct {
	kind   byte
	scalar string
	object []triggerCanonicalEntry
	array  []triggerCanonicalValue
}

type triggerCanonicalEntry struct {
	key   string
	value triggerCanonicalValue
}

// TriggerCanonicalJSON re-serializes one parsed JSON value with JavaScript
// JSON.stringify semantics: canonical integer-index keys come first in numeric
// order, remaining object keys keep insertion order, numbers and string escapes
// are normalized, and HTML characters are not escaped.
// shortcut: lone surrogate escapes are normalized by Go's JSON decoder, upgrade if a provider signs them.
func TriggerCanonicalJSON(raw []byte) ([]byte, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	token, err := dec.Token()
	if err != nil {
		return nil, false
	}
	value, ok := triggerParseCanonicalJSON(dec, token, 0)
	if !ok {
		return nil, false
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, false
	}
	var out bytes.Buffer
	triggerWriteCanonicalValue(&out, value)
	return out.Bytes(), true
}

func triggerParseCanonicalJSON(dec *json.Decoder, token json.Token, depth int) (triggerCanonicalValue, bool) {
	if depth > triggerCanonicalMaxDepth {
		return triggerCanonicalValue{}, false
	}
	switch value := token.(type) {
	case json.Delim:
		switch value {
		case '{':
			parsed := triggerCanonicalValue{kind: 'o'}
			positions := make(map[string]int)
			for dec.More() {
				keyToken, err := dec.Token()
				if err != nil {
					return triggerCanonicalValue{}, false
				}
				key, ok := keyToken.(string)
				if !ok {
					return triggerCanonicalValue{}, false
				}
				next, err := dec.Token()
				if err != nil {
					return triggerCanonicalValue{}, false
				}
				item, ok := triggerParseCanonicalJSON(dec, next, depth+1)
				if !ok {
					return triggerCanonicalValue{}, false
				}
				if index, exists := positions[key]; exists {
					parsed.object[index].value = item
				} else {
					positions[key] = len(parsed.object)
					parsed.object = append(parsed.object, triggerCanonicalEntry{key: key, value: item})
				}
			}
			closing, err := dec.Token()
			if err != nil || closing != json.Delim('}') {
				return triggerCanonicalValue{}, false
			}
			return parsed, true
		case '[':
			parsed := triggerCanonicalValue{kind: 'a'}
			for dec.More() {
				next, err := dec.Token()
				if err != nil {
					return triggerCanonicalValue{}, false
				}
				item, ok := triggerParseCanonicalJSON(dec, next, depth+1)
				if !ok {
					return triggerCanonicalValue{}, false
				}
				parsed.array = append(parsed.array, item)
			}
			closing, err := dec.Token()
			if err != nil || closing != json.Delim(']') {
				return triggerCanonicalValue{}, false
			}
			return parsed, true
		default:
			return triggerCanonicalValue{}, false
		}
	case string:
		return triggerCanonicalValue{kind: 's', scalar: value}, true
	case json.Number:
		number, err := strconv.ParseFloat(string(value), 64)
		if err != nil || math.IsInf(number, 0) || math.IsNaN(number) {
			return triggerCanonicalValue{}, false
		}
		return triggerCanonicalValue{kind: 'n', scalar: triggerCanonicalNumber(number)}, true
	case bool:
		if value {
			return triggerCanonicalValue{kind: 'b', scalar: "true"}, true
		}
		return triggerCanonicalValue{kind: 'b', scalar: "false"}, true
	case nil:
		return triggerCanonicalValue{kind: 'z', scalar: "null"}, true
	default:
		return triggerCanonicalValue{}, false
	}
}

func triggerWriteCanonicalValue(out *bytes.Buffer, value triggerCanonicalValue) {
	switch value.kind {
	case 'o':
		out.WriteByte('{')
		indexes := make([]int, 0, len(value.object))
		others := make([]int, 0, len(value.object))
		for index, item := range value.object {
			if _, ok := triggerJSIndexKey(item.key); ok {
				indexes = append(indexes, index)
			} else {
				others = append(others, index)
			}
		}
		// ECMAScript orders canonical integer-index keys numerically first,
		// then remaining keys in insertion order.
		sort.Slice(indexes, func(a, b int) bool {
			left, _ := triggerJSIndexKey(value.object[indexes[a]].key)
			right, _ := triggerJSIndexKey(value.object[indexes[b]].key)
			return left < right
		})
		order := append(indexes, others...)
		for position, index := range order {
			if position > 0 {
				out.WriteByte(',')
			}
			item := value.object[index]
			triggerWriteCanonicalString(out, item.key)
			out.WriteByte(':')
			triggerWriteCanonicalValue(out, item.value)
		}
		out.WriteByte('}')
	case 'a':
		out.WriteByte('[')
		for index, item := range value.array {
			if index > 0 {
				out.WriteByte(',')
			}
			triggerWriteCanonicalValue(out, item)
		}
		out.WriteByte(']')
	case 's':
		triggerWriteCanonicalString(out, value.scalar)
	default:
		out.WriteString(value.scalar)
	}
}

func triggerJSIndexKey(key string) (uint64, bool) {
	if key == "" || (len(key) > 1 && key[0] == '0') {
		return 0, false
	}
	for index := range len(key) {
		if key[index] < '0' || key[index] > '9' {
			return 0, false
		}
	}
	number, err := strconv.ParseUint(key, 10, 64)
	if err != nil || number > 1<<32-2 {
		return 0, false
	}
	return number, true
}

// triggerCanonicalNumber follows ECMAScript Number::toString for finite doubles.
func triggerCanonicalNumber(number float64) string {
	if number == 0 {
		return "0"
	}
	sign := ""
	if number < 0 {
		sign = "-"
		number = -number
	}
	scientific := strconv.FormatFloat(number, 'e', -1, 64)
	exponentIndex := strings.IndexByte(scientific, 'e')
	digits := strings.ReplaceAll(scientific[:exponentIndex], ".", "")
	exponent, _ := strconv.Atoi(scientific[exponentIndex+1:])
	n := exponent + 1
	k := len(digits)
	switch {
	case k <= n && n <= 21:
		return sign + digits + strings.Repeat("0", n-k)
	case 0 < n && n <= 21:
		return sign + digits[:n] + "." + digits[n:]
	case -6 < n && n <= 0:
		return sign + "0." + strings.Repeat("0", -n) + digits
	default:
		mantissa := digits[:1]
		if k > 1 {
			mantissa += "." + digits[1:]
		}
		if n-1 >= 0 {
			return sign + mantissa + "e+" + strconv.Itoa(n-1)
		}
		return sign + mantissa + "e-" + strconv.Itoa(1-n)
	}
}

func triggerWriteCanonicalString(out *bytes.Buffer, value string) {
	out.WriteByte('"')
	for _, r := range value {
		switch {
		case r == '"':
			out.WriteString(`\"`)
		case r == '\\':
			out.WriteString(`\\`)
		case r == '\b':
			out.WriteString(`\b`)
		case r == '\f':
			out.WriteString(`\f`)
		case r == '\n':
			out.WriteString(`\n`)
		case r == '\r':
			out.WriteString(`\r`)
		case r == '\t':
			out.WriteString(`\t`)
		case r < 0x20:
			fmt.Fprintf(out, `\u%04x`, r)
		default:
			out.WriteRune(r)
		}
	}
	out.WriteByte('"')
}

// TriggerSameSecret compares two secrets in constant time.
func TriggerSameSecret(a, b string) bool {
	return len(a) == len(b) && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// TriggerVerifyJWT verifies an HS256 JWT and requires an unexpired exp claim.
func TriggerVerifyJWT(token, secret string, now time.Time) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || secret == "" {
		return false
	}
	headerRaw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return false
	}
	var header struct {
		Alg string `json:"alg"`
	}
	if json.Unmarshal(headerRaw, &header) != nil || header.Alg != "HS256" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(parts[0] + "." + parts[1]))
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || subtle.ConstantTimeCompare(signature, mac.Sum(nil)) != 1 {
		return false
	}
	claimsRaw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return false
	}
	var claims struct {
		Exp *float64 `json:"exp"`
	}
	if json.Unmarshal(claimsRaw, &claims) != nil || claims.Exp == nil {
		return false
	}
	return now.Unix() < int64(*claims.Exp)
}

type triggerSourceConsumer struct {
	ID     string         `json:"id"`
	Config map[string]any `json:"config"`
}

type triggerSourceRequest struct {
	Action      string
	Input       map[string]any
	Source      contract.TriggerSourceConfiguration
	Config      map[string]any
	EndpointURL string
	Headers     map[string]string
	RawBody     string
	Consumers   []triggerSourceConsumer
}

func readTriggerSourceRequest(request map[string]any) (triggerSourceRequest, error) {
	if request == nil {
		return triggerSourceRequest{}, contract.Errorf(contract.ErrInvalidInput, "Invalid event source operation.")
	}
	action, _ := request["action"].(string)
	parsed := triggerSourceRequest{Action: action}
	if input, ok := request["input"]; ok {
		object, ok := TriggerMap(input)
		if !ok {
			return parsed, contract.Errorf(contract.ErrInvalidInput, "Invalid event source configuration.")
		}
		parsed.Input = object
	}
	if raw, ok := request["source"]; ok {
		switch typed := raw.(type) {
		case contract.TriggerSourceConfiguration:
			parsed.Source = typed
		case *contract.TriggerSourceConfiguration:
			if typed != nil {
				parsed.Source = *typed
			}
		default:
			source, err := readTriggerSourceConfiguration(raw)
			if err != nil {
				return parsed, err
			}
			parsed.Source = source
		}
	}
	if config, ok := request["config"]; ok {
		object, ok := TriggerMap(config)
		if !ok {
			return parsed, contract.Errorf(contract.ErrInvalidInput, "Invalid Trigger configuration.")
		}
		parsed.Config = object
	}
	if endpoint, ok := request["endpointUrl"]; ok {
		text, ok := endpoint.(string)
		if !ok {
			return parsed, contract.Errorf(contract.ErrInvalidInput, "endpointUrl must be a string.")
		}
		parsed.EndpointURL = text
	}
	if headers, ok := request["headers"]; ok && headers != nil {
		parsedHeaders, valid := TriggerStringMap(headers)
		if !valid {
			return parsed, contract.Errorf(contract.ErrInvalidInput, "Invalid event source headers.")
		}
		parsed.Headers = parsedHeaders
	}
	if rawBody, ok := request["rawBody"].(string); ok {
		parsed.RawBody = rawBody
	}
	if consumers, ok := request["consumers"].([]any); ok {
		for _, item := range consumers {
			object, ok := TriggerMap(item)
			if !ok {
				continue
			}
			id, _ := object["id"].(string)
			config, _ := TriggerMap(object["config"])
			parsed.Consumers = append(parsed.Consumers, triggerSourceConsumer{ID: id, Config: config})
		}
	}
	return parsed, nil
}

func readTriggerSourceConfiguration(value any) (contract.TriggerSourceConfiguration, error) {
	object, ok := TriggerMap(value)
	if !ok {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Invalid event source configuration.")
	}
	identity, _ := object["identity"].(string)
	if identity == "" {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Invalid event source configuration.")
	}
	eventTypes, ok := TriggerStringList(object["eventTypes"])
	if !ok {
		return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Invalid event source configuration.")
	}
	config := map[string]any{}
	if rawConfig := object["config"]; rawConfig != nil {
		var ok bool
		config, ok = TriggerMap(rawConfig)
		if !ok {
			return contract.TriggerSourceConfiguration{}, contract.Errorf(contract.ErrInvalidInput, "Invalid event source configuration.")
		}
	}
	secrets, ok := TriggerMap(object["secrets"])
	if !ok {
		secrets = map[string]any{}
	}
	state, ok := TriggerMap(object["state"])
	if !ok {
		state = map[string]any{}
	}
	return contract.TriggerSourceConfiguration{
		Identity:   identity,
		EventTypes: eventTypes,
		Config:     TriggerCloneMap(config),
		Secrets:    TriggerCloneMap(secrets),
		State:      TriggerCloneMap(state),
	}, nil
}

func projectTriggerSource(def contract.TriggerSource, source contract.TriggerSourceConfiguration, now time.Time) contract.TriggerSourceConfiguration {
	state := TriggerCloneMap(source.State)
	state["projection"] = map[string]any{
		"view":  def.View(source, now),
		"ready": def.Ready(source, now),
	}
	source.State = state
	// Secrets are accepted on input but never returned to callers.
	source.Secrets = nil
	return source
}

// ExecuteTriggerSourceOperation implements the shared source protocol for a
// provider source definition.
func ExecuteTriggerSourceOperation(
	ctx context.Context,
	def contract.TriggerSource,
	request map[string]any,
	accountID string,
	now time.Time,
	hooks contract.TriggerSourceHooks,
) (any, error) {
	if def == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "This Trigger has no shared event source protocol.")
	}
	parsed, err := readTriggerSourceRequest(request)
	if err != nil {
		return nil, err
	}
	switch parsed.Action {
	case "initialize":
		configuration, err := def.Initialize(parsed.Input, accountID)
		if err != nil {
			return nil, err
		}
		if verifier, ok := def.(contract.TriggerSourceIdentityVerifier); ok && hooks.Identity != nil {
			configuration, err = verifier.VerifyIdentity(ctx, configuration, hooks.Identity)
			if err != nil {
				return nil, err
			}
		}
		return map[string]any{"source": projectTriggerSource(def, configuration, now)}, nil
	case "update":
		configuration, err := def.Update(parsed.Source, parsed.Input)
		if err != nil {
			return nil, err
		}
		return map[string]any{"source": projectTriggerSource(def, configuration, now)}, nil
	case "inspect":
		return map[string]any{"source": projectTriggerSource(def, parsed.Source, now)}, nil
	case "prepare":
		expected := parsed.Source.Identity
		if account, ok := parsed.Source.Config["accountId"].(string); ok && account != "" {
			expected = account
		}
		if accountID != expected {
			return nil, contract.Errorf(contract.ErrTriggerConnectionError, "The source Connection requires reauthorization.")
		}
		source := parsed.Source
		if verifier, ok := def.(contract.TriggerSourceIdentityVerifier); ok && hooks.Identity != nil {
			source, err = verifier.VerifyIdentity(ctx, source, hooks.Identity)
			if err != nil {
				return nil, err
			}
		}
		if !def.Managed() && !def.Ready(source, now) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Verify the event source before publishing.")
		}
		requested, ok := parsed.Config["eventTypes"].([]any)
		if !ok {
			if list, ok := TriggerStringList(parsed.Config["eventTypes"]); ok {
				for _, event := range list {
					if !TriggerContainsString(source.EventTypes, event) {
						return nil, contract.Errorf(contract.ErrInvalidInput, "Configure the requested events on the event source first.")
					}
				}
			} else {
				return nil, contract.Errorf(contract.ErrInvalidInput, "Configure the requested events on the event source first.")
			}
		} else {
			for _, item := range requested {
				event, _ := item.(string)
				if event == "" || !TriggerContainsString(source.EventTypes, event) {
					return nil, contract.Errorf(contract.ErrInvalidInput, "Configure the requested events on the event source first.")
				}
			}
		}
		subscriptions := []contract.TriggerResourceSubscription{}
		if resourceProvider, ok := def.(contract.TriggerSourceResourceProvider); ok {
			subscriptions, err = resourceProvider.Resources(source, parsed.Config, parsed.EndpointURL)
			if err != nil {
				return nil, err
			}
			if subscriptions == nil {
				subscriptions = []contract.TriggerResourceSubscription{}
			}
		}
		return map[string]any{
			"source":        projectTriggerSource(def, source, now),
			"subscriptions": subscriptions,
		}, nil
	case "receive":
		body, err := base64.StdEncoding.DecodeString(parsed.RawBody)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid event source request body.")
		}
		if len(body) > def.MaximumBodyBytes() {
			return map[string]any{"response": contract.TriggerSourceResponse{Status: 413, Body: ""}}, nil
		}
		result, err := def.Receive(ctx, parsed.Source, body, parsed.Headers, now, hooks)
		if err != nil {
			var rejection *contract.TriggerSourceRejection
			if errors.As(err, &rejection) {
				return map[string]any{"response": contract.TriggerSourceResponse{Status: 401, Body: ""}}, nil
			}
			return nil, err
		}
		source := parsed.Source
		if result.State != nil {
			source.State = result.State
		}
		projected := projectTriggerSource(def, source, now)
		if result.Response != nil {
			response := *result.Response
			if response.Status == 0 {
				response.Status = 200
			}
			return map[string]any{"source": projected, "response": response}, nil
		}
		if result.Event == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid event source receive result.")
		}
		matches := make([]string, 0)
		for _, consumer := range parsed.Consumers {
			if def.Matches(consumer.Config, *result.Event) {
				matches = append(matches, consumer.ID)
			}
		}
		event := map[string]any{
			"id":      result.Event.ID,
			"type":    result.Event.Type,
			"payload": result.Event.Payload,
			"matches": matches,
		}
		if result.Event.Ordering != nil {
			event["ordering"] = map[string]any{
				"key":     result.Event.Ordering.Key,
				"version": result.Event.Ordering.Version,
			}
		}
		return map[string]any{"source": projected, "event": event}, nil
	default:
		return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid event source operation.")
	}
}

// TriggerContainsString reports whether values contains target.
func TriggerContainsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// TriggerConfigString reads a string field from a source config map.
func TriggerConfigString(config map[string]any, key string) string {
	value, _ := config[key].(string)
	return value
}

// TriggerSourceSecretString reads a source secret string.
func TriggerSourceSecretString(source contract.TriggerSourceConfiguration, key string) string {
	value, _ := source.Secrets[key].(string)
	return value
}

// TriggerSourceNumber reports whether value is a JSON integer number.
func TriggerSourceNumber(value any) bool {
	_, ok := TriggerInt64(value)
	return ok
}

// TriggerSourceVerifiedAt formats a source state verifiedAt timestamp.
func TriggerSourceVerifiedAt(state map[string]any) any {
	value, ok := state["verifiedAt"]
	if !ok || !TriggerSourceNumber(value) {
		return nil
	}
	millis, _ := TriggerInt64(value)
	return time.UnixMilli(millis).UTC().Format("2006-01-02T15:04:05.000Z")
}
