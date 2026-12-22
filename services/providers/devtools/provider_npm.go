package devtools

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"app/services/contract"
	"app/services/credentials"
	"app/services/providers"
)

const (
	npmRegistryBaseURL  = "https://registry.npmjs.org"
	npmDownloadsBaseURL = "https://api.npmjs.org"
)

// npmDownloadPeriodPresets are the preset periods the npm downloads API accepts.
var npmDownloadPeriodPresets = map[string]bool{
	"last-day":   true,
	"last-week":  true,
	"last-month": true,
	"last-year":  true,
}

// npmExecutor implements the npm registry, downloads and advisory actions.
// The registry host serves package metadata and search; the downloads host
// serves download counts and trends.
type npmExecutor struct {
	client       *http.Client
	baseURL      string
	downloadsURL string
}

func NewNpmExecutor() *npmExecutor {
	return &npmExecutor{client: http.DefaultClient, baseURL: npmRegistryBaseURL, downloadsURL: npmDownloadsBaseURL}
}

func (e *npmExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ProviderAPIKey(req.Credentials, "npm", false)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "npm.get_current_user":
		return e.currentUser(ctx, apiKey)
	case "npm.search_packages":
		return e.searchPackages(ctx, req.Input, apiKey)
	case "npm.get_package":
		return e.getPackage(ctx, req.Input, apiKey)
	case "npm.get_package_version":
		return e.getPackageVersion(ctx, req.Input, apiKey)
	case "npm.get_package_download_counts":
		return e.packageDownloadCounts(ctx, req.Input)
	case "npm.get_package_download_trend":
		return e.packageDownloadTrend(ctx, req.Input)
	case "npm.get_version_download_counts":
		return e.versionDownloadCounts(ctx, req.Input)
	case "npm.audit_package_versions":
		return e.auditPackageVersions(ctx, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// NPMIdentitySpec declares npm's identity query; IdentityRunner owns the
// auth, call, classify, parse, extract and redact flow.
var NPMIdentitySpec = credentials.IdentitySpec{
	Label:           "npm",
	Path:            "/-/whoami",
	Injection:       providers.APIKeyHeader("authorization", "Bearer "),
	ErrorMessage:    npmErrorMessage,
	IdentityFields:  []string{"username"},
	InvalidResponse: "npm returned an invalid user response",
	MissingIdentity: "npm returned an invalid username.",
}

// QueryIdentity resolves the npm username of an access token. A token the
// registry rejects is contract.ErrCredentialInvalid; anything else stays a transient
// failure for the caller to retry.
func (e *npmExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	return providers.NewIdentityRunner(e.client, e.baseURL, NPMIdentitySpec).QueryIdentity(ctx, credential)
}

type npmRequest struct {
	BaseURL string
	Path    string
	APIKey  string
	Accept  string
	Method  string
	Body    any
}

// request performs one npm API call and returns the decoded JSON payload.
func (e *npmExecutor) request(ctx context.Context, in npmRequest) (any, error) {
	baseURL := in.BaseURL
	if baseURL == "" {
		baseURL = e.baseURL
	}
	method := in.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{}
	if in.Accept != "" {
		headers["accept"] = in.Accept
	}
	if in.APIKey != "" {
		headers["authorization"] = "Bearer " + in.APIKey
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     baseURL + in.Path,
		Body:    in.Body,
		Headers: headers,
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, npmStatusError(raw, status)
	}

	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "npm returned invalid JSON.")
	}

	return value, nil
}

// npmStatusError maps an npm error response: 429 stays rate_limited, while
// authentication failures and 5xx become provider_error/502.
func npmStatusError(raw []byte, status int) error {
	return providers.ProviderStatusError(status, npmErrorMessage(raw))
}

func npmErrorMessage(raw []byte) string {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	switch payload := value.(type) {
	case string:
		return strings.TrimSpace(payload)
	case map[string]any:
		for _, field := range []string{"message", "error", "reason"} {
			if text, ok := payload[field].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}

	return ""
}

func (e *npmExecutor) currentUser(ctx context.Context, apiKey string) (any, error) {
	if apiKey == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "get_current_user requires an npm access token connection.")
	}

	payload, err := e.request(ctx, npmRequest{Path: "/-/whoami", APIKey: apiKey})
	if err != nil {
		return nil, err
	}
	body, err := npmObject(payload, "npm returned an invalid user response")
	if err != nil {
		return nil, err
	}
	username, err := npmString(body["username"], "username")
	if err != nil {
		return nil, err
	}

	return map[string]any{"username": username}, nil
}

func (e *npmExecutor) searchPackages(ctx context.Context, input map[string]any, apiKey string) (any, error) {
	rawText, ok := input["text"].(string)
	if !ok || strings.TrimSpace(rawText) == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "text must be a non-empty string.")
	}
	if length := utf8.RuneCountInString(rawText); length < 2 || length > 64 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "text must be between 2 and 64 characters.")
	}
	text := strings.TrimSpace(rawText)
	size, hasSize, err := providers.ProviderOptionalInt(input, "size")
	if err != nil {
		return nil, err
	}
	if hasSize && (size < 1 || size > 250) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "size must be between 1 and 250.")
	}
	from, hasFrom, err := providers.ProviderOptionalInt(input, "from")
	if err != nil {
		return nil, err
	}
	if hasFrom && from < 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "from must be zero or greater.")
	}

	query := "text=" + npmQueryEscape(text)
	if hasSize {
		query += "&size=" + strconv.Itoa(size)
	}
	if hasFrom {
		query += "&from=" + strconv.Itoa(from)
	}

	payload, err := e.request(ctx, npmRequest{Path: "/-/v1/search?" + query, APIKey: apiKey})
	if err != nil {
		return nil, err
	}

	return npmObject(payload, "npm returned an invalid search response")
}

func (e *npmExecutor) getPackage(ctx context.Context, input map[string]any, apiKey string) (any, error) {
	packageName, err := npmInputString(input, "packageName")
	if err != nil {
		return nil, err
	}

	payload, err := e.request(ctx, npmRequest{
		Path:   "/" + npmEncode(packageName),
		APIKey: apiKey,
		Accept: "application/vnd.npm.install-v1+json",
	})
	if err != nil {
		return nil, err
	}
	packument, err := npmObject(payload, "npm returned an invalid package response")
	if err != nil {
		return nil, err
	}
	distTags, err := npmStringRecord(packument["dist-tags"], "dist-tags")
	if err != nil {
		return nil, err
	}
	versions, err := npmObject(packument["versions"], "npm returned invalid package versions")
	if err != nil {
		return nil, err
	}
	versionNames := make([]string, 0, len(versions))
	for version := range versions {
		versionNames = append(versionNames, version)
	}
	sortStrings(versionNames)

	name, err := npmString(packument["name"], "name")
	if err != nil {
		return nil, err
	}
	latestVersion, err := npmString(distTags["latest"], "latest dist-tag")
	if err != nil {
		return nil, err
	}
	modified, err := npmString(packument["modified"], "modified timestamp")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"name":          name,
		"distTags":      distTags,
		"latestVersion": latestVersion,
		"modified":      modified,
		"versionNames":  versionNames,
		"versionCount":  len(versionNames),
	}, nil
}

func (e *npmExecutor) getPackageVersion(ctx context.Context, input map[string]any, apiKey string) (any, error) {
	packageName, err := npmInputString(input, "packageName")
	if err != nil {
		return nil, err
	}
	version := strings.TrimSpace(providers.ProviderOptionalString(input, "version"))
	if version == "" {
		version = "latest"
	}

	payload, err := e.request(ctx, npmRequest{
		Path:   "/" + npmEncode(packageName) + "/" + npmEncode(version),
		APIKey: apiKey,
	})
	if err != nil {
		return nil, err
	}

	return npmObject(payload, "npm returned an invalid package version response")
}

// npmDownloadPeriod is a preset period or an inclusive custom date range.
type npmDownloadPeriod struct {
	path      string
	startDate string
	endDate   string
}

func (e *npmExecutor) packageDownloadCounts(ctx context.Context, input map[string]any) (any, error) {
	packageNames, err := npmPackageNames(input["packageNames"])
	if err != nil {
		return nil, err
	}
	period, err := npmReadDownloadPeriod(input["period"])
	if err != nil {
		return nil, err
	}
	if err := npmEnforceBulkPeriodLimit(period, len(packageNames)); err != nil {
		return nil, err
	}

	points := make(map[string]npmDownloadPoint, len(packageNames))
	unscoped := make([]string, 0, len(packageNames))
	for _, packageName := range packageNames {
		if !strings.HasPrefix(packageName, "@") {
			unscoped = append(unscoped, packageName)
		}
	}
	unscopedPoints, err := e.readUnscopedDownloadPoints(ctx, unscoped, period)
	if err != nil {
		return nil, err
	}
	for _, point := range unscopedPoints {
		points[point.packageName] = point
	}
	for _, packageName := range packageNames {
		if !strings.HasPrefix(packageName, "@") {
			continue
		}
		point, err := e.readDownloadPoint(ctx, packageName, period)
		if err != nil {
			return nil, err
		}
		points[point.packageName] = point
	}

	ordered := make([]npmDownloadPoint, 0, len(packageNames))
	for _, packageName := range packageNames {
		point, ok := points[packageName]
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "npm returned no download count for %s.", packageName)
		}
		ordered = append(ordered, point)
	}
	first := ordered[0]
	for _, point := range ordered {
		if point.start != first.start || point.end != first.end {
			return nil, contract.Errorf(contract.ErrProviderRequest, "npm returned inconsistent download count periods.")
		}
	}

	packages := make([]any, 0, len(ordered))
	for _, point := range ordered {
		packages = append(packages, map[string]any{"packageName": point.packageName, "downloads": point.downloads})
	}

	return map[string]any{"start": first.start, "end": first.end, "packages": packages}, nil
}

// npmDownloadPoint is one package's download total for a period.
type npmDownloadPoint struct {
	packageName string
	downloads   int
	start       string
	end         string
}

func (e *npmExecutor) readUnscopedDownloadPoints(ctx context.Context, packageNames []string, period npmDownloadPeriod) ([]npmDownloadPoint, error) {
	if len(packageNames) == 0 {
		return nil, nil
	}
	if len(packageNames) == 1 {
		point, err := e.readDownloadPoint(ctx, packageNames[0], period)
		if err != nil {
			return nil, err
		}
		return []npmDownloadPoint{point}, nil
	}

	encoded := make([]string, 0, len(packageNames))
	for _, packageName := range packageNames {
		encoded = append(encoded, npmEncode(packageName))
	}
	payload, err := e.request(ctx, npmRequest{
		BaseURL: e.downloadsURL,
		Path:    "/downloads/point/" + period.path + "/" + strings.Join(encoded, ","),
	})
	if err != nil {
		return nil, err
	}
	body, err := npmObject(payload, "npm returned an invalid bulk download count response")
	if err != nil {
		return nil, err
	}

	points := make([]npmDownloadPoint, 0, len(packageNames))
	for _, packageName := range packageNames {
		value, exists := body[packageName]
		if exists && value == nil {
			return nil, providers.ProviderStatusError(http.StatusNotFound, "npm package not found: "+packageName)
		}
		point, err := npmNormalizeDownloadPoint(value, packageName, "npm returned no download count for "+packageName)
		if err != nil {
			return nil, err
		}
		points = append(points, point)
	}

	return points, nil
}

func (e *npmExecutor) readDownloadPoint(ctx context.Context, packageName string, period npmDownloadPeriod) (npmDownloadPoint, error) {
	payload, err := e.request(ctx, npmRequest{
		BaseURL: e.downloadsURL,
		Path:    "/downloads/point/" + period.path + "/" + npmEncode(packageName),
	})
	if err != nil {
		return npmDownloadPoint{}, err
	}

	return npmNormalizeDownloadPoint(payload, packageName, "npm returned an invalid download count for "+packageName)
}

func npmNormalizeDownloadPoint(payload any, packageName, message string) (npmDownloadPoint, error) {
	point, err := npmObject(payload, message)
	if err != nil {
		return npmDownloadPoint{}, err
	}
	returnedName, err := npmReturnedPackageName(point["package"], packageName)
	if err != nil {
		return npmDownloadPoint{}, err
	}
	downloads, err := npmNonNegativeInteger(point["downloads"], "download count for "+packageName)
	if err != nil {
		return npmDownloadPoint{}, err
	}
	start, err := npmString(point["start"], "download start date")
	if err != nil {
		return npmDownloadPoint{}, err
	}
	end, err := npmString(point["end"], "download end date")
	if err != nil {
		return npmDownloadPoint{}, err
	}

	return npmDownloadPoint{packageName: returnedName, downloads: downloads, start: start, end: end}, nil
}

func npmReadDownloadPeriod(value any) (npmDownloadPeriod, error) {
	if preset, ok := value.(string); ok && npmDownloadPeriodPresets[preset] {
		return npmDownloadPeriod{path: preset}, nil
	}
	rangeValue, ok := value.(map[string]any)
	if !ok {
		return npmDownloadPeriod{}, contract.Errorf(contract.ErrInvalidInput, "period must be a supported preset or date range.")
	}
	startDate, err := npmInputString(rangeValue, "startDate")
	if err != nil {
		return npmDownloadPeriod{}, contract.Errorf(contract.ErrInvalidInput, "period.startDate must be a non-empty string.")
	}
	endDate, err := npmInputString(rangeValue, "endDate")
	if err != nil {
		return npmDownloadPeriod{}, contract.Errorf(contract.ErrInvalidInput, "period.endDate must be a non-empty string.")
	}
	if startDate > endDate {
		return npmDownloadPeriod{}, contract.Errorf(contract.ErrInvalidInput, "endDate must be on or after startDate.")
	}

	return npmDownloadPeriod{path: startDate + ":" + endDate, startDate: startDate, endDate: endDate}, nil
}

func npmEnforceBulkPeriodLimit(period npmDownloadPeriod, packageCount int) error {
	if packageCount <= 1 || period.startDate == "" || period.endDate == "" {
		return nil
	}
	start, err := time.Parse("2006-01-02", period.startDate)
	if err != nil {
		return contract.Errorf(contract.ErrInvalidInput, "period.startDate must use YYYY-MM-DD.")
	}
	end, err := time.Parse("2006-01-02", period.endDate)
	if err != nil {
		return contract.Errorf(contract.ErrInvalidInput, "period.endDate must use YYYY-MM-DD.")
	}
	inclusiveDays := int(end.Sub(start).Hours()/24) + 1
	if inclusiveDays > 365 {
		return contract.Errorf(contract.ErrInvalidInput, "custom periods for multiple packages cannot exceed 365 days.")
	}

	return nil
}

// npmPackageNames validates and de-duplicates the packageNames input array.
func npmPackageNames(value any) ([]string, error) {
	var items []any
	switch list := value.(type) {
	case []any:
		items = list
	case []string:
		items = make([]any, len(list))
		for index, item := range list {
			items[index] = item
		}
	}
	if len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "packageNames must contain at least one package.")
	}
	if len(items) > 128 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "packageNames must contain at most 128 packages.")
	}

	seen := make(map[string]bool, len(items))
	names := make([]string, 0, len(items))
	for index, item := range items {
		text, ok := item.(string)
		text = strings.TrimSpace(text)
		if !ok || text == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "packageNames[%d] must be a non-empty string.", index)
		}
		if seen[text] {
			continue
		}
		seen[text] = true
		names = append(names, text)
	}

	return names, nil
}

func (e *npmExecutor) packageDownloadTrend(ctx context.Context, input map[string]any) (any, error) {
	packageName, err := npmInputString(input, "packageName")
	if err != nil {
		return nil, err
	}
	period, err := npmReadDownloadPeriod(input["period"])
	if err != nil {
		return nil, err
	}

	payload, err := e.request(ctx, npmRequest{
		BaseURL: e.downloadsURL,
		Path:    "/downloads/range/" + period.path + "/" + npmEncode(packageName),
	})
	if err != nil {
		return nil, err
	}
	body, err := npmObject(payload, "npm returned an invalid download trend response")
	if err != nil {
		return nil, err
	}
	daily, err := npmArray(body["downloads"], "npm returned invalid daily download counts")
	if err != nil {
		return nil, err
	}
	dailyDownloads := make([]any, 0, len(daily))
	total := 0
	for _, item := range daily {
		entry, err := npmObject(item, "npm returned an invalid daily download count")
		if err != nil {
			return nil, err
		}
		day, err := npmString(entry["day"], "download day")
		if err != nil {
			return nil, err
		}
		downloads, err := npmNonNegativeInteger(entry["downloads"], "daily download count")
		if err != nil {
			return nil, err
		}
		total += downloads
		dailyDownloads = append(dailyDownloads, map[string]any{"day": day, "downloads": downloads})
	}
	returnedName, err := npmReturnedPackageName(body["package"], packageName)
	if err != nil {
		return nil, err
	}
	start, err := npmString(body["start"], "download start date")
	if err != nil {
		return nil, err
	}
	end, err := npmString(body["end"], "download end date")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"packageName":    returnedName,
		"start":          start,
		"end":            end,
		"totalDownloads": total,
		"dailyDownloads": dailyDownloads,
	}, nil
}

func (e *npmExecutor) versionDownloadCounts(ctx context.Context, input map[string]any) (any, error) {
	packageName, err := npmInputString(input, "packageName")
	if err != nil {
		return nil, err
	}

	payload, err := e.request(ctx, npmRequest{
		BaseURL: e.downloadsURL,
		Path:    "/versions/" + npmEncode(packageName) + "/last-week",
	})
	if err != nil {
		return nil, err
	}
	body, err := npmObject(payload, "npm returned an invalid version download response")
	if err != nil {
		return nil, err
	}
	downloads, err := npmObject(body["downloads"], "npm returned invalid version download counts")
	if err != nil {
		return nil, err
	}

	entries := make([]npmVersionDownload, 0, len(downloads))
	total := 0
	for version, count := range downloads {
		value, err := npmNonNegativeInteger(count, "download count for version "+version)
		if err != nil {
			return nil, err
		}
		total += value
		entries = append(entries, npmVersionDownload{version: version, downloads: value})
	}
	sortVersionDownloads(entries)
	versions := make([]any, 0, len(entries))
	for _, entry := range entries {
		versions = append(versions, map[string]any{"version": entry.version, "downloads": entry.downloads})
	}
	returnedName, err := npmReturnedPackageName(body["package"], packageName)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"packageName":    returnedName,
		"period":         "last-week",
		"totalDownloads": total,
		"versions":       versions,
	}, nil
}

// npmVersionDownload is one version's download count.
type npmVersionDownload struct {
	version   string
	downloads int
}

func sortVersionDownloads(entries []npmVersionDownload) {
	// Insertion sort keeps the comparator readable: downloads descending, then
	// version ascending.
	for i := 1; i < len(entries); i++ {
		for j := i; j > 0; j-- {
			left, right := entries[j-1], entries[j]
			if left.downloads > right.downloads || (left.downloads == right.downloads && left.version <= right.version) {
				break
			}
			entries[j-1], entries[j] = entries[j], entries[j-1]
		}
	}
}

// npmAuditPackage is one package name with the exact versions to audit.
type npmAuditPackage struct {
	name     string
	versions []string
}

func (e *npmExecutor) auditPackageVersions(ctx context.Context, input map[string]any) (any, error) {
	packages, err := npmAuditPackages(input["packages"])
	if err != nil {
		return nil, err
	}

	body := make(map[string][]string, len(packages))
	for _, pkg := range packages {
		body[pkg.name] = pkg.versions
	}
	payload, err := e.request(ctx, npmRequest{
		Path:   "/-/npm/v1/security/advisories/bulk",
		Method: http.MethodPost,
		Body:   body,
	})
	if err != nil {
		return nil, err
	}
	advisoryPayload, err := npmObject(payload, "npm returned an invalid advisory response")
	if err != nil {
		return nil, err
	}

	results := make([]any, 0, len(packages))
	affected := 0
	advisoryCount := 0
	for _, pkg := range packages {
		advisories := []any{}
		if value, exists := advisoryPayload[pkg.name]; exists {
			advisories, err = npmAdvisories(value, pkg.name)
			if err != nil {
				return nil, err
			}
		}
		if len(advisories) > 0 {
			affected++
		}
		advisoryCount += len(advisories)
		results = append(results, map[string]any{
			"packageName":       pkg.name,
			"requestedVersions": pkg.versions,
			"advisories":        advisories,
		})
	}

	return map[string]any{
		"summary": map[string]any{
			"packageCount":         len(results),
			"affectedPackageCount": affected,
			"advisoryCount":        advisoryCount,
		},
		"packages": results,
	}, nil
}

func npmAuditPackages(value any) ([]npmAuditPackage, error) {
	record, ok := value.(map[string]any)
	if !ok || len(record) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "packages must contain at least one package.")
	}

	names := make([]string, 0, len(record))
	for name := range record {
		names = append(names, name)
	}
	sortStrings(names)

	packages := make([]npmAuditPackage, 0, len(names))
	for _, rawName := range names {
		packageName := strings.TrimSpace(rawName)
		rawVersions := record[rawName]
		if packageName == "" || !npmIsNonEmptyArray(rawVersions) {
			label := packageName
			if label == "" {
				label = "<empty>"
			}
			return nil, contract.Errorf(contract.ErrInvalidInput, "packages.%s must contain at least one exact version.", label)
		}
		versions := make([]string, 0)
		seen := make(map[string]bool)
		for index, rawVersion := range npmAnyArray(rawVersions) {
			version := strings.TrimSpace(npmOptionalString(rawVersion))
			if version == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "packages.%s[%d] must be a non-empty string.", packageName, index)
			}
			if !npmIsExactVersion(version) {
				return nil, contract.Errorf(contract.ErrInvalidInput, "packages.%s must contain exact semantic versions, not tags or ranges.", packageName)
			}
			if seen[version] {
				continue
			}
			seen[version] = true
			versions = append(versions, version)
		}
		packages = append(packages, npmAuditPackage{name: packageName, versions: versions})
	}

	return packages, nil
}

func npmAdvisories(value any, packageName string) ([]any, error) {
	items, err := npmArray(value, "npm returned invalid advisories for "+packageName)
	if err != nil {
		return nil, err
	}

	advisories := make([]any, 0, len(items))
	for _, item := range items {
		advisory, err := npmObject(item, "npm returned an invalid advisory for "+packageName)
		if err != nil {
			return nil, err
		}
		id, err := npmNonNegativeInteger(advisory["id"], "advisory id")
		if err != nil {
			return nil, err
		}
		advisoryURL, err := npmString(advisory["url"], "advisory URL")
		if err != nil {
			return nil, err
		}
		title, err := npmString(advisory["title"], "advisory title")
		if err != nil {
			return nil, err
		}
		severity, err := npmString(advisory["severity"], "advisory severity")
		if err != nil {
			return nil, err
		}
		vulnerableVersions, err := npmString(advisory["vulnerable_versions"], "vulnerable version range")
		if err != nil {
			return nil, err
		}
		cwe, err := npmOptionalStringArray(advisory["cwe"], "advisory CWE")
		if err != nil {
			return nil, err
		}
		cvss, err := npmCvss(advisory["cvss"])
		if err != nil {
			return nil, err
		}
		advisories = append(advisories, map[string]any{
			"id":                 id,
			"url":                advisoryURL,
			"title":              title,
			"severity":           severity,
			"vulnerableVersions": vulnerableVersions,
			"cwe":                cwe,
			"cvss":               cvss,
		})
	}

	return advisories, nil
}

func npmCvss(value any) (map[string]any, error) {
	cvss, err := npmObject(value, "npm returned invalid advisory CVSS data")
	if err != nil {
		return nil, err
	}
	score, ok := npmNumber(cvss["score"])
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "npm returned an invalid advisory CVSS score.")
	}
	var vectorString any
	rawVector, exists := cvss["vectorString"]
	if !exists {
		return nil, contract.Errorf(contract.ErrProviderRequest, "npm returned an invalid advisory CVSS vector.")
	}
	if rawVector != nil {
		text, err := npmString(rawVector, "advisory CVSS vector")
		if err != nil {
			return nil, err
		}
		vectorString = text
	}

	return map[string]any{"score": score, "vectorString": vectorString}, nil
}

func npmOptionalStringArray(value any, fieldName string) ([]any, error) {
	if value == nil {
		return []any{}, nil
	}
	items, err := npmArray(value, "npm returned an invalid "+fieldName)
	if err != nil {
		return nil, err
	}
	result := make([]any, 0, len(items))
	for _, item := range items {
		text, err := npmString(item, fieldName)
		if err != nil {
			return nil, err
		}
		result = append(result, text)
	}

	return result, nil
}

func npmReturnedPackageName(value any, expected string) (string, error) {
	returned, err := npmString(value, "package name")
	if err != nil {
		return "", err
	}
	if returned != expected {
		return "", contract.Errorf(contract.ErrProviderRequest, "npm returned download data for %s instead of %s.", returned, expected)
	}

	return returned, nil
}

func npmObject(value any, message string) (map[string]any, error) {
	object, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}

	return object, nil
}

func npmArray(value any, message string) ([]any, error) {
	array, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}

	return array, nil
}

func npmString(value any, fieldName string) (string, error) {
	text := strings.TrimSpace(npmOptionalString(value))
	if text == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "npm returned an invalid %s.", fieldName)
	}

	return text, nil
}

func npmInputString(input map[string]any, name string) (string, error) {
	text := strings.TrimSpace(npmOptionalString(input[name]))
	if text == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", name)
	}

	return text, nil
}

func npmOptionalString(value any) string {
	text, _ := value.(string)

	return text
}

func npmNonNegativeInteger(value any, fieldName string) (int, error) {
	number, ok := npmNumber(value)
	if !ok || number < 0 || number != math.Trunc(number) {
		return 0, contract.Errorf(contract.ErrProviderRequest, "npm returned an invalid %s.", fieldName)
	}

	return int(number), nil
}

func npmNumber(value any) (float64, bool) {
	switch number := value.(type) {
	case float64:
		if math.IsNaN(number) || math.IsInf(number, 0) {
			return 0, false
		}
		return number, true
	case int:
		return float64(number), true
	case json.Number:
		parsed, err := number.Float64()
		if err != nil {
			return 0, false
		}
		return parsed, true
	default:
		return 0, false
	}
}

func npmStringRecord(value any, fieldName string) (map[string]string, error) {
	record, err := npmObject(value, "npm returned an invalid "+fieldName)
	if err != nil {
		return nil, err
	}
	result := make(map[string]string, len(record))
	for key, item := range record {
		if text, ok := item.(string); ok {
			result[key] = text
		}
	}

	return result, nil
}

func npmAnyArray(value any) []any {
	switch list := value.(type) {
	case []any:
		return list
	case []string:
		items := make([]any, len(list))
		for index, item := range list {
			items[index] = item
		}
		return items
	default:
		return nil
	}
}

func npmIsNonEmptyArray(value any) bool {
	return len(npmAnyArray(value)) > 0
}

func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}

// npmEncode percent-encodes a path segment like JavaScript's encodeURIComponent.
func npmEncode(value string) string {
	const hex = "0123456789ABCDEF"
	var builder strings.Builder
	for index := 0; index < len(value); index++ {
		character := value[index]
		switch {
		case character >= 'A' && character <= 'Z',
			character >= 'a' && character <= 'z',
			character >= '0' && character <= '9',
			character == '-', character == '_', character == '.', character == '!',
			character == '~', character == '*', character == '\'', character == '(', character == ')':
			builder.WriteByte(character)
		default:
			builder.WriteByte('%')
			builder.WriteByte(hex[character>>4])
			builder.WriteByte(hex[character&0x0f])
		}
	}

	return builder.String()
}

func npmQueryEscape(value string) string {
	const hex = "0123456789ABCDEF"
	var builder strings.Builder
	for index := range len(value) {
		character := value[index]
		switch {
		case character >= 'A' && character <= 'Z',
			character >= 'a' && character <= 'z',
			character >= '0' && character <= '9',
			character == '-', character == '_', character == '.', character == '~':
			builder.WriteByte(character)
		case character == ' ':
			builder.WriteByte('+')
		default:
			builder.WriteByte('%')
			builder.WriteByte(hex[character>>4])
			builder.WriteByte(hex[character&0x0f])
		}
	}

	return builder.String()
}

// npmIsExactVersion reports whether input is an exact semantic version
// (optionally prefixed with "v"), rejecting tags and ranges.
func npmIsExactVersion(input string) bool {
	version := strings.TrimPrefix(input, "v")
	buildSeparator := strings.Index(version, "+")
	if buildSeparator != strings.LastIndex(version, "+") {
		return false
	}
	versionWithoutBuild := version
	if buildSeparator != -1 {
		versionWithoutBuild = version[:buildSeparator]
		if !npmValidSemverIdentifiers(version[buildSeparator+1:], false) {
			return false
		}
	}
	prereleaseSeparator := strings.Index(versionWithoutBuild, "-")
	core := versionWithoutBuild
	if prereleaseSeparator != -1 {
		core = versionWithoutBuild[:prereleaseSeparator]
		if !npmValidSemverIdentifiers(versionWithoutBuild[prereleaseSeparator+1:], true) {
			return false
		}
	}
	identifiers := strings.Split(core, ".")
	if len(identifiers) != 3 {
		return false
	}
	for _, identifier := range identifiers {
		if !npmNumericIdentifier(identifier) || (identifier != "0" && strings.HasPrefix(identifier, "0")) {
			return false
		}
	}

	return true
}

func npmValidSemverIdentifiers(value string, rejectNumericLeadingZero bool) bool {
	identifiers := strings.Split(value, ".")
	if len(identifiers) == 0 {
		return false
	}
	for _, identifier := range identifiers {
		if identifier == "" || !npmSemverIdentifier(identifier) {
			return false
		}
		if rejectNumericLeadingZero && npmNumericIdentifier(identifier) && identifier != "0" && strings.HasPrefix(identifier, "0") {
			return false
		}
	}

	return true
}

func npmSemverIdentifier(value string) bool {
	for index := range len(value) {
		character := value[index]
		isDigit := character >= '0' && character <= '9'
		isUpper := character >= 'A' && character <= 'Z'
		isLower := character >= 'a' && character <= 'z'
		if !isDigit && !isUpper && !isLower && character != '-' {
			return false
		}
	}

	return true
}

func npmNumericIdentifier(value string) bool {
	if value == "" {
		return false
	}
	for index := range len(value) {
		if value[index] < '0' || value[index] > '9' {
			return false
		}
	}

	return true
}
