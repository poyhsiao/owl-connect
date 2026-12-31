package productivity

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

var googlesheetsSpreadsheetIDPattern = regexp.MustCompile(`/spreadsheets/d/([A-Za-z0-9_-]+)`)

var googlesheetsPermissionMarkers = []string{
	"permission_denied",
	"accessnotconfigured",
	"insufficientfilepermissions",
	"appnotauthorizedtofile",
	"the caller does not have permission",
	"has not been used in project",
}

var googlesheetsQuotaMarkers = []string{"ratelimitexceeded", "dailylimitexceeded"}

// GooglesheetsTriggerExecutor implements googlesheets.on_row_added.
type GooglesheetsTriggerExecutor struct {
	client  *http.Client
	baseURL string
	trigger *providers.TriggerExecutor
}

func NewGooglesheetsTriggerExecutor() *GooglesheetsTriggerExecutor {
	executor := &GooglesheetsTriggerExecutor{client: http.DefaultClient, baseURL: googlesheetsAPIBaseURL}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "googlesheets",
		TriggerID: "googlesheets.on_row_added",
		Read:      executor.read,
	}
	return executor
}

func (e *GooglesheetsTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

type googlesheetsConfig struct {
	colStart       string
	colEnd         string
	dateTimeRender string
	firstDataRow   int
	headerRow      int
	maxRowsPerPoll int
	sheet          string
	spreadsheetID  string
	valueRender    string
}

type googlesheetsCheckpoint struct {
	lastRowNumber int
	sheetID       int
	spreadsheetID string
}

type googlesheetsSheet struct {
	rowCount int
	sheetID  int
	title    string
}

func googlesheetsResolveConfig(config map[string]any) googlesheetsConfig {
	rangeText, _ := config["columnRange"].(string)
	rangeText = strings.TrimSpace(rangeText)
	colStart, colEnd := rangeText, ""
	if separator := strings.Index(rangeText, ":"); separator >= 0 {
		colStart, colEnd = rangeText[:separator], rangeText[separator+1:]
	}
	if colEnd == "" {
		colEnd = colStart
	}
	spreadsheet, _ := config["spreadsheetId"].(string)
	spreadsheet = strings.TrimSpace(spreadsheet)
	if match := googlesheetsSpreadsheetIDPattern.FindStringSubmatch(spreadsheet); len(match) == 2 {
		spreadsheet = match[1]
	}
	dateTimeRender, _ := config["dateTimeRender"].(string)
	valueRender, _ := config["valueRender"].(string)
	sheet, _ := config["sheet"].(string)
	firstDataRow, _ := triggerPollInt(config["firstDataRow"])
	if firstDataRow < 1 {
		firstDataRow = 2
	}
	headerRow, _ := triggerPollInt(config["headerRow"])
	if headerRow < 1 {
		headerRow = 1
	}
	return googlesheetsConfig{
		colStart:       colStart,
		colEnd:         colEnd,
		dateTimeRender: dateTimeRender,
		firstDataRow:   firstDataRow,
		headerRow:      headerRow,
		maxRowsPerPoll: triggerPollClampInt(config["maxRowsPerPoll"], 100, 1, 500),
		sheet:          sheet,
		spreadsheetID:  spreadsheet,
		valueRender:    valueRender,
	}
}

func googlesheetsReadCheckpoint(value any) (googlesheetsCheckpoint, error) {
	object, ok := providers.TriggerMap(value)
	if !ok {
		return googlesheetsCheckpoint{}, triggerPollPermanent("Google Sheets checkpoint is invalid; recreate the Trigger.")
	}
	spreadsheetID, _ := object["spreadsheetId"].(string)
	sheetID, sheetOK := triggerPollInt(object["sheetId"])
	lastRowNumber, rowOK := triggerPollInt(object["lastRowNumber"])
	if spreadsheetID == "" || !sheetOK || !rowOK {
		return googlesheetsCheckpoint{}, triggerPollPermanent("Google Sheets checkpoint is invalid; recreate the Trigger.")
	}
	return googlesheetsCheckpoint{spreadsheetID: spreadsheetID, sheetID: sheetID, lastRowNumber: lastRowNumber}, nil
}

func googlesheetsCheckpointMap(checkpoint googlesheetsCheckpoint) map[string]any {
	return map[string]any{
		"lastRowNumber": checkpoint.lastRowNumber,
		"sheetId":       checkpoint.sheetID,
		"spreadsheetId": checkpoint.spreadsheetID,
	}
}

func (e *GooglesheetsTriggerExecutor) get(ctx context.Context, req contract.TriggerExecuteRequest, endpoint string, query url.Values) (triggerPollResponse, error) {
	response, err := triggerPollCall(ctx, e.client, e.baseURL, req.Credentials, "Google Sheets", http.MethodGet, endpoint, query, nil)
	if err != nil {
		return triggerPollResponse{}, triggerPollTransient("Google Sheets proxy request to " + endpoint + " failed.")
	}
	return response, nil
}

func googlesheetsSuccess(response triggerPollResponse, operation string) error {
	if response.Status >= 200 && response.Status < 300 {
		return nil
	}
	if response.Status == http.StatusUnauthorized {
		return triggerPollConnection("Google Sheets " + operation + " rejected the Connection.")
	}
	haystack := strings.ToLower(triggerPollCompactString(response.Data))
	if response.Status == http.StatusForbidden {
		if containsMarker(haystack, googlesheetsQuotaMarkers) {
			return triggerPollTransient("Google Sheets " + operation + " was rate limited.")
		}
		if containsMarker(haystack, googlesheetsPermissionMarkers) {
			return triggerPollConnection("Google Sheets " + operation + " rejected the Connection.")
		}
	}
	if response.Status == http.StatusBadRequest && strings.Contains(haystack, "unable to parse range") {
		return triggerPollPermanent("Google Sheets rejected the configured range.")
	}
	if response.Status == http.StatusRequestEntityTooLarge {
		return triggerPollPermanent("Google Sheets response is too large; narrow columnRange.")
	}
	return triggerPollTransient(triggerPollMessage("Google Sheets %s failed with status %d.", operation, response.Status))
}

func (e *GooglesheetsTriggerExecutor) resolveSheet(ctx context.Context, req contract.TriggerExecuteRequest, config googlesheetsConfig) (googlesheetsSheet, error) {
	response, err := e.get(ctx, req, "/spreadsheets/"+url.PathEscape(config.spreadsheetID), url.Values{
		"fields": {"sheets.properties(sheetId,title,sheetType,gridProperties)"},
	})
	if err != nil {
		return googlesheetsSheet{}, err
	}
	if response.Status == http.StatusNotFound {
		return googlesheetsSheet{}, triggerPollPermanent("The Google Sheets spreadsheet was not found.")
	}
	if err := googlesheetsSuccess(response, "spreadsheet metadata fetch"); err != nil {
		return googlesheetsSheet{}, err
	}
	object, _ := providers.TriggerMap(response.Data)
	byID := -1
	if digitsOnly(config.sheet) {
		byID = decimalToInt(config.sheet)
	}
	for _, raw := range asArray(object["sheets"]) {
		entry, ok := providers.TriggerMap(raw)
		if !ok {
			continue
		}
		properties, ok := providers.TriggerMap(entry["properties"])
		if !ok {
			continue
		}
		sheetID, idOK := triggerPollInt(properties["sheetId"])
		title, titleOK := properties["title"].(string)
		if !idOK || !titleOK {
			continue
		}
		if byID >= 0 {
			if sheetID != byID {
				continue
			}
		} else if title != config.sheet {
			continue
		}
		if sheetType, _ := properties["sheetType"].(string); sheetType != "" && sheetType != "GRID" {
			return googlesheetsSheet{}, triggerPollPermanent("The Google Sheets tab is not a grid sheet.")
		}
		grid, _ := providers.TriggerMap(properties["gridProperties"])
		rowCount, rowOK := triggerPollInt(grid["rowCount"])
		if !rowOK {
			return googlesheetsSheet{}, triggerPollTransient("Google Sheets tab metadata is incomplete.")
		}
		return googlesheetsSheet{rowCount: rowCount, sheetID: sheetID, title: title}, nil
	}
	return googlesheetsSheet{}, triggerPollPermanent(`Google Sheets tab "` + config.sheet + `" does not exist.`)
}

func (e *GooglesheetsTriggerExecutor) values(
	ctx context.Context,
	req contract.TriggerExecuteRequest,
	config googlesheetsConfig,
	sheet googlesheetsSheet,
	start, end int,
	operation string,
) ([][]any, error) {
	response, err := e.get(ctx, req, googlesheetsValuesEndpoint(config, sheet, start, end), url.Values{
		"dateTimeRenderOption": {config.dateTimeRender},
		"majorDimension":       {"ROWS"},
		"valueRenderOption":    {config.valueRender},
	})
	if err != nil {
		return nil, err
	}
	if err := googlesheetsSuccess(response, operation); err != nil {
		return nil, err
	}
	object, _ := providers.TriggerMap(response.Data)
	return readRows(object["values"]), nil
}

func (e *GooglesheetsTriggerExecutor) header(
	ctx context.Context,
	req contract.TriggerExecuteRequest,
	config googlesheetsConfig,
	sheet googlesheetsSheet,
) ([]any, error) {
	response, err := e.get(ctx, req, googlesheetsValuesEndpoint(config, sheet, config.headerRow, config.headerRow), url.Values{
		"majorDimension":    {"ROWS"},
		"valueRenderOption": {"FORMATTED_VALUE"},
	})
	if err != nil {
		return nil, err
	}
	if err := googlesheetsSuccess(response, "header row fetch"); err != nil {
		return nil, err
	}
	object, _ := providers.TriggerMap(response.Data)
	rows := readRows(object["values"])
	if len(rows) == 0 {
		return nil, nil
	}
	return rows[0], nil
}

func (e *GooglesheetsTriggerExecutor) lastNonEmptyRow(
	ctx context.Context,
	req contract.TriggerExecuteRequest,
	config googlesheetsConfig,
	sheet googlesheetsSheet,
) (int, error) {
	if sheet.rowCount < config.firstDataRow {
		return config.firstDataRow - 1, nil
	}
	rows, err := e.values(ctx, req, config, sheet, config.firstDataRow, sheet.rowCount, "full-range scan")
	if err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return config.firstDataRow - 1, nil
	}
	return config.firstDataRow + len(rows) - 1, nil
}

func (e *GooglesheetsTriggerExecutor) anchor(
	ctx context.Context,
	req contract.TriggerExecuteRequest,
	config googlesheetsConfig,
	sheet googlesheetsSheet,
) (map[string]any, error) {
	lastRow, err := e.lastNonEmptyRow(ctx, req, config, sheet)
	if err != nil {
		return nil, err
	}
	return googlesheetsCheckpointMap(googlesheetsCheckpoint{
		lastRowNumber: lastRow,
		sheetID:       sheet.sheetID,
		spreadsheetID: config.spreadsheetID,
	}), nil
}

func googlesheetsValuesEndpoint(config googlesheetsConfig, sheet googlesheetsSheet, start, end int) string {
	title := url.PathEscape("'" + strings.ReplaceAll(sheet.title, "'", "''") + "'")
	return "/spreadsheets/" + url.PathEscape(config.spreadsheetID) + "/values/" +
		title + "!" + config.colStart + intToString(start) + ":" + config.colEnd + intToString(end)
}

func googlesheetsColumnNumber(letters string) int {
	value := 0
	for _, letter := range strings.ToUpper(letters) {
		if letter < 'A' || letter > 'Z' {
			continue
		}
		value = value*26 + int(letter-'A') + 1
	}
	return value
}

func googlesheetsColumnLetters(value int) string {
	letters := ""
	for rest := value; rest > 0; rest = (rest - 1) / 26 {
		letters = string(rune('A'+(rest-1)%26)) + letters
	}
	return letters
}

func googlesheetsEmpty(cells []any) bool {
	for _, cell := range cells {
		if cell != nil && cell != "" {
			return false
		}
	}
	return true
}

func googlesheetsEvent(config googlesheetsConfig, sheet googlesheetsSheet, rowNumber int, cells, headers []any) map[string]any {
	row := make(map[string]any, len(cells))
	start := googlesheetsColumnNumber(config.colStart)
	for index, cell := range cells {
		heading := ""
		if index < len(headers) {
			heading, _ = headers[index].(string)
		}
		if heading == "" {
			heading = googlesheetsColumnLetters(start + index)
		}
		row[heading] = cell
	}
	dedupe := intToString(sheet.sheetID) + ":" + intToString(rowNumber) + ":" + triggerPollDigest(cells)
	return triggerPollEvent(dedupe, map[string]any{
		"row":           row,
		"rowNumber":     rowNumber,
		"sheetId":       sheet.sheetID,
		"sheetTitle":    sheet.title,
		"spreadsheetId": config.spreadsheetID,
		"values":        cells,
	})
}

func (e *GooglesheetsTriggerExecutor) read(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	config := googlesheetsResolveConfig(providers.TriggerInputConfig(req))
	sheet, err := e.resolveSheet(ctx, req, config)
	if err != nil {
		return nil, err
	}
	checkpointValue, hasCheckpoint := triggerPollCheckpoint(req.Input)
	if !hasCheckpoint {
		checkpoint, err := e.anchor(ctx, req, config, sheet)
		if err != nil {
			return nil, err
		}
		return triggerPollOutputs(checkpoint, nil, 0, false), nil
	}
	checkpoint, err := googlesheetsReadCheckpoint(checkpointValue)
	if err != nil {
		return nil, err
	}
	if checkpoint.spreadsheetID != config.spreadsheetID || checkpoint.sheetID != sheet.sheetID || checkpoint.lastRowNumber > sheet.rowCount {
		checkpointMap, err := e.anchor(ctx, req, config, sheet)
		if err != nil {
			return nil, err
		}
		return triggerPollOutputs(checkpointMap, nil, 0, false), nil
	}
	headers, err := e.header(ctx, req, config, sheet)
	if err != nil {
		return nil, err
	}
	start := min(max(config.firstDataRow, checkpoint.lastRowNumber+1), sheet.rowCount)
	end := min(start+min(config.maxRowsPerPoll, maximumPollEventsPerPage)-1, sheet.rowCount)
	rows, err := e.values(ctx, req, config, sheet, start, end, "row window fetch")
	if err != nil {
		return nil, err
	}
	last := start + len(rows) - 1
	if len(rows) < end-start+1 {
		// A short window means trailing rows are blank. Read the full range once
		// so the emitted rows and the tail checkpoint come from one snapshot.
		all := [][]any(nil)
		if sheet.rowCount >= config.firstDataRow {
			all, err = e.values(ctx, req, config, sheet, config.firstDataRow, sheet.rowCount, "full-range scan")
			if err != nil {
				return nil, err
			}
		}
		tail := config.firstDataRow + len(all) - 1
		if tail < checkpoint.lastRowNumber {
			return triggerPollOutputs(googlesheetsCheckpointMap(googlesheetsCheckpoint{
				lastRowNumber: tail,
				sheetID:       checkpoint.sheetID,
				spreadsheetID: checkpoint.spreadsheetID,
			}), nil, 0, false), nil
		}
		last = min(end, tail)
		rows = rows[:0]
		for index, cells := range all {
			rowNumber := config.firstDataRow + index
			if rowNumber >= start && rowNumber <= last {
				rows = append(rows, cells)
			}
		}
	}
	if last <= checkpoint.lastRowNumber {
		return triggerPollOutputs(googlesheetsCheckpointMap(checkpoint), nil, 0, false), nil
	}
	events := make([]map[string]any, 0, len(rows))
	filtered := 0
	for index, cells := range rows {
		rowNumber := start + index
		if rowNumber <= checkpoint.lastRowNumber {
			continue
		}
		if rowNumber == config.headerRow || googlesheetsEmpty(cells) {
			filtered++
			continue
		}
		events = append(events, googlesheetsEvent(config, sheet, rowNumber, cells, headers))
	}
	return triggerPollOutputs(googlesheetsCheckpointMap(googlesheetsCheckpoint{
		lastRowNumber: last,
		sheetID:       sheet.sheetID,
		spreadsheetID: config.spreadsheetID,
	}), events, filtered, last == end && end < sheet.rowCount), nil
}

func readRows(value any) [][]any {
	raw := asArray(value)
	rows := make([][]any, 0, len(raw))
	for _, item := range raw {
		cells := asArray(item)
		rows = append(rows, cells)
	}
	return rows
}

func digitsOnly(text string) bool {
	if text == "" {
		return false
	}
	for _, char := range text {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func decimalToInt(text string) int {
	value := 0
	for _, char := range text {
		value = value*10 + int(char-'0')
	}
	return value
}

func containsMarker(haystack string, markers []string) bool {
	for _, marker := range markers {
		if strings.Contains(haystack, marker) {
			return true
		}
	}
	return false
}
