package saas

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services/contract"
)

// ProjectState is the redacted management view of the managed project. It
// never carries the project key.
type ProjectState struct {
	Configured       bool         `json:"configured"`
	ManagedProjectID *string      `json:"managedProjectId"`
	ProjectID        *string      `json:"projectId"`
	BaseURL          *string      `json:"baseUrl"`
	Status           string       `json:"status"`
	Cleanup          CleanupStats `json:"cleanup"`
}

// CleanupStats summarizes queued remote cleanup work.
type CleanupStats struct {
	Pending int  `json:"pending"`
	Manual  int  `json:"manual"`
	Paused  bool `json:"paused"`
}

// ProjectConfigInput is one managed project configure request.
type ProjectConfigInput struct {
	BaseURL       string
	ProjectAPIKey string
}

// ProviderConfigList is the discovery capability view for a project.
type ProviderConfigList struct {
	ProjectID       string           `json:"projectId"`
	ProviderConfigs []ProviderConfig `json:"providerConfigs"`
}

// SourceState is the OAuth source selected for one provider service.
type SourceState struct {
	Mode             string `json:"mode"`
	ManagedProjectID string `json:"managedProjectId,omitempty"`
	ProjectID        string `json:"projectId,omitempty"`
	ProviderConfigID string `json:"providerConfigId,omitempty"`
}

// SourceInput is one source selection request.
type SourceInput struct {
	Mode             string
	ProviderConfigID string
}

// State reads the managed project configuration and checks remote
// availability. A network failure is retried once; definitive rejections are
// not.
func (s *Service) State(ctx context.Context) (*ProjectState, error) {
	project, err := s.Project(ctx)
	if errors.Is(err, ErrSaasNotConfigured) {
		cleanup, cleanupErr := s.CleanupStats(ctx)
		if cleanupErr != nil {
			return nil, cleanupErr
		}
		return &ProjectState{Configured: false, Status: "unconfigured", Cleanup: cleanup}, nil
	}
	if err != nil {
		return nil, err
	}
	status := "available"
	for attempt := 0; attempt < 2; attempt++ {
		_, discoverErr := s.discover(ctx, project)
		if discoverErr == nil {
			break
		}
		var saasErr *Error
		if errors.As(discoverErr, &saasErr) && attempt == 0 && saasErr.Code == "oauth_source_unavailable" &&
			(saasErr.Reason == "" || saasErr.Reason == "network" || saasErr.Reason == "dns" || saasErr.Reason == "timeout") {
			continue
		}
		if errors.As(discoverErr, &saasErr) && saasErr.Code == "oauth_source_unauthorized" {
			status = "auth_error"
		} else {
			status = "unavailable"
		}
		break
	}
	cleanup, err := s.CleanupStats(ctx)
	if err != nil {
		return nil, err
	}

	return &ProjectState{
		Configured:       true,
		ManagedProjectID: &project.ManagedProjectID,
		ProjectID:        &project.ProjectID,
		BaseURL:          &project.BaseURL,
		Status:           status,
		Cleanup:          cleanup,
	}, nil
}

// Configure validates and stores the managed project, rotating its key only
// within the same project identity and origin.
func (s *Service) Configure(ctx context.Context, input ProjectConfigInput) (*ProjectState, error) {
	apiKey := strings.TrimSpace(input.ProjectAPIKey)
	if strings.TrimSpace(input.BaseURL) == "" || apiKey == "" || strings.ContainsAny(apiKey, "\r\n") {
		return nil, &Error{Code: "invalid_input", Message: "Provide baseUrl and projectApiKey only.", StatusCode: http.StatusBadRequest}
	}
	if _, err := s.requireOrigin(ctx); err != nil {
		return nil, err
	}
	baseURL, err := NormalizeBaseURL(input.BaseURL)
	if err != nil {
		return nil, err
	}
	current, err := s.Project(ctx)
	if err != nil && !errors.Is(err, ErrSaasNotConfigured) {
		return nil, err
	}
	if current != nil && current.BaseURL != baseURL {
		return nil, &Error{Code: "oauth_source_mismatch", Message: "Remove the existing project before changing its origin.", StatusCode: http.StatusConflict}
	}
	previousKey := ""
	if current != nil {
		previousKey = current.ValuePlain()
	}
	probe := &models.ManagedProject{BaseURL: baseURL}
	probe.SetValue(apiKey)
	discovery, err := s.client().Discover(ctx, probe)
	if err != nil {
		return nil, err
	}
	var saved *models.ManagedProject
	err = db.Transaction(ctx, func(ctx context.Context) error {
		locked, err := model.Query[models.ManagedProject]().OrderBy("id").LockForUpdate().First(ctx)
		if db.IsNotFound(err) {
			if current != nil {
				return &Error{Code: "oauth_source_mismatch", Message: "The project was removed while configuring. Reload the configuration before retrying.", StatusCode: http.StatusConflict}
			}
			project := &models.ManagedProject{
				ID:               1,
				ManagedProjectID: uuid.NewString(),
				ProjectID:        discovery.ProjectID,
				BaseURL:          baseURL,
			}
			project.SetValue(apiKey)
			if err := model.Create(ctx, project); err != nil {
				if db.IsUniqueViolation(err) {
					return &Error{Code: "oauth_source_mismatch", Message: "The project was configured concurrently. Reload the configuration before retrying.", StatusCode: http.StatusConflict}
				}
				return err
			}
			saved = project
			return nil
		}
		if err != nil {
			return err
		}
		if current == nil || locked.ManagedProjectID != current.ManagedProjectID || locked.ProjectID != discovery.ProjectID || locked.BaseURL != baseURL || locked.ValuePlain() != previousKey {
			return &Error{Code: "oauth_source_mismatch", Message: "The project identity changed. Reload the configuration before retrying.", StatusCode: http.StatusConflict}
		}
		locked.SetValue(apiKey)
		locked.CleanupPaused = 0
		if err := model.Save(ctx, &locked); err != nil {
			return err
		}
		saved = &locked
		return nil
	})
	if err != nil {
		return nil, err
	}
	cleanup, err := s.CleanupStats(ctx)
	if err != nil {
		return nil, err
	}

	return &ProjectState{
		Configured:       true,
		ManagedProjectID: &saved.ManagedProjectID,
		ProjectID:        &saved.ProjectID,
		BaseURL:          &saved.BaseURL,
		Status:           "available",
		Cleanup:          cleanup,
	}, nil
}

// Remove deletes the managed project only when no source, Connection,
// pending request or cleanup task still references it.
func (s *Service) Remove(ctx context.Context) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		project, err := model.Query[models.ManagedProject]().OrderBy("id").LockForUpdate().First(ctx)
		if db.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		result, err := db.From(ctx).Exec(ctx, `delete from managed_project
			where managed_project_id = ?
			and not exists (select 1 from oauth_sources where managed_project_id = ?)
			and not exists (select 1 from connections where managed_project_id = ?)
			and not exists (select 1 from connection_requests where managed_project_id = ? and kind = 'saas' and status = 'initiated')
			and not exists (select 1 from saas_cleanup where managed_project_id = ?)`,
			project.ManagedProjectID, project.ManagedProjectID, project.ManagedProjectID, project.ManagedProjectID, project.ManagedProjectID)
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 0 {
			return &Error{Code: "oauth_source_in_use", Message: "Clear service defaults, connections, pending requests and cleanup tasks before removing this project.", StatusCode: http.StatusConflict}
		}

		return nil
	})
}

// CleanupStats returns pending/manual cleanup counts and pause status.
func (s *Service) CleanupStats(ctx context.Context) (CleanupStats, error) {
	pending, err := model.Query[models.SaasCleanup]().WhereEq("status", models.SaasCleanupPending).Count(ctx)
	if err != nil {
		return CleanupStats{}, err
	}
	manual, err := model.Query[models.SaasCleanup]().WhereEq("status", models.SaasCleanupManual).Count(ctx)
	if err != nil {
		return CleanupStats{}, err
	}
	paused := false
	project, err := s.Project(ctx)
	if err == nil {
		paused = project.CleanupPaused != 0 && time.Now().Before(time.Unix(int64(project.CleanupPaused), 0))
	} else if !errors.Is(err, ErrSaasNotConfigured) {
		return CleanupStats{}, err
	}

	return CleanupStats{Pending: pending, Manual: manual, Paused: paused}, nil
}

// ListProviderConfigs returns discovered configurations intersected with the
// local catalog's OAuth2 providers and executable actions.
func (s *Service) ListProviderConfigs(ctx context.Context) (*ProviderConfigList, error) {
	project, err := s.requireProject(ctx, "")
	if err != nil {
		return nil, err
	}
	discovery, err := s.discover(ctx, project)
	if err != nil {
		return nil, err
	}
	configs := make([]ProviderConfig, 0, len(discovery.ProviderConfigs))
	for _, config := range discovery.ProviderConfigs {
		if s.Catalog != nil {
			provider, ok := s.Catalog.Provider(config.Service)
			if !ok || !hasOAuth2(provider) {
				continue
			}
			actionIDs := make([]string, 0, len(config.ActionIDs))
			for _, actionID := range config.ActionIDs {
				if action, owner, ok := s.Catalog.Action(actionID); ok && owner.Service == config.Service {
					actionIDs = append(actionIDs, action.ID)
				}
			}
			config.ActionIDs = actionIDs
		}
		configs = append(configs, config)
	}

	return &ProviderConfigList{ProjectID: project.ProjectID, ProviderConfigs: configs}, nil
}

// GetSource returns the selected OAuth source for one provider service.
func (s *Service) GetSource(ctx context.Context, service string) (*SourceState, error) {
	if _, err := s.provider(service); err != nil {
		return nil, err
	}
	source, err := model.Query[models.OAuthSource]().WhereEq("service", service).First(ctx)
	if db.IsNotFound(err) {
		return &SourceState{Mode: "local"}, nil
	}
	if err != nil {
		return nil, err
	}
	project, err := s.requireProject(ctx, "")
	if err != nil {
		return nil, err
	}
	if project.ManagedProjectID != source.ManagedProjectID {
		return nil, &Error{Code: "oauth_source_mismatch", Message: "The configured OAuth source no longer matches the project.", StatusCode: http.StatusConflict}
	}

	return &SourceState{
		Mode:             "saas",
		ManagedProjectID: source.ManagedProjectID,
		ProjectID:        project.ProjectID,
		ProviderConfigID: source.ProviderConfigID,
	}, nil
}

// SetSource selects local or hosted OAuth for one provider service.
func (s *Service) SetSource(ctx context.Context, service string, input SourceInput) (*SourceState, error) {
	if _, err := s.provider(service); err != nil {
		return nil, err
	}
	switch input.Mode {
	case "local":
		if _, err := model.Query[models.OAuthSource]().WhereEq("service", service).Delete(ctx); err != nil {
			return nil, err
		}
		return &SourceState{Mode: "local"}, nil
	case "saas":
		if strings.TrimSpace(input.ProviderConfigID) == "" {
			return nil, &Error{Code: "invalid_input", Message: "Use mode local, or mode saas with providerConfigId.", StatusCode: http.StatusBadRequest}
		}
		project, config, err := s.ResolveConfig(ctx, service, input.ProviderConfigID, "")
		if err != nil {
			return nil, err
		}
		result, err := db.From(ctx).Exec(ctx, `insert into oauth_sources (service, managed_project_id, provider_config_id)
			select ?, ?, ? where exists (select 1 from managed_project where managed_project_id = ?)
			on conflict (service) do update set managed_project_id = excluded.managed_project_id,
			provider_config_id = excluded.provider_config_id`, service, project.ManagedProjectID, config.ID, project.ManagedProjectID)
		if err != nil {
			return nil, err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return nil, err
		}
		if affected == 0 {
			return nil, &Error{Code: "oauth_source_mismatch", Message: "The project was removed while selecting the OAuth source.", StatusCode: http.StatusConflict}
		}
		return &SourceState{
			Mode:             "saas",
			ManagedProjectID: project.ManagedProjectID,
			ProjectID:        project.ProjectID,
			ProviderConfigID: config.ID,
		}, nil
	default:
		return nil, &Error{Code: "invalid_input", Message: "Use mode local, or mode saas with providerConfigId.", StatusCode: http.StatusBadRequest}
	}
}

// ResolveConfig validates one hosted configuration for source selection.
func (s *Service) ResolveConfig(ctx context.Context, service, configID, managedProjectID string) (*models.ManagedProject, *ProviderConfig, error) {
	provider, err := s.provider(service)
	if err != nil {
		return nil, nil, err
	}
	if _, err := s.requireOrigin(ctx); err != nil {
		return nil, nil, err
	}
	project, config, err := s.ResolveExecutionConfig(ctx, service, configID, managedProjectID)
	if err != nil {
		return nil, nil, err
	}
	if provider.OAuth2 != nil {
		options := make(map[string]contract.OAuthAuthorizationOption, len(provider.OAuth2.AuthorizationOptions))
		for _, option := range provider.OAuth2.AuthorizationOptions {
			options[option.ID] = option
		}
		required := map[string]bool{}
		var collect func(id string)
		collect = func(id string) {
			if required[id] {
				return
			}
			required[id] = true
			for _, dependency := range options[id].Requires {
				collect(dependency)
			}
		}
		// DefaultSelected is a UI default and may be deselected; only Required options and their dependencies are mandatory.
		for _, option := range provider.OAuth2.AuthorizationOptions {
			if option.Required {
				collect(option.ID)
			}
		}
		effective := map[string]bool{}
		for _, scope := range config.EffectiveScopes {
			effective[scope] = true
		}
		for scope := range required {
			if !effective[scope] {
				return nil, nil, &Error{Code: "oauth_source_scope_missing", Message: "The SaaS configuration is missing required OAuth scopes.", StatusCode: http.StatusBadRequest}
			}
		}
	}
	supportsAction := false
	if s.Catalog != nil {
		for _, actionID := range config.ActionIDs {
			if action, owner, ok := s.Catalog.Action(actionID); ok && owner.Service == service && action.Service == service {
				supportsAction = true
				break
			}
		}
	} else {
		supportsAction = len(config.ActionIDs) > 0
	}
	if !supportsAction && !config.ProxyAvailable {
		return nil, nil, &Error{Code: "oauth_source_unsupported", Message: "This configuration has no compatible actions or proxy capability.", StatusCode: http.StatusBadRequest}
	}

	return project, config, nil
}

// ResolveExecutionConfig returns the project and one discovered configuration
// bound to the requested service and project identity.
func (s *Service) ResolveExecutionConfig(ctx context.Context, service, configID, managedProjectID string) (*models.ManagedProject, *ProviderConfig, error) {
	project, err := s.requireProject(ctx, managedProjectID)
	if err != nil {
		return nil, nil, err
	}
	discovery, err := s.discover(ctx, project)
	if err != nil {
		return nil, nil, err
	}
	for index := range discovery.ProviderConfigs {
		config := discovery.ProviderConfigs[index]
		if config.ID == configID && config.Service == service {
			return project, &config, nil
		}
	}

	return nil, nil, &Error{Code: "oauth_source_mismatch", Message: "Select an available OAuth configuration for this service.", StatusCode: http.StatusConflict}
}

func (s *Service) requireProject(ctx context.Context, managedProjectID string) (*models.ManagedProject, error) {
	project, err := s.Project(ctx)
	if errors.Is(err, ErrSaasNotConfigured) {
		return nil, &Error{Code: "oauth_source_not_configured", Message: "Configure a SaaS project first.", StatusCode: http.StatusServiceUnavailable}
	}
	if err != nil {
		return nil, err
	}
	if managedProjectID != "" && managedProjectID != project.ManagedProjectID {
		return nil, &Error{Code: "oauth_source_mismatch", Message: "The OAuth project binding no longer matches.", StatusCode: http.StatusConflict}
	}

	return project, nil
}

func (s *Service) discover(ctx context.Context, project *models.ManagedProject) (*Discovery, error) {
	discovery, err := s.client().Discover(ctx, project)
	if err != nil {
		return nil, err
	}
	if discovery.ProjectID != project.ProjectID {
		return nil, &Error{Code: "oauth_source_mismatch", Message: "SaaS project identity does not match the saved configuration.", StatusCode: http.StatusConflict}
	}

	return discovery, nil
}

func (s *Service) provider(service string) (*contract.Provider, error) {
	if s.Catalog == nil {
		return nil, &Error{Code: "unknown_service", Message: "Provider was not found.", StatusCode: http.StatusNotFound}
	}
	provider, ok := s.Catalog.Provider(service)
	if !ok {
		return nil, &Error{Code: "unknown_service", Message: "Provider was not found.", StatusCode: http.StatusNotFound}
	}
	if !hasOAuth2(provider) {
		return nil, &Error{Code: "unsupported_auth_type", Message: "This provider does not support OAuth.", StatusCode: http.StatusBadRequest}
	}

	return provider, nil
}

func hasOAuth2(provider *contract.Provider) bool {
	if provider == nil {
		return false
	}
	if provider.OAuth2 != nil {
		return true
	}
	for _, authType := range provider.AuthTypes {
		if authType == models.AuthOAuth2 {
			return true
		}
	}

	return false
}

func (s *Service) requireOrigin(ctx context.Context) (string, error) {
	value := strings.TrimSpace(config.From(ctx).App.URL)
	if value == "" {
		return "", &Error{Code: "oauth_source_configuration_error", Message: "Set APP_URL to an explicit HTTP(S) origin before enabling SaaS OAuth.", StatusCode: http.StatusBadRequest, Reason: "origin_required"}
	}
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Path != "" && parsed.Path != "/") {
		return "", &Error{Code: "oauth_source_configuration_error", Message: "Set APP_URL to an explicit HTTP(S) origin before enabling SaaS OAuth.", StatusCode: http.StatusBadRequest, Reason: "origin_required"}
	}

	return parsed.Scheme + "://" + parsed.Host, nil
}

// NormalizeBaseURL validates a SaaS base URL as a public HTTPS origin.
func NormalizeBaseURL(value string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Path != "" && parsed.Path != "/") {
		return "", &Error{Code: "invalid_input", Message: "SaaS baseUrl must be a public HTTPS origin.", StatusCode: http.StatusBadRequest}
	}
	if unsafeSaaSHost(parsed.Hostname()) {
		return "", &Error{Code: "invalid_input", Message: "SaaS baseUrl must be a public HTTPS origin.", StatusCode: http.StatusBadRequest}
	}

	return parsed.Scheme + "://" + parsed.Host, nil
}

func unsafeSaaSHost(host string) bool {
	lower := strings.ToLower(strings.TrimSpace(host))
	if lower == "" || lower == "localhost" || strings.HasSuffix(lower, ".localhost") ||
		strings.HasSuffix(lower, ".local") || strings.HasSuffix(lower, ".internal") ||
		lower == "metadata" || lower == "instance-data" {
		return true
	}
	if ip := net.ParseIP(lower); ip != nil {
		return !isPublicIP(ip)
	}

	return nonCanonicalNumericHost(lower)
}

var saasHTTPTransport = newSaaSTransport()

func newSaaSTransport() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// Environment proxies would bypass the validated target address.
	transport.Proxy = nil
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		if unsafeSaaSHost(host) {
			return nil, errors.New("SaaS host is not public")
		}
		if ip := net.ParseIP(host); ip != nil {
			if !isPublicIP(ip) {
				return nil, errors.New("SaaS host is not public")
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
			if !isPublicIP(address.IP) {
				return nil, errors.New("SaaS host is not public")
			}
			validated = append(validated, address.IP.String())
		}
		if len(validated) == 0 {
			return nil, errors.New("SaaS host is not public")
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

func isPublicIP(ip net.IP) bool {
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
