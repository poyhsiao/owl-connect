package models

// OAuthSource maps a provider service to the managed project and provider
// configuration that host its OAuth flow (GLOSSARY: OAuth Source). It lives
// beside oauth_apps: a Workspace's own OAuth client and the hosted source are
// alternatives chosen by the Connection's source.
type OAuthSource struct {
	// ID is the service name, which is the table's primary key.
	ID               string `json:"service" db:"service"`
	ManagedProjectID string `json:"managed_project_id"`
	ProviderConfigID string `json:"provider_config_id"`
}

func (OAuthSource) TableName() string { return "oauth_sources" }

// Service is the provider service this source applies to.
func (s OAuthSource) Service() string { return s.ID }
