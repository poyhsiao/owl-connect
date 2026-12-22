package devtools

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	appledbDefaultSearchLimit = 20
	appledbMaxSearchLimit     = 100
)

var (
	appledbFirmwarePageURLPattern       = regexp.MustCompile(`https://appledb\.dev/firmware/[^\s]+`)
	appledbCalendarVersionSuffixPattern = regexp.MustCompile(`\s*\([^()]*\)$`)
	appledbCalendarEscapePattern        = regexp.MustCompile(`\\([nN,;\\])`)
)

// appledbExecutor implements the AppleDB lookup and search actions.
type appledbExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAppledbExecutor() *appledbExecutor {
	return &appledbExecutor{client: http.DefaultClient, baseURL: "https://api.appledb.dev"}
}

func (e *appledbExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "appledb.get_device":
		return e.getDevice(ctx, req.Input)
	case "appledb.search_devices":
		return e.searchDevices(ctx, req.Input)
	case "appledb.get_os_build":
		return e.getOSBuild(ctx, req.Input)
	case "appledb.search_os_builds":
		return e.searchOSBuilds(ctx, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *appledbExecutor) getDevice(ctx context.Context, input map[string]any) (any, error) {
	key, err := appledbRequiredInput(input, "key")
	if err != nil {
		return nil, err
	}
	segment, err := appledbPathSegment(key, "key")
	if err != nil {
		return nil, err
	}
	raw, err := e.request(ctx, "/device/"+segment+".json", "application/json")
	if err != nil {
		return nil, err
	}
	return appledbResponseObject(raw, "AppleDB device response")
}

func (e *appledbExecutor) searchDevices(ctx context.Context, input map[string]any) (any, error) {
	query, err := appledbRequiredInput(input, "query")
	if err != nil {
		return nil, err
	}
	query = strings.ToLower(query)
	typeFilter := ""
	if value, exists := input["type"]; exists && value != nil {
		text, ok := value.(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "type must be a string.")
		}
		typeFilter = strings.ToLower(strings.TrimSpace(text))
	}
	limit, err := appledbLimit(input)
	if err != nil {
		return nil, err
	}

	raw, err := e.request(ctx, "/device/main.json", "application/json")
	if err != nil {
		return nil, err
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AppleDB returned invalid JSON.")
	}
	list, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AppleDB device search response must be an array of objects.")
	}

	type rankedDevice struct {
		device map[string]any
		rank   int
		name   string
	}
	matches := make([]rankedDevice, 0, len(list))
	for _, item := range list {
		device, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "AppleDB device search response must be an array of objects.")
		}
		deviceType := appledbOptionalString(device["type"])
		if typeFilter != "" && strings.ToLower(deviceType) != typeFilter {
			continue
		}
		rank, matched := appledbDeviceRank(device, query)
		name := appledbOptionalString(device["name"])
		if !matched || name == "" || appledbOptionalString(device["key"]) == "" || deviceType == "" {
			continue
		}
		matches = append(matches, rankedDevice{device: device, rank: rank, name: name})
	}
	sort.SliceStable(matches, func(left, right int) bool {
		if matches[left].rank != matches[right].rank {
			return matches[left].rank < matches[right].rank
		}
		return matches[left].name < matches[right].name
	})

	total := len(matches)
	if limit < len(matches) {
		matches = matches[:limit]
	}
	devices := make([]any, 0, len(matches))
	for _, match := range matches {
		devices = append(devices, appledbCompactDevice(match.device))
	}
	return map[string]any{
		"devices":       devices,
		"count":         len(devices),
		"total_matches": total,
		"truncated":     total > len(devices),
	}, nil
}

func (e *appledbExecutor) getOSBuild(ctx context.Context, input map[string]any) (any, error) {
	osName, err := appledbRequiredInput(input, "os")
	if err != nil {
		return nil, err
	}
	build, err := appledbRequiredInput(input, "build")
	if err != nil {
		return nil, err
	}
	segment, err := appledbPathSegment(osName+";"+build, "os and build")
	if err != nil {
		return nil, err
	}
	raw, err := e.request(ctx, "/ios/"+segment+".json", "application/json")
	if err != nil {
		return nil, err
	}
	record, err := appledbResponseObject(raw, "AppleDB operating system build response")
	if err != nil {
		return nil, err
	}
	if include, _ := input["include_sources"].(bool); include {
		return record, nil
	}
	delete(record, "sources")
	return record, nil
}

func (e *appledbExecutor) searchOSBuilds(ctx context.Context, input map[string]any) (any, error) {
	osType, err := appledbRequiredInput(input, "os_type")
	if err != nil {
		return nil, err
	}
	query, err := appledbRequiredInput(input, "query")
	if err != nil {
		return nil, err
	}
	query = strings.ToLower(query)
	limit, err := appledbLimit(input)
	if err != nil {
		return nil, err
	}
	segment, err := appledbPathSegment(osType, "os_type")
	if err != nil {
		return nil, err
	}

	raw, err := e.request(ctx, "/ios/"+segment+"/main.ics", "text/calendar")
	if err != nil {
		return nil, err
	}
	matches := make([]appledbCalendarEntry, 0)
	for _, entry := range appledbParseCalendar(string(raw)) {
		if strings.Contains(entry.searchText, query) {
			matches = append(matches, entry)
		}
	}
	// AppleDB publishes calendar events in neither ascending nor descending
	// order, so the result limit would otherwise drop the newest builds.
	sort.SliceStable(matches, func(left, right int) bool {
		if matches[left].build.Released != matches[right].build.Released {
			return matches[left].build.Released > matches[right].build.Released
		}
		return matches[left].build.Key < matches[right].build.Key
	})

	total := len(matches)
	if limit < len(matches) {
		matches = matches[:limit]
	}
	builds := make([]any, 0, len(matches))
	for _, entry := range matches {
		builds = append(builds, entry.build.output())
	}
	return map[string]any{
		"builds":        builds,
		"count":         len(builds),
		"total_matches": total,
		"truncated":     total > len(builds),
	}, nil
}

func (e *appledbExecutor) request(ctx context.Context, path, accept string) ([]byte, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     e.baseURL + path,
		Headers: map[string]string{"accept": accept},
	})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		switch {
		case status == http.StatusNotFound:
			return nil, &contract.RuntimeError{Code: "provider_error", Status: http.StatusNotFound, Message: "AppleDB has no record at " + path}
		case status == http.StatusUnauthorized || status == http.StatusForbidden:
			return nil, providers.ProviderStatusError(status, fmt.Sprintf("AppleDB refused the request with HTTP %d", status))
		default:
			return nil, providers.ProviderStatusError(status, fmt.Sprintf("AppleDB request failed with HTTP %d", status))
		}
	}
	return raw, nil
}

func appledbRequiredInput(input map[string]any, name string) (string, error) {
	value, err := providers.ProviderInputString(input, name)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(value), nil
}

func appledbLimit(input map[string]any) (int, error) {
	limit := appledbDefaultSearchLimit
	value, ok, err := providers.ProviderOptionalInt(input, "limit")
	if err != nil {
		return 0, err
	}
	if ok {
		if value < 1 || value > appledbMaxSearchLimit {
			return 0, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 100.")
		}
		limit = value
	}
	return limit, nil
}

// appledbPathSegment guards and percent-encodes one caller-supplied path
// segment. AppleDB is static hosting that decodes %2F and collapses dot
// segments, so encoding alone cannot keep a lookup inside its prefix.
func appledbPathSegment(value, field string) (string, error) {
	if value == "." || value == ".." || strings.ContainsAny(value, `/\`) {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must not contain path separators or dot segments.", field)
	}
	var segment strings.Builder
	for index := range len(value) {
		character := value[index]
		if (character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z') ||
			(character >= '0' && character <= '9') || strings.ContainsRune("-_.!~*'()", rune(character)) {
			segment.WriteByte(character)
			continue
		}
		fmt.Fprintf(&segment, "%%%02X", character)
	}
	return segment.String(), nil
}

func appledbResponseObject(raw []byte, label string) (map[string]any, error) {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AppleDB returned invalid JSON.")
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object.", label)
	}
	return object, nil
}

func appledbOptionalString(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(text)
}

func appledbDeviceRank(device map[string]any, query string) (int, bool) {
	values := appledbDeviceMatchValues(device)
	for _, value := range values {
		if value == query {
			return 0, true
		}
	}
	for _, value := range values {
		if strings.HasPrefix(value, query) {
			return 1, true
		}
	}
	for _, value := range values {
		if strings.Contains(value, query) {
			return 2, true
		}
	}
	return 0, false
}

func appledbDeviceMatchValues(device map[string]any) []string {
	values := make([]string, 0, 16)
	add := func(value any) {
		if text := appledbOptionalString(value); text != "" {
			values = append(values, strings.ToLower(text))
		}
	}
	for _, field := range []string{"key", "name", "type", "arch", "identifier"} {
		add(device[field])
	}
	for _, field := range []string{"identifier", "alias", "model", "board", "soc"} {
		if list, ok := device[field].([]any); ok {
			for _, item := range list {
				add(item)
			}
		}
	}
	for _, field := range []string{"model", "board", "soc"} {
		add(device[field])
	}
	return values
}

func appledbCompactDevice(device map[string]any) map[string]any {
	compact := make(map[string]any, 8)
	for _, field := range []string{"key", "name", "type", "identifier", "model", "soc", "released", "discontinued"} {
		if value, ok := device[field]; ok {
			compact[field] = value
		}
	}
	return compact
}

type appledbCalendarBuild struct {
	Key      string
	OS       string
	Version  string
	Build    string
	Released string
	Summary  string
	URL      string
}

func (b appledbCalendarBuild) output() map[string]any {
	out := map[string]any{
		"key":      b.Key,
		"os":       b.OS,
		"version":  b.Version,
		"build":    b.Build,
		"released": b.Released,
		"summary":  b.Summary,
	}
	if b.URL != "" {
		out["url"] = b.URL
	}
	return out
}

type appledbCalendarEntry struct {
	build      appledbCalendarBuild
	searchText string
}

func appledbParseCalendar(calendar string) []appledbCalendarEntry {
	entries := make([]appledbCalendarEntry, 0)
	var event map[string]string
	nestedDepth := 0

	for _, line := range appledbUnfoldCalendarLines(calendar) {
		switch {
		case line == "BEGIN:VEVENT":
			event = map[string]string{}
			nestedDepth = 0
		case event == nil:
			continue
		case line == "END:VEVENT":
			if entry, ok := appledbCalendarEntryFromEvent(event); ok {
				entries = append(entries, entry)
			}
			event = nil
		case strings.HasPrefix(line, "BEGIN:"):
			nestedDepth++
		case strings.HasPrefix(line, "END:"):
			if nestedDepth > 0 {
				nestedDepth--
			}
		case nestedDepth > 0:
			continue
		default:
			separator := strings.Index(line, ":")
			if separator < 1 {
				continue
			}
			property := strings.SplitN(line[:separator], ";", 2)[0]
			event[property] = appledbUnescapeCalendarValue(line[separator+1:])
		}
	}
	return entries
}

func appledbUnfoldCalendarLines(calendar string) []string {
	lines := make([]string, 0)
	for _, line := range strings.Split(strings.ReplaceAll(calendar, "\r\n", "\n"), "\n") {
		if (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")) && len(lines) > 0 {
			lines[len(lines)-1] += line[1:]
			continue
		}
		lines = append(lines, line)
	}
	return lines
}

func appledbCalendarEntryFromEvent(event map[string]string) (appledbCalendarEntry, bool) {
	uid := appledbOptionalString(event["UID"])
	summary := appledbOptionalString(event["SUMMARY"])
	released := appledbCalendarDate(appledbOptionalString(event["DTSTART"]))
	if uid == "" || summary == "" || released == "" {
		return appledbCalendarEntry{}, false
	}
	parts := strings.Split(uid, ";")
	if len(parts) < 4 || parts[0] != "APPLEDB" || parts[1] != "FIRMWARE" {
		return appledbCalendarEntry{}, false
	}
	osName := appledbOptionalString(parts[2])
	build := appledbOptionalString(strings.Join(parts[3:], ";"))
	if osName == "" || build == "" {
		return appledbCalendarEntry{}, false
	}
	version := appledbCalendarVersion(summary, osName)
	description := event["DESCRIPTION"]
	pageURL := appledbFirmwarePageURLPattern.FindString(description)
	searchDescription := description
	if pageURL != "" {
		searchDescription = strings.Replace(description, pageURL, "", 1)
	}
	return appledbCalendarEntry{
		build: appledbCalendarBuild{
			Key:      osName + ";" + build,
			OS:       osName,
			Version:  version,
			Build:    build,
			Released: released,
			Summary:  summary,
			URL:      pageURL,
		},
		// The UID prefix and the trailing AppleDB page URL are identical on
		// every event, so indexing them would match the whole calendar.
		searchText: strings.ToLower(strings.Join([]string{osName, version, build, summary, searchDescription}, "\n")),
	}, true
}

// appledbCalendarVersion reads the version out of a summary such as
// "iOS 18.0 (22A3354)"; the build key may carry suffixes the summary lacks.
func appledbCalendarVersion(summary, osName string) string {
	withoutOS := summary
	if strings.HasPrefix(summary, osName+" ") {
		withoutOS = summary[len(osName)+1:]
	}
	if trimmed := appledbCalendarVersionSuffixPattern.ReplaceAllString(withoutOS, ""); trimmed != "" {
		return trimmed
	}
	return withoutOS
}

func appledbCalendarDate(value string) string {
	if len(value) != 8 {
		return ""
	}
	for _, character := range value {
		if character < '0' || character > '9' {
			return ""
		}
	}
	return value[:4] + "-" + value[4:6] + "-" + value[6:]
}

func appledbUnescapeCalendarValue(value string) string {
	return appledbCalendarEscapePattern.ReplaceAllStringFunc(value, func(match string) string {
		escaped := match[1]
		if escaped == 'n' || escaped == 'N' {
			return "\n"
		}
		return string(escaped)
	})
}
