package catalog

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"
)

// providerManifestFile is the embedded upstream index filename; the catalog
// metadata glob must skip it because it is not provider metadata.
const providerManifestFile = "provider_manifest.json"

// providerManifestJSON is the upstream provider index generated from
// _reference/catalog/apps. Regenerate it with scripts/provider-manifest.sh.
//
//go:embed provider_manifest.json
var providerManifestJSON []byte

// ManifestProvider is one upstream provider summarized from the generated
// catalog metadata. The manifest covers the complete upstream surface (ADR-0001),
// independent of which providers have been migrated.
type ManifestProvider struct {
	Service     string   `json:"service"`
	DisplayName string   `json:"displayName"`
	AuthTypes   []string `json:"authTypes"`
	Actions     int      `json:"actions"`
	Triggers    int      `json:"triggers"`
}

var loadProviderManifest = sync.OnceValues(func() ([]ManifestProvider, error) {
	var providers []ManifestProvider
	if err := json.Unmarshal(providerManifestJSON, &providers); err != nil {
		return nil, fmt.Errorf("decode provider manifest: %w", err)
	}

	return providers, nil
})

// ProviderManifest returns every upstream provider, migrated or not.
func ProviderManifest() ([]ManifestProvider, error) {
	return loadProviderManifest()
}
