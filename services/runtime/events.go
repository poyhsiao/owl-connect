package runtime

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.laravel.com/model"

	"app/models"
)

const eventRequestMaxBodyBytes = 64 << 10

// Event verification deployment configuration (ADR-0003).
const (
	EnvEventVerifyToken    = "OWL_RUNTIME_EVENT_VERIFY_TOKEN"
	EnvSlackAppID          = "OWL_RUNTIME_SLACK_APP_ID"
	EnvSlackSigningSecret  = "OWL_RUNTIME_SLACK_SIGNING_SECRET"
	EnvBotFrameworkIssuer  = "OWL_RUNTIME_BOTFRAMEWORK_ISSUER"
	EnvBotFrameworkKeysURI = "OWL_RUNTIME_BOTFRAMEWORK_KEYS_URI"
)

// EventVerificationError carries the wire error code and HTTP status of a
// rejected provider event verification request.
type EventVerificationError struct {
	Code    string
	Status  int
	Message string
}

func (e *EventVerificationError) Error() string { return e.Message }

func eventFailure(code string, status int, message string) error {
	return &EventVerificationError{Code: code, Status: status, Message: message}
}

// VerifyEventToken compares the dedicated event verification bearer token in
// constant time on SHA-256 digests.
func VerifyEventToken(provided, expected string) bool {
	if provided == "" || expected == "" {
		return false
	}
	left := sha256.Sum256([]byte(provided))
	right := sha256.Sum256([]byte(expected))

	return subtle.ConstantTimeCompare(left[:], right[:]) == 1
}

func isTenDigits(s string) bool {
	if len(s) != 10 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func isSlackSignature(s string) bool {
	if !strings.HasPrefix(s, "v0=") || len(s) != 67 {
		return false
	}
	for _, r := range s[3:] {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return false
		}
	}
	return true
}

// VerifySlackEvent checks Slack's timestamp, HMAC signature and app id over the
// raw request body. Verification only: nothing is persisted or scheduled.
func VerifySlackEvent(timestamp, signature string, rawBody []byte, appID, signingSecret, contentType string, now time.Time) (map[string]any, error) {
	if len(rawBody) > eventRequestMaxBodyBytes {
		return nil, eventFailure("webhook_request_too_large", http.StatusRequestEntityTooLarge, "Slack request body exceeds 64 KiB.")
	}
	if !isTenDigits(timestamp) {
		return nil, eventFailure("invalid_webhook_timestamp", http.StatusUnauthorized, "Invalid or expired Slack request timestamp.")
	}
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil || abs(now.Unix()-seconds) > 300 {
		return nil, eventFailure("invalid_webhook_timestamp", http.StatusUnauthorized, "Invalid or expired Slack request timestamp.")
	}
	if !isSlackSignature(signature) || signingSecret == "" {
		return nil, eventFailure("invalid_webhook_signature", http.StatusUnauthorized, "Invalid Slack request signature.")
	}
	mac := hmac.New(sha256.New, []byte(signingSecret))
	mac.Write([]byte("v0:" + timestamp + ":"))
	mac.Write(rawBody)
	expected := "v0=" + hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(expected), []byte(signature)) {
		return nil, eventFailure("invalid_webhook_signature", http.StatusUnauthorized, "Invalid Slack request signature.")
	}

	mediaType := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	var payload map[string]any
	if mediaType == "application/x-www-form-urlencoded" {
		values, err := url.ParseQuery(string(rawBody))
		if err != nil {
			return nil, eventFailure("invalid_event_payload", http.StatusBadRequest, "Invalid Slack event envelope.")
		}
		payload = make(map[string]any, len(values))
		for key, list := range values {
			if len(list) > 0 {
				payload[key] = list[0]
			}
		}
	} else {
		if err := json.Unmarshal(rawBody, &payload); err != nil || payload == nil {
			return nil, eventFailure("invalid_event_payload", http.StatusBadRequest, "Invalid Slack event envelope.")
		}
	}
	isChallenge := payload["type"] == "url_verification"
	if !isChallenge && payload["type"] != "event_callback" {
		return nil, eventFailure("invalid_event_payload", http.StatusBadRequest, "Invalid Slack event envelope.")
	}
	if (!isChallenge || payload["api_app_id"] != nil) && payload["api_app_id"] != appID {
		return nil, eventFailure("webhook_app_mismatch", http.StatusForbidden, "Slack App ID does not match the configured application.")
	}
	challenge, _ := payload["challenge"].(string)
	if isChallenge && (challenge == "" || len(challenge) > 1024) {
		return nil, eventFailure("invalid_event_payload", http.StatusBadRequest, "Invalid Slack event envelope.")
	}
	if !isChallenge {
		challenge = ""
	}

	return map[string]any{"valid": true, "appId": appID, "challenge": challengeOrNull(challenge)}, nil
}

func challengeOrNull(challenge string) any {
	if challenge == "" {
		return nil
	}
	return challenge
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// BotFrameworkKeys resolves Bot Framework RS256 signing keys and their channel
// endorsements by key id.
type BotFrameworkKeys struct {
	Issuer  string
	JWKSURI string
	client  *http.Client

	mu    sync.Mutex
	keys  map[string]botFrameworkKey
	until time.Time
}

type botFrameworkKey struct {
	public       any
	endorsements []string
}

// NewBotFrameworkKeys builds a key resolver from deployment configuration.
// An empty keysURI uses Microsoft's published Bot Framework key set.
func NewBotFrameworkKeys(issuer, keysURI string) *BotFrameworkKeys {
	if issuer == "" {
		issuer = "https://api.botframework.com"
	}
	if keysURI == "" {
		keysURI = "https://login.botframework.com/v1/.well-known/keys"
	}

	return &BotFrameworkKeys{Issuer: issuer, JWKSURI: keysURI, client: &http.Client{Timeout: 5 * time.Second}}
}

func (k *BotFrameworkKeys) key(ctx context.Context, kid string) (botFrameworkKey, error) {
	k.mu.Lock()
	if k.keys != nil && time.Now().Before(k.until) {
		if key, ok := k.keys[kid]; ok {
			k.mu.Unlock()
			return key, nil
		}
	}
	k.mu.Unlock()

	entries, err := fetchJWKSEntries(ctx, k.client, k.JWKSURI)
	if err != nil {
		return botFrameworkKey{}, eventFailure("event_verification_unavailable", http.StatusBadGateway, "Bot Framework signing keys are unavailable.")
	}
	keys := make(map[string]botFrameworkKey, len(entries))
	for _, raw := range entries {
		id, _ := raw["kid"].(string)
		pub, err := parseJWK(raw)
		if id == "" || err != nil {
			continue
		}
		var endorsements []string
		if list, ok := raw["endorsements"].([]any); ok {
			for _, v := range list {
				if s, ok := v.(string); ok {
					endorsements = append(endorsements, s)
				}
			}
		}
		keys[id] = botFrameworkKey{public: pub, endorsements: endorsements}
	}
	k.mu.Lock()
	k.keys, k.until = keys, time.Now().Add(time.Hour)
	k.mu.Unlock()
	key, ok := keys[kid]
	if !ok {
		return botFrameworkKey{}, eventFailure("invalid_webhook_signature", http.StatusUnauthorized, "Invalid Bot Framework token.")
	}

	return key, nil
}

// VerifyTeamsEvent verifies a Bot Framework activity bearer token against one
// configured bot app id and the raw body.
func VerifyTeamsEvent(ctx context.Context, authorization string, rawBody []byte, appID string, keys *BotFrameworkKeys, now time.Time) (map[string]any, error) {
	if len(rawBody) > eventRequestMaxBodyBytes {
		return nil, eventFailure("webhook_request_too_large", http.StatusRequestEntityTooLarge, "Teams request body exceeds 64 KiB.")
	}
	fields := strings.Fields(authorization)
	if len(fields) != 2 || !strings.EqualFold(fields[0], "bearer") {
		return nil, eventFailure("invalid_webhook_signature", http.StatusUnauthorized, "Invalid Bot Framework token.")
	}
	token := fields[1]
	parsed, err := decodeJWTParts(token)
	if err != nil || parsed.header.Alg != "RS256" || parsed.header.Kid == "" {
		return nil, eventFailure("invalid_webhook_signature", http.StatusUnauthorized, "Invalid Bot Framework token.")
	}
	key, err := keys.key(ctx, parsed.header.Kid)
	if err != nil {
		return nil, err
	}
	if !verifySignature(key.public, parsed.header.Alg, parsed.digest[:], parsed.signature) {
		return nil, eventFailure("invalid_webhook_signature", http.StatusUnauthorized, "Invalid Bot Framework token.")
	}
	claims := parsed.claims
	if claims["iss"] != keys.Issuer {
		return nil, eventFailure("invalid_webhook_signature", http.StatusUnauthorized, "Invalid Bot Framework token.")
	}
	if claims["aud"] != appID {
		return nil, eventFailure("webhook_app_mismatch", http.StatusForbidden, "The token audience does not match the selected bot.")
	}
	exp, ok := numericClaim(claims["exp"])
	if !ok || !now.Before(time.Unix(int64(exp), 0).Add(jwtClockTolerance)) {
		return nil, eventFailure("invalid_webhook_timestamp", http.StatusUnauthorized, "The Bot Framework token is expired or not yet valid.")
	}
	if raw, exists := claims["nbf"]; exists {
		nbf, ok := numericClaim(raw)
		if !ok || now.Add(jwtClockTolerance).Before(time.Unix(int64(nbf), 0)) {
			return nil, eventFailure("invalid_webhook_timestamp", http.StatusUnauthorized, "The Bot Framework token is expired or not yet valid.")
		}
	}
	serviceURLClaim, _ := claims["serviceurl"].(string)
	if !validTeamsServiceURL(serviceURLClaim) {
		return nil, eventFailure("invalid_webhook_signature", http.StatusUnauthorized, "Invalid Bot Framework token.")
	}

	var activity map[string]any
	if err := json.Unmarshal(rawBody, &activity); err != nil || activity == nil {
		return nil, eventFailure("invalid_event_payload", http.StatusBadRequest, "Invalid Teams activity.")
	}
	serviceURL, _ := activity["serviceUrl"].(string)
	if serviceURL == "" {
		return nil, eventFailure("invalid_event_payload", http.StatusBadRequest, "Invalid Teams activity.")
	}
	if serviceURL != serviceURLClaim {
		return nil, eventFailure("invalid_webhook_signature", http.StatusUnauthorized, "Invalid Bot Framework token.")
	}
	channelID, _ := activity["channelId"].(string)
	if channelID != "" && len(key.endorsements) > 0 {
		found := false
		for _, e := range key.endorsements {
			if e == channelID {
				found = true
				break
			}
		}
		if !found {
			return nil, eventFailure("invalid_webhook_signature", http.StatusUnauthorized, "Invalid Bot Framework token.")
		}
	}

	return map[string]any{"valid": true, "appId": appID, "serviceUrl": serviceURL, "channelId": channelOrNull(channelID)}, nil
}

// teamsBotAllowedServiceHosts mirrors the Bot Connector hosts accepted by the
// Teams Bot executor, so a verified token cannot steer later egress elsewhere.
var teamsBotAllowedServiceHosts = []string{
	"smba.trafficmanager.net",
	"teams.microsoft.com",
	"teams.microsoft.us",
}

func validTeamsServiceURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Port() != "" {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	for _, allowed := range teamsBotAllowedServiceHosts {
		if host == allowed || strings.HasSuffix(host, "."+allowed) {
			return true
		}
	}
	return false
}

func channelOrNull(channel string) any {
	if channel == "" {
		return nil
	}
	return channel
}

// TeamsBotAppIDs returns the distinct app ids configured on active local
// custom_credential connections for microsoft_teams_bot in one Workspace.
func TeamsBotAppIDs(ctx context.Context, workspaceID int64) ([]string, error) {
	rows, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(workspaceID)).
		WhereEq("provider", "microsoft_teams_bot").
		WhereEq("status", models.ConnectionActive).
		WhereEq("auth_type", models.AuthCustomCredential).
		Get(ctx)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	ids := make([]string, 0)
	for _, c := range rows {
		var values map[string]string
		if err := json.Unmarshal([]byte(c.CredentialJSON()), &values); err != nil {
			continue
		}
		appID := strings.TrimSpace(values["appId"])
		if appID != "" && !seen[appID] {
			seen[appID] = true
			ids = append(ids, appID)
		}
	}

	return ids, nil
}

// VerifyTeamsEventForConfiguredBots verifies an activity against every
// configured Teams bot app id in one Workspace, accepting the one whose
// audience matches.
func VerifyTeamsEventForConfiguredBots(ctx context.Context, workspaceID int64, authorization string, rawBody []byte, keys *BotFrameworkKeys, now time.Time) (map[string]any, error) {
	appIDs, err := TeamsBotAppIDs(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	if len(appIDs) == 0 {
		return nil, eventFailure("event_verification_not_configured", http.StatusConflict, "Connect a Microsoft Teams Bot account with its Application (client) ID first.")
	}
	var lastErr error
	for _, appID := range appIDs {
		result, err := VerifyTeamsEvent(ctx, authorization, rawBody, appID, keys, now)
		if err == nil {
			return result, nil
		}
		lastErr = err
		var failure *EventVerificationError
		if errors.As(err, &failure) && failure.Code == "event_verification_unavailable" {
			return nil, err
		}
	}

	return nil, lastErr
}
