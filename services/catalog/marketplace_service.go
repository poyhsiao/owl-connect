package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/httpclient"
	"go.laravel.com/model"

	"app/models"
)

// DefaultDiscoveryURL is the default Marketplace discovery document.
const DefaultDiscoveryURL = "https://connector.oomol.com/.well-known/oomol-connector-marketplace"

const (
	maximumDiscoveryBytes      = 4 * 1024 * 1024
	maximumValidationBytes     = 64 * 1024
	maximumExecutionBytes      = 16 * 1024 * 1024
	marketplaceActivationRetry = 30 * time.Second
)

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

	writeMu sync.Mutex
	retryAt time.Time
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
	if m.loadedOrBackingOff(ctx) {
		return nil
	}
	m.writeMu.Lock()
	defer m.writeMu.Unlock()
	if m.loadedOrBackingOff(ctx) {
		return nil
	}
	setting, err := currentMarketplaceSetting(ctx)
	if err != nil {
		return err
	}
	nextState := MarketplaceState{DiscoveryURL: DefaultDiscoveryURL, Status: "disabled"}
	var nextSnapshot *marketplaceSnapshot
	complete, retry := true, false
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
				complete = false
				retry = ctx.Err() == nil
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
	m.snapshot = nextSnapshot
	m.state = nextState
	if complete {
		m.loaded = true
		m.retryAt = time.Time{}
		return nil
	}
	// Activation failures keep loaded false so one retry happens after the
	// backoff; writeMu serializes that retry across concurrent requests.
	if retry {
		m.retryAt = date.Now(ctx).Add(marketplaceActivationRetry)
	} else {
		m.retryAt = time.Time{}
	}

	return nil
}

func (m *Marketplace) loadedOrBackingOff(ctx context.Context) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loaded || (!m.retryAt.IsZero() && date.Now(ctx).Before(m.retryAt))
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
	m.writeMu.Lock()
	defer m.writeMu.Unlock()
	previous, err := currentMarketplaceSetting(ctx)
	if err != nil {
		return MarketplaceState{}, err
	}
	// Omitted or blank discoveryUrl keeps the stored value; only the first
	// configuration falls back to the default discovery URL.
	discoveryURL := DefaultDiscoveryURL
	if previous != nil {
		if stored := discoveryURLValue(previous); stored != "" {
			discoveryURL = stored
		}
	}
	if input.DiscoveryURL != nil {
		if override := strings.TrimSpace(*input.DiscoveryURL); override != "" {
			discoveryURL = override
		}
	}
	discoveryURL, err = normalizeDiscoveryURL(discoveryURL)
	if err != nil {
		return MarketplaceState{}, err
	}
	apiKey := ""
	if input.APIKey != nil {
		apiKey = strings.TrimSpace(*input.APIKey)
		if apiKey == "" {
			return MarketplaceState{}, &MarketplaceError{Code: "invalid_input", Message: "apiKey cannot be empty.", Status: http.StatusBadRequest}
		}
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
	if previous != nil {
		enabled = previous.Enabled
	}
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
		nextSnapshot = nil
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
	m.retryAt = time.Time{}
	m.snapshot = nextSnapshot
	m.state = nextState
	m.mu.Unlock()

	return nextState, nil
}

// Remove deletes the stored Marketplace configuration and clears the snapshot.
func (m *Marketplace) Remove(ctx context.Context) (MarketplaceState, error) {
	m.writeMu.Lock()
	defer m.writeMu.Unlock()
	if _, err := model.Query[models.MarketplaceSetting]().Delete(ctx); err != nil {
		return MarketplaceState{}, err
	}
	m.mu.Lock()
	m.loaded = true
	m.retryAt = time.Time{}
	m.snapshot = nil
	m.state = MarketplaceState{DiscoveryURL: DefaultDiscoveryURL, Status: "disabled"}
	state := m.state
	m.mu.Unlock()

	return state, nil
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

// Execute runs one compatible Marketplace action against the snapshot that
// authorized the connection alias.
func (m *Marketplace) Execute(ctx context.Context, actionID, alias string, input any) (any, error) {
	if err := m.Load(ctx); err != nil {
		return nil, err
	}
	m.mu.Lock()
	snapshot := m.snapshot
	m.mu.Unlock()
	if snapshot == nil || alias != "marketplace_"+snapshot.definition.ID || !snapshot.actions[actionID] {
		return nil, &MarketplaceError{Code: "connection_not_found", Message: "Marketplace connection is unavailable.", Status: http.StatusNotFound}
	}
	parsedBase, err := url.Parse(snapshot.discoveryURL)
	if err != nil {
		return nil, &MarketplaceError{Code: "marketplace_unavailable", Message: "Marketplace connection is unavailable.", Status: http.StatusServiceUnavailable}
	}
	endpoint := strings.TrimRight(snapshot.definition.Endpoint, "/") + "/" + url.PathEscape(actionID)
	target := parsedBase.Scheme + "://" + parsedBase.Host + endpoint
	if err := validateMarketplaceTarget(target); err != nil {
		return nil, err
	}
	stream, err := httpclient.Header("Authorization", "Bearer "+snapshot.apiKey).
		AcceptJSON().
		Transport(marketplaceHTTPTransport).
		Timeout(120*time.Second).
		CheckRedirect(func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }).
		JSON(map[string]any{"input": input}).
		Stream(ctx, http.MethodPost, target)
	if err != nil {
		return nil, marketplaceTransportError(ctx, err, "Marketplace request failed.")
	}
	defer stream.Body.Close()
	status := stream.StatusCode
	if status >= 300 && status < 400 {
		return nil, &MarketplaceError{Code: "marketplace_unavailable", Message: "Marketplace redirects are not allowed.", Status: http.StatusBadGateway}
	}
	body, err := io.ReadAll(io.LimitReader(stream.Body, maximumExecutionBytes+1))
	if err != nil {
		return nil, marketplaceTransportError(ctx, err, "Marketplace request failed.")
	}
	if len(body) > maximumExecutionBytes {
		return nil, &MarketplaceError{Code: "provider_error", Message: "Marketplace action response exceeds the 16 MiB limit.", Status: http.StatusBadGateway}
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, &MarketplaceError{Code: "marketplace_unavailable", Message: "Marketplace action response is not valid JSON.", Status: http.StatusBadGateway}
	}
	var success bool
	if raw, ok := envelope["success"]; ok && json.Unmarshal(raw, &success) == nil && success {
		if status < 200 || status >= 300 {
			return nil, &MarketplaceError{Code: "provider_error", Message: fmt.Sprintf("Marketplace action failed with HTTP %d.", status), Status: http.StatusBadGateway}
		}
		if rawData, ok := envelope["data"]; ok {
			data, err := decodeMarketplaceJSON(rawData)
			if err != nil {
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
				details, _ = decodeMarketplaceJSON(rawData)
			}
			return nil, &MarketplaceError{
				Code:       code,
				Message:    message,
				Status:     marketplaceFailureStatus(code, status),
				Details:    details,
				RetryAfter: stream.Header.Get("Retry-After"),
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
	if err := validateMarketplaceTarget(discoveryURL); err != nil {
		return nil, err
	}
	stream, err := httpclient.AcceptJSON().
		Transport(marketplaceHTTPTransport).
		Timeout(15*time.Second).
		CheckRedirect(func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }).
		Stream(ctx, http.MethodGet, discoveryURL)
	if err != nil {
		return nil, marketplaceTransportError(ctx, err, "Marketplace discovery request failed.")
	}
	defer stream.Body.Close()
	status := stream.StatusCode
	if status >= 300 && status < 400 {
		return nil, &MarketplaceError{Code: "invalid_marketplace_discovery", Message: "Marketplace discovery redirects are not allowed.", Status: http.StatusBadRequest}
	}
	if status < 200 || status >= 300 {
		return nil, &MarketplaceError{Code: "marketplace_unavailable", Message: fmt.Sprintf("Marketplace discovery failed with HTTP %d.", status), Status: http.StatusBadGateway}
	}
	body, err := io.ReadAll(io.LimitReader(stream.Body, maximumDiscoveryBytes+1))
	if err != nil {
		return nil, marketplaceTransportError(ctx, err, "Marketplace discovery request failed.")
	}
	if len(body) > maximumDiscoveryBytes {
		return nil, &MarketplaceError{Code: "invalid_marketplace_discovery", Message: "Marketplace discovery exceeds 4 MiB.", Status: http.StatusBadRequest}
	}
	parsed, err := url.Parse(discoveryURL)
	if err != nil {
		return nil, &MarketplaceError{Code: "marketplace_unavailable", Message: "Marketplace discovery request failed.", Status: http.StatusBadGateway}
	}
	discovery, err := parseDiscovery(body, parsed)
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
	if err := validateMarketplaceTarget(target); err != nil {
		return err
	}
	stream, err := httpclient.Header("Authorization", "Bearer "+apiKey).
		Transport(marketplaceHTTPTransport).
		Timeout(15*time.Second).
		CheckRedirect(func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }).
		Stream(ctx, http.MethodPost, target)
	if err != nil {
		return marketplaceTransportError(ctx, err, "Marketplace validation request failed.")
	}
	defer stream.Body.Close()
	if _, err := io.Copy(io.Discard, io.LimitReader(stream.Body, maximumValidationBytes)); err != nil {
		return marketplaceTransportError(ctx, err, "Marketplace validation request failed.")
	}
	if stream.StatusCode == http.StatusNoContent {
		return nil
	}
	if stream.StatusCode == http.StatusUnauthorized || stream.StatusCode == http.StatusForbidden {
		return &MarketplaceError{Code: "marketplace_auth_error", Message: "The Marketplace API key is invalid or not permitted.", Status: http.StatusBadGateway}
	}
	return &MarketplaceError{Code: "marketplace_unavailable", Message: fmt.Sprintf("Marketplace validation failed with HTTP %d.", stream.StatusCode), Status: http.StatusBadGateway}
}

func normalizeDiscoveryURL(value string) (string, error) {
	raw := strings.TrimSpace(value)
	if err := validateMarketplaceTarget(raw); err != nil {
		return "", err
	}

	return raw, nil
}

func validateMarketplaceTarget(raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.Opaque != "" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.Fragment != "" || unsafeMarketplaceHost(parsed.Hostname()) {
		return &MarketplaceError{Code: "invalid_marketplace_discovery", Message: "Marketplace discovery URL must be a public HTTPS URL.", Status: http.StatusBadRequest}
	}

	return nil
}

func marketplaceTransportError(ctx context.Context, err error, message string) *MarketplaceError {
	if ctx.Err() != nil {
		return &MarketplaceError{Code: "marketplace_unavailable", Message: message, Status: http.StatusBadGateway}
	}
	var connErr *httpclient.ConnectionError
	if errors.As(err, &connErr) && connErr.Timeout() {
		return &MarketplaceError{Code: "marketplace_unavailable", Message: "Marketplace request timed out.", Status: http.StatusGatewayTimeout}
	}

	return &MarketplaceError{Code: "marketplace_unavailable", Message: message, Status: http.StatusBadGateway}
}

func decodeMarketplaceJSON(raw json.RawMessage) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}

	return value, nil
}

var marketplaceHTTPTransport = newMarketplaceTransport()

func newMarketplaceTransport() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// Environment proxies would bypass the validated target address.
	transport.Proxy = nil
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		if unsafeMarketplaceHost(host) {
			return nil, errors.New("marketplace host is not public")
		}
		if ip := net.ParseIP(host); ip != nil {
			if !isPublicMarketplaceIP(ip) {
				return nil, errors.New("marketplace host is not public")
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		}
		lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		addresses, err := net.DefaultResolver.LookupIPAddr(lookupCtx, host)
		if err != nil {
			return nil, err
		}
		// Validate every resolved address once and dial the validated IPs
		// directly; re-resolving the hostname here would allow DNS rebinding.
		validated := make([]string, 0, len(addresses))
		for _, address := range addresses {
			if !isPublicMarketplaceIP(address.IP) {
				return nil, errors.New("marketplace host is not public")
			}
			validated = append(validated, address.IP.String())
		}
		if len(validated) == 0 {
			return nil, errors.New("marketplace host is not public")
		}
		var lastErr error
		for _, ip := range validated {
			conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip, port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}

		return nil, lastErr
	}

	return transport
}

func isPublicMarketplaceIP(ip net.IP) bool {
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		switch {
		case v4[0] == 0, // 0.0.0.0/8
			v4[0] == 100 && v4[1]&0xc0 == 64,             // 100.64.0.0/10 shared address space
			v4[0] == 192 && v4[1] == 0 && v4[2] == 0,     // 192.0.0.0/24
			v4[0] == 192 && v4[1] == 0 && v4[2] == 2,     // 192.0.2.0/24 documentation
			v4[0] == 198 && (v4[1] == 18 || v4[1] == 19), // 198.18.0.0/15 benchmarking
			v4[0] == 198 && v4[1] == 51 && v4[2] == 100,  // 198.51.100.0/24 documentation
			v4[0] == 203 && v4[1] == 0 && v4[2] == 113,   // 203.0.113.0/24 documentation
			v4[0] >= 240: // 240.0.0.0/4 reserved
			return false
		default:
			return true
		}
	}
	if len(ip) == net.IPv6len && ip[0] == 0x20 && ip[1] == 0x01 && ip[2] == 0x0d && ip[3] == 0xb8 {
		return false // 2001:db8::/32 documentation
	}
	return true
}

func unsafeMarketplaceHost(host string) bool {
	lower := strings.ToLower(strings.TrimSpace(host))
	if lower == "" || lower == "localhost" || strings.HasSuffix(lower, ".localhost") ||
		strings.HasSuffix(lower, ".local") || strings.HasSuffix(lower, ".internal") || lower == "metadata" {
		return true
	}
	if ip := net.ParseIP(lower); ip != nil {
		return !isPublicMarketplaceIP(ip)
	}

	return nonCanonicalNumericHost(lower)
}

// nonCanonicalNumericHost rejects integer and shorthand IPv4 forms that some
// resolvers accept even though net.ParseIP does not.
func nonCanonicalNumericHost(host string) bool {
	if host == "" {
		return false
	}
	if strings.HasPrefix(host, "0x") {
		rest := host[2:]
		if rest == "" {
			return true
		}
		for _, r := range rest {
			if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
				return false
			}
		}
		return true
	}
	for _, r := range host {
		if (r < '0' || r > '9') && r != '.' {
			return false
		}
	}
	return true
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
