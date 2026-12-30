package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/httpclient"
	"go.laravel.com/model"

	"app/models"
)

// DefaultDiscoveryURL is the default Marketplace discovery document.
const DefaultDiscoveryURL = "https://connector.oomol.com/.well-known/oomol-connector-marketplace"

const maximumDiscoveryBytes = 4 * 1024 * 1024

// MarketplaceError is a failure at the Marketplace configuration or
// execution boundary. Status is the HTTP status the management API maps it to.
type MarketplaceError struct {
	Code       string
	Message    string
	Status     int
	Details    any
	RetryAfter string
}

func (e *MarketplaceError) Error() string {
	if e.Message != "" {
		return e.Message
	}

	return e.Code
}

// MarketplaceDiscovery is the parsed Marketplace discovery document.
type MarketplaceDiscovery struct {
	Version  int      `json:"version"`
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Pricing  string   `json:"pricing"`
	Validate string   `json:"-"`
	Endpoint string   `json:"-"`
	Actions  []string `json:"actions"`
}

// MarketplaceDiscoverySummary is the public summary of the default discovery.
type MarketplaceDiscoverySummary struct {
	Version int      `json:"version"`
	Name    string   `json:"name"`
	Actions []string `json:"actions"`
}

// MarketplaceInfo is the redacted Marketplace identity shown in state.
type MarketplaceInfo struct {
	Version int    `json:"version"`
	ID      string `json:"id"`
	Name    string `json:"name"`
	Pricing string `json:"pricing"`
}

// MarketplaceState is the redacted current Marketplace configuration state.
type MarketplaceState struct {
	Configured              bool             `json:"configured"`
	Enabled                 bool             `json:"enabled"`
	DiscoveryURL            string           `json:"discoveryUrl"`
	Status                  string           `json:"status"`
	Marketplace             *MarketplaceInfo `json:"marketplace,omitempty"`
	CompatibleActionCount   int              `json:"compatibleActionCount"`
	CompatibleProviderCount int              `json:"compatibleProviderCount"`
	Error                   string           `json:"error,omitempty"`
}

// MarketplaceConfigInput is one configure request; nil fields keep the stored
// value.
type MarketplaceConfigInput struct {
	DiscoveryURL *string
	APIKey       *string
	Enabled      *bool
}

// MarketplacePreferenceView is one Workspace provider preference.
type MarketplacePreferenceView struct {
	Service string `json:"service"`
	Enabled bool   `json:"enabled"`
}

// MarketplaceVirtualConnection describes a Marketplace-backed connection for
// a provider the Workspace can use.
type MarketplaceVirtualConnection struct {
	ID          string
	Alias       string
	Service     string
	DisplayName string
	Pricing     string
}

type marketplaceSnapshot struct {
	discoveryURL    string
	definition      MarketplaceDiscovery
	apiKey          string
	actions         map[string]bool
	actionsBySvc    map[string]map[string]bool
	allowlist       map[string]bool
	allowlistActive bool
}

// Marketplace owns the validated Marketplace configuration and the current
// process snapshot. Configuration is platform-wide; provider preferences are
// Workspace-scoped.
type Marketplace struct {
	Catalog *Catalog

	mu       sync.Mutex
	loaded   bool
	snapshot *marketplaceSnapshot
	state    MarketplaceState
}

// NewMarketplace builds a Marketplace manager over the catalog.
func NewMarketplace(c *Catalog) *Marketplace {
	return &Marketplace{
		Catalog: c,
		state: MarketplaceState{
			DiscoveryURL: DefaultDiscoveryURL,
			Status:       "disabled",
		},
	}
}

// Load initializes the in-process snapshot from stored configuration once.
// Activation failures are reflected in state, never returned as errors.
func (m *Marketplace) Load(ctx context.Context) error {
	m.mu.Lock()
	if m.loaded {
		m.mu.Unlock()
		return nil
	}
	m.mu.Unlock()
	setting, err := currentMarketplaceSetting(ctx)
	if err != nil {
		return err
	}
	nextState := MarketplaceState{DiscoveryURL: DefaultDiscoveryURL, Status: "disabled"}
	var nextSnapshot *marketplaceSnapshot
	if setting != nil {
		nextState = MarketplaceState{
			Configured:   true,
			Enabled:      setting.Enabled,
			DiscoveryURL: discoveryURLValue(setting),
			Status:       "disabled",
		}
		if setting.Enabled {
			snapshot, state, activateErr := m.activate(ctx, discoveryURLValue(setting), setting.APIKeyValue(), setting.Providers.V)
			if activateErr != nil {
				nextSnapshot = nil
				nextState = MarketplaceState{
					Configured:   true,
					Enabled:      true,
					DiscoveryURL: discoveryURLValue(setting),
					Status:       "unavailable",
					Error:        activateErr.Error(),
				}
				if marketplaceCode(activateErr) == "marketplace_auth_error" {
					nextState.Status = "auth_error"
				}
			} else {
				nextSnapshot, nextState = snapshot, state
			}
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.loaded {
		return nil
	}
	m.loaded = true
	m.snapshot = nextSnapshot
	m.state = nextState

	return nil
}

// State returns the redacted current state.
func (m *Marketplace) State(ctx context.Context) (MarketplaceState, error) {
	if err := m.Load(ctx); err != nil {
		return MarketplaceState{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.state, nil
}

// DefaultDiscovery returns the default Marketplace discovery summary.
func (m *Marketplace) DefaultDiscovery(ctx context.Context) (*MarketplaceDiscoverySummary, error) {
	discovery, err := m.discover(ctx, DefaultDiscoveryURL)
	if err != nil {
		return nil, err
	}

	return &MarketplaceDiscoverySummary{Version: 1, Name: discovery.Name, Actions: discovery.Actions}, nil
}

// Configure validates and stores the Marketplace configuration.
func (m *Marketplace) Configure(ctx context.Context, input MarketplaceConfigInput) (MarketplaceState, error) {
	if err := m.Load(ctx); err != nil {
		return MarketplaceState{}, err
	}
	previous, err := currentMarketplaceSetting(ctx)
	if err != nil {
		return MarketplaceState{}, err
	}
	discoveryURL := DefaultDiscoveryURL
	if previous != nil && discoveryURLValue(previous) != "" {
		discoveryURL = discoveryURLValue(previous)
	}
	if input.DiscoveryURL != nil && strings.TrimSpace(*input.DiscoveryURL) != "" {
		discoveryURL = strings.TrimSpace(*input.DiscoveryURL)
	}
	discoveryURL, err = normalizeDiscoveryURL(ctx, discoveryURL)
	if err != nil {
		return MarketplaceState{}, err
	}
	apiKey := ""
	if input.APIKey != nil {
		apiKey = strings.TrimSpace(*input.APIKey)
	}
	if previous != nil && discoveryURL != discoveryURLValue(previous) && apiKey == "" {
		return MarketplaceState{}, &MarketplaceError{Code: "invalid_input", Message: "A new apiKey is required when changing the discovery URL.", Status: http.StatusBadRequest}
	}
	if apiKey == "" && previous != nil {
		apiKey = previous.APIKeyValue()
	}
	if apiKey == "" {
		return MarketplaceState{}, &MarketplaceError{Code: "invalid_input", Message: "apiKey is required.", Status: http.StatusBadRequest}
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	var nextSnapshot *marketplaceSnapshot
	nextState := MarketplaceState{DiscoveryURL: discoveryURL, Status: "disabled"}
	if enabled {
		var allowlist []string
		if previous != nil {
			allowlist = previous.Providers.V
		}
		snapshot, state, err := m.activate(ctx, discoveryURL, apiKey, allowlist)
		if err != nil {
			return MarketplaceState{}, err
		}
		nextSnapshot, nextState = snapshot, state
	} else {
		nextState = MarketplaceState{
			Configured:   true,
			Enabled:      false,
			DiscoveryURL: discoveryURL,
			Status:       "disabled",
		}
	}
	if err := m.storeConfig(ctx, previous, discoveryURL, apiKey, enabled); err != nil {
		return MarketplaceState{}, err
	}
	m.mu.Lock()
	m.loaded = true
	m.snapshot = nextSnapshot
	m.state = nextState
	m.mu.Unlock()

	return nextState, nil
}

// Remove deletes the stored Marketplace configuration and clears the snapshot.
func (m *Marketplace) Remove(ctx context.Context) (MarketplaceState, error) {
	if _, err := model.Query[models.MarketplaceSetting]().Delete(ctx); err != nil {
		return MarketplaceState{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loaded = true
	m.snapshot = nil
	m.state = MarketplaceState{DiscoveryURL: DefaultDiscoveryURL, Status: "disabled"}

	return m.state, nil
}

// SupportsAction reports whether the current snapshot can execute actionID.
func (m *Marketplace) SupportsAction(actionID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshot != nil && m.snapshot.actions[actionID]
}

// ConnectionAlias returns the virtual Marketplace connection alias.
func (m *Marketplace) ConnectionAlias() (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.snapshot == nil {
		return "", false
	}

	return "marketplace_" + m.snapshot.definition.ID, true
}

// AcceptsConnectionID reports whether id is the virtual connection ID for
// service in the active Marketplace snapshot.
func (m *Marketplace) AcceptsConnectionID(id, service string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshot != nil && id == "marketplace:"+m.snapshot.definition.ID+":"+service
}

// MarketplaceID returns the active Marketplace identity.
func (m *Marketplace) MarketplaceID() (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.snapshot == nil {
		return "", false
	}

	return m.snapshot.definition.ID, true
}

// ProviderAvailable reports whether one Workspace can use Marketplace actions
// for a service.
func (m *Marketplace) ProviderAvailable(ctx context.Context, workspaceID int64, service string) (bool, error) {
	if err := m.Load(ctx); err != nil {
		return false, err
	}
	m.mu.Lock()
	snapshot := m.snapshot
	m.mu.Unlock()
	if snapshot == nil || len(snapshot.actionsBySvc[service]) == 0 {
		return false, nil
	}
	if snapshot.allowlistActive && !snapshot.allowlist[service] {
		return false, nil
	}
	enabled, err := workspaceProviderEnabled(ctx, workspaceID, service)
	if err != nil {
		return false, err
	}

	return enabled, nil
}

// VirtualConnections lists Marketplace virtual connections available to one
// Workspace.
func (m *Marketplace) VirtualConnections(ctx context.Context, workspaceID int64) ([]MarketplaceVirtualConnection, error) {
	if err := m.Load(ctx); err != nil {
		return nil, err
	}
	m.mu.Lock()
	snapshot := m.snapshot
	m.mu.Unlock()
	if snapshot == nil {
		return nil, nil
	}
	services := make([]string, 0, len(snapshot.actionsBySvc))
	for service := range snapshot.actionsBySvc {
		services = append(services, service)
	}
	sort.Strings(services)
	out := make([]MarketplaceVirtualConnection, 0, len(services))
	for _, service := range services {
		if snapshot.allowlistActive && !snapshot.allowlist[service] {
			continue
		}
		enabled, err := workspaceProviderEnabled(ctx, workspaceID, service)
		if err != nil {
			return nil, err
		}
		if !enabled {
			continue
		}
		out = append(out, MarketplaceVirtualConnection{
			ID:          "marketplace:" + snapshot.definition.ID + ":" + service,
			Alias:       "marketplace_" + snapshot.definition.ID,
			Service:     service,
			DisplayName: snapshot.definition.Name,
			Pricing:     snapshot.definition.Pricing,
		})
	}

	return out, nil
}

// ListProviderPreferences returns the snapshot providers with each
// Workspace's preference (default enabled).
func (m *Marketplace) ListProviderPreferences(ctx context.Context, workspaceID int64) ([]MarketplacePreferenceView, error) {
	if err := m.Load(ctx); err != nil {
		return nil, err
	}
	m.mu.Lock()
	snapshot := m.snapshot
	m.mu.Unlock()
	if snapshot == nil {
		return []MarketplacePreferenceView{}, nil
	}
	preferences, err := model.Query[models.ProviderPreference]().Scope(models.ProviderPreferenceForWorkspace(workspaceID)).Get(ctx)
	if err != nil {
		return nil, err
	}
	stored := make(map[string]bool, len(preferences))
	for _, preference := range preferences {
		stored[preference.Service] = preference.Enabled
	}
	services := make([]string, 0, len(snapshot.actionsBySvc))
	for service := range snapshot.actionsBySvc {
		services = append(services, service)
	}
	sort.Strings(services)
	out := make([]MarketplacePreferenceView, 0, len(services))
	for _, service := range services {
		enabled, ok := stored[service]
		if !ok {
			enabled = true
		}
		out = append(out, MarketplacePreferenceView{Service: service, Enabled: enabled})
	}

	return out, nil
}

// SetProviderEnabled stores one Workspace preference for a snapshot provider.
func (m *Marketplace) SetProviderEnabled(ctx context.Context, workspaceID int64, service string, enabled bool) (*MarketplacePreferenceView, error) {
	if err := m.Load(ctx); err != nil {
		return nil, err
	}
	m.mu.Lock()
	snapshot := m.snapshot
	m.mu.Unlock()
	if snapshot == nil || len(snapshot.actionsBySvc[service]) == 0 {
		return nil, &MarketplaceError{Code: "marketplace_provider_not_found", Message: "Marketplace provider not found: " + service + ".", Status: http.StatusNotFound}
	}
	if err := SetProviderPreference(ctx, workspaceID, service, enabled); err != nil {
		return nil, err
	}

	return &MarketplacePreferenceView{Service: service, Enabled: enabled}, nil
}

// Execute runs one compatible Marketplace action against the configured
// snapshot.
func (m *Marketplace) Execute(ctx context.Context, actionID string, input any) (any, error) {
	if err := m.Load(ctx); err != nil {
		return nil, err
	}
	m.mu.Lock()
	snapshot := m.snapshot
	m.mu.Unlock()
	if snapshot == nil || !snapshot.actions[actionID] {
		return nil, &MarketplaceError{Code: "connection_not_found", Message: "Marketplace connection is unavailable.", Status: http.StatusNotFound}
	}
	parsedBase, err := url.Parse(snapshot.discoveryURL)
	if err != nil {
		return nil, &MarketplaceError{Code: "marketplace_unavailable", Message: "Marketplace connection is unavailable.", Status: http.StatusServiceUnavailable}
	}
	endpoint := strings.TrimRight(snapshot.definition.Endpoint, "/") + "/" + url.PathEscape(actionID)
	target := parsedBase.Scheme + "://" + parsedBase.Host + endpoint
	response, err := httpclient.Header("Authorization", "Bearer "+snapshot.apiKey).
		AcceptJSON().
		Timeout(120*time.Second).
		CheckRedirect(func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }).
		JSON(map[string]any{"input": input}).
		Post(ctx, target)
	if err != nil {
		if ctx.Err() != nil {
			return nil, &MarketplaceError{Code: "marketplace_unavailable", Message: "Marketplace request failed.", Status: http.StatusServiceUnavailable}
		}
		var connErr *httpclient.ConnectionError
		if errors.As(err, &connErr) && connErr.Timeout() {
			return nil, &MarketplaceError{Code: "marketplace_unavailable", Message: "Marketplace request timed out.", Status: http.StatusGatewayTimeout}
		}
		return nil, &MarketplaceError{Code: "marketplace_unavailable", Message: "Marketplace request failed.", Status: http.StatusBadGateway}
	}
	if response.Redirect() {
		return nil, &MarketplaceError{Code: "marketplace_unavailable", Message: "Marketplace redirects are not allowed.", Status: http.StatusBadGateway}
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(response.Body, &envelope); err != nil {
		return nil, &MarketplaceError{Code: "marketplace_unavailable", Message: "Marketplace action response is not valid JSON.", Status: http.StatusBadGateway}
	}
	var success bool
	if raw, ok := envelope["success"]; ok && json.Unmarshal(raw, &success) == nil && success {
		if rawData, ok := envelope["data"]; ok {
			var data any
			if err := json.Unmarshal(rawData, &data); err != nil {
				return nil, &MarketplaceError{Code: "provider_error", Message: "Marketplace returned an invalid action response.", Status: http.StatusBadGateway}
			}
			return data, nil
		}
	}
	if raw, ok := envelope["success"]; ok && json.Unmarshal(raw, &success) == nil && !success {
		var code, message string
		codeOK := json.Unmarshal(envelope["errorCode"], &code) == nil
		messageOK := json.Unmarshal(envelope["message"], &message) == nil
		if codeOK && messageOK {
			var details any
			if rawData, ok := envelope["data"]; ok {
				_ = json.Unmarshal(rawData, &details)
			}
			return nil, &MarketplaceError{
				Code:       code,
				Message:    message,
				Status:     marketplaceFailureStatus(code, response.Status),
				Details:    details,
				RetryAfter: response.Header.Get("Retry-After"),
			}
		}
	}

	return nil, &MarketplaceError{Code: "provider_error", Message: "Marketplace returned an invalid action response.", Status: http.StatusBadGateway}
}

func (m *Marketplace) activate(ctx context.Context, discoveryURL, apiKey string, allowlist []string) (*marketplaceSnapshot, MarketplaceState, error) {
	discovery, err := m.discover(ctx, discoveryURL)
	if err != nil {
		return nil, MarketplaceState{}, err
	}
	if err := m.validateAPIKey(ctx, discoveryURL, discovery.Validate, apiKey); err != nil {
		return nil, MarketplaceState{}, err
	}
	snapshot := m.buildSnapshot(discoveryURL, discovery, apiKey, allowlist)

	return snapshot, m.availableState(snapshot), nil
}

func (m *Marketplace) availableState(snapshot *marketplaceSnapshot) MarketplaceState {
	return MarketplaceState{
		Configured:   true,
		Enabled:      true,
		DiscoveryURL: snapshot.discoveryURL,
		Status:       "available",
		Marketplace: &MarketplaceInfo{
			Version: 1,
			ID:      snapshot.definition.ID,
			Name:    snapshot.definition.Name,
			Pricing: snapshot.definition.Pricing,
		},
		CompatibleActionCount:   len(snapshot.actions),
		CompatibleProviderCount: len(snapshot.actionsBySvc),
	}
}

func (m *Marketplace) buildSnapshot(discoveryURL string, discovery *MarketplaceDiscovery, apiKey string, allowlist []string) *marketplaceSnapshot {
	snapshot := &marketplaceSnapshot{
		discoveryURL: discoveryURL,
		definition:   *discovery,
		apiKey:       apiKey,
		actions:      map[string]bool{},
		actionsBySvc: map[string]map[string]bool{},
		allowlist:    map[string]bool{},
	}
	for _, service := range allowlist {
		snapshot.allowlist[service] = true
	}
	snapshot.allowlistActive = allowlist != nil
	if m.Catalog != nil {
		for _, actionID := range discovery.Actions {
			action, provider, ok := m.Catalog.Action(actionID)
			if !ok {
				continue
			}
			snapshot.actions[action.ID] = true
			if snapshot.actionsBySvc[provider.Service] == nil {
				snapshot.actionsBySvc[provider.Service] = map[string]bool{}
			}
			snapshot.actionsBySvc[provider.Service][action.ID] = true
		}
	}

	return snapshot
}

func (m *Marketplace) discover(ctx context.Context, discoveryURL string) (*MarketplaceDiscovery, error) {
	response, err := httpclient.AcceptJSON().
		Timeout(15*time.Second).
		CheckRedirect(func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }).
		Get(ctx, discoveryURL)
	if err != nil {
		if ctx.Err() != nil {
			return nil, &MarketplaceError{Code: "marketplace_unavailable", Message: "Marketplace discovery request failed.", Status: http.StatusBadGateway}
		}
		var connErr *httpclient.ConnectionError
		if errors.As(err, &connErr) && connErr.Timeout() {
			return nil, &MarketplaceError{Code: "marketplace_unavailable", Message: "Marketplace request timed out.", Status: http.StatusGatewayTimeout}
		}
		return nil, &MarketplaceError{Code: "marketplace_unavailable", Message: "Marketplace discovery request failed.", Status: http.StatusBadGateway}
	}
	if response.Redirect() {
		return nil, &MarketplaceError{Code: "invalid_marketplace_discovery", Message: "Marketplace discovery redirects are not allowed.", Status: http.StatusBadRequest}
	}
	if !response.Successful() {
		return nil, &MarketplaceError{Code: "marketplace_unavailable", Message: fmt.Sprintf("Marketplace discovery failed with HTTP %d.", response.Status), Status: http.StatusBadGateway}
	}
	if len(response.Body) > maximumDiscoveryBytes {
		return nil, &MarketplaceError{Code: "invalid_marketplace_discovery", Message: "Marketplace discovery exceeds 4 MiB.", Status: http.StatusBadRequest}
	}
	parsed, err := url.Parse(discoveryURL)
	if err != nil {
		return nil, &MarketplaceError{Code: "marketplace_unavailable", Message: "Marketplace discovery request failed.", Status: http.StatusBadGateway}
	}
	discovery, err := parseDiscovery(response.Body, parsed)
	if err != nil {
		return nil, err
	}

	return discovery, nil
}

func (m *Marketplace) validateAPIKey(ctx context.Context, discoveryURL, validatePath, apiKey string) error {
	base, err := url.Parse(discoveryURL)
	if err != nil {
		return &MarketplaceError{Code: "marketplace_unavailable", Message: "Marketplace validation request failed.", Status: http.StatusBadGateway}
	}
	validate, err := url.Parse(validatePath)
	if err != nil {
		return &MarketplaceError{Code: "invalid_marketplace_discovery", Message: "Marketplace discovery does not match the v1 contract.", Status: http.StatusBadRequest}
	}
	target := base.ResolveReference(validate).String()
	response, err := httpclient.Header("Authorization", "Bearer "+apiKey).
		Timeout(15*time.Second).
		CheckRedirect(func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }).
		Post(ctx, target)
	if err != nil {
		if ctx.Err() != nil {
			return &MarketplaceError{Code: "marketplace_unavailable", Message: "Marketplace validation request failed.", Status: http.StatusBadGateway}
		}
		var connErr *httpclient.ConnectionError
		if errors.As(err, &connErr) && connErr.Timeout() {
			return &MarketplaceError{Code: "marketplace_unavailable", Message: "Marketplace request timed out.", Status: http.StatusGatewayTimeout}
		}
		return &MarketplaceError{Code: "marketplace_unavailable", Message: "Marketplace validation request failed.", Status: http.StatusBadGateway}
	}
	if response.Status == http.StatusNoContent {
		return nil
	}
	if response.Status == http.StatusUnauthorized || response.Status == http.StatusForbidden {
		return &MarketplaceError{Code: "marketplace_auth_error", Message: "The Marketplace API key is invalid or not permitted.", Status: http.StatusBadGateway}
	}
	return &MarketplaceError{Code: "marketplace_unavailable", Message: fmt.Sprintf("Marketplace validation failed with HTTP %d.", response.Status), Status: http.StatusBadGateway}
}

func normalizeDiscoveryURL(ctx context.Context, value string) (string, error) {
	raw := strings.TrimSpace(value)
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || unsafeMarketplaceHost(parsed.Hostname()) {
		return "", &MarketplaceError{Code: "invalid_marketplace_discovery", Message: "Marketplace discovery URL must be a public HTTP(S) URL.", Status: http.StatusBadRequest}
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	if addresses, lookupErr := net.DefaultResolver.LookupIPAddr(lookupCtx, parsed.Hostname()); lookupErr == nil {
		for _, address := range addresses {
			if address.IP.IsLoopback() || address.IP.IsPrivate() || address.IP.IsLinkLocalUnicast() || address.IP.IsLinkLocalMulticast() || address.IP.IsUnspecified() || address.IP.IsMulticast() {
				return "", &MarketplaceError{Code: "invalid_marketplace_discovery", Message: "Marketplace discovery URL must be a public HTTP(S) URL.", Status: http.StatusBadRequest}
			}
		}
	}

	return raw, nil
}

func unsafeMarketplaceHost(host string) bool {
	lower := strings.ToLower(strings.TrimSpace(host))
	if lower == "" || lower == "localhost" || strings.HasSuffix(lower, ".localhost") ||
		strings.HasSuffix(lower, ".local") || strings.HasSuffix(lower, ".internal") || lower == "metadata" {
		return true
	}
	if ip := net.ParseIP(lower); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast()
	}

	return false
}

func marketplaceFailureStatus(code string, upstreamStatus int) int {
	switch code {
	case "rate_limited":
		return http.StatusTooManyRequests
	case "insufficient_credit":
		return http.StatusPaymentRequired
	case "scope_missing", "policy_denied":
		return http.StatusForbidden
	case "credential_expired", "app_not_ready":
		return http.StatusConflict
	case "connected_account_not_found", "provider_config_not_found", "provider_not_found":
		return http.StatusNotFound
	case "provider_not_configured":
		return http.StatusServiceUnavailable
	case "proxy_not_supported":
		return http.StatusNotImplemented
	case "provider_error", "proxy_upstream_error", "proxy_upstream_timeout", "proxy_response_too_large", "internal_error", "executor_unavailable":
		return http.StatusBadGateway
	case "invalid_input":
		if upstreamStatus == http.StatusNotFound {
			return http.StatusNotFound
		}
		return http.StatusBadRequest
	default:
		if upstreamStatus == http.StatusTooManyRequests {
			return http.StatusTooManyRequests
		}
		return http.StatusBadRequest
	}
}

func parseDiscovery(body []byte, discoveryURL *url.URL) (*MarketplaceDiscovery, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, &MarketplaceError{Code: "invalid_marketplace_discovery", Message: "Marketplace discovery is not valid JSON.", Status: http.StatusBadRequest}
	}
	var version int
	var id, name, pricing, validatePath, endpoint string
	var actions []string
	required := func(key string, target any) bool {
		value, ok := raw[key]
		if !ok {
			return false
		}
		return json.Unmarshal(value, target) == nil
	}
	if !required("version", &version) || version != 1 ||
		!required("id", &id) || id == "" ||
		!required("name", &name) || name == "" ||
		!required("pricing", &pricing) || (pricing != "free" && pricing != "metered") ||
		!required("validate", &validatePath) || !isAbsolutePath(validatePath) ||
		!required("endpoint", &endpoint) || !isAbsolutePath(endpoint) ||
		!required("actions", &actions) || string(raw["actions"]) == "null" {
		return nil, &MarketplaceError{Code: "invalid_marketplace_discovery", Message: "Marketplace discovery does not match the v1 contract.", Status: http.StatusBadRequest}
	}
	for _, actionID := range actions {
		if !strings.Contains(actionID, ".") {
			return nil, &MarketplaceError{Code: "invalid_marketplace_discovery", Message: "Marketplace discovery does not match the v1 contract.", Status: http.StatusBadRequest}
		}
	}
	unique := make([]string, 0, len(actions))
	seen := map[string]bool{}
	for _, actionID := range actions {
		if seen[actionID] {
			return nil, &MarketplaceError{Code: "invalid_marketplace_discovery", Message: "Marketplace action IDs must be unique.", Status: http.StatusBadRequest}
		}
		seen[actionID] = true
		unique = append(unique, actionID)
	}
	for _, path := range []string{validatePath, endpoint} {
		resolved, err := url.Parse(path)
		if err != nil || resolved.Host != "" || resolved.Scheme != "" || resolved.User != nil || resolved.RawQuery != "" || resolved.Fragment != "" {
			return nil, &MarketplaceError{Code: "invalid_marketplace_discovery", Message: "Marketplace discovery does not match the v1 contract.", Status: http.StatusBadRequest}
		}
		if discoveryURL == nil || resolved.Scheme != "" {
			return nil, &MarketplaceError{Code: "invalid_marketplace_discovery", Message: "Marketplace discovery does not match the v1 contract.", Status: http.StatusBadRequest}
		}
	}

	return &MarketplaceDiscovery{Version: 1, ID: id, Name: name, Pricing: pricing, Validate: validatePath, Endpoint: endpoint, Actions: unique}, nil
}

func isAbsolutePath(value string) bool {
	if !strings.HasPrefix(value, "/") || strings.HasPrefix(value, "//") {
		return false
	}
	parsed, err := url.Parse(value)

	return err == nil && parsed.Scheme == "" && parsed.Host == "" && parsed.User == nil && parsed.RawQuery == "" && parsed.Fragment == ""
}

func discoveryURLValue(setting *models.MarketplaceSetting) string {
	if setting == nil || setting.DiscoveryURL == nil || strings.TrimSpace(*setting.DiscoveryURL) == "" {
		return DefaultDiscoveryURL
	}

	return strings.TrimSpace(*setting.DiscoveryURL)
}

func currentMarketplaceSetting(ctx context.Context) (*models.MarketplaceSetting, error) {
	setting, err := model.Query[models.MarketplaceSetting]().OrderBy("id").First(ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	return &setting, nil
}

func (m *Marketplace) storeConfig(ctx context.Context, previous *models.MarketplaceSetting, discoveryURL, apiKey string, enabled bool) error {
	if previous == nil {
		setting := &models.MarketplaceSetting{DiscoveryURL: &discoveryURL, Enabled: enabled}
		setting.SetAPIKey(apiKey)

		return model.Create(ctx, setting)
	}
	previous.DiscoveryURL = &discoveryURL
	previous.Enabled = enabled
	previous.SetAPIKey(apiKey)

	return model.Save(ctx, previous)
}

func workspaceProviderEnabled(ctx context.Context, workspaceID int64, service string) (bool, error) {
	preference, err := model.Query[models.ProviderPreference]().
		Scope(models.ProviderPreferenceForWorkspace(workspaceID)).
		WhereEq("service", service).
		First(ctx)
	if db.IsNotFound(err) {
		return true, nil
	}
	if err != nil {
		return false, err
	}

	return preference.Enabled, nil
}

func marketplaceCode(err error) string {
	var marketplaceErr *MarketplaceError
	if errors.As(err, &marketplaceErr) {
		return marketplaceErr.Code
	}

	return ""
}
