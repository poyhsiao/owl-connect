package devtools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	clickhouseDefaultDatabase = "default"
	clickhouseValidationQuery = "SELECT currentDatabase() AS database, version() AS version"
)

type clickhouseCredential struct {
	BaseURL         string `json:"baseUrl"`
	Username        string `json:"username"`
	Password        string `json:"password"`
	DefaultDatabase string `json:"defaultDatabase"`
}

type clickhouseContext struct {
	baseURL         string
	username        string
	password        string
	defaultDatabase string
}

// clickhouseExecutor implements the ClickHouse HTTP query actions, the
// currentDatabase()/version() identity query, and the ClickHouse proxy.
type clickhouseExecutor struct {
	client              *http.Client
	AllowPrivateNetwork bool
	timeout             time.Duration
}

func NewClickhouseExecutor() *clickhouseExecutor {
	return &clickhouseExecutor{client: http.DefaultClient, timeout: 30 * time.Second, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

func (e *clickhouseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := e.readCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "clickhouse.execute_query":
		query, err := providers.ProviderInputString(req.Input, "query")
		if err != nil {
			return nil, err
		}
		database := credential.defaultDatabase
		if requested := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "database")); requested != "" {
			database = requested
		}
		settings := clickhouseSettings(req.Input["settings"])
		maxExecutionTime, _, err := providers.ProviderOptionalInt(req.Input, "maxExecutionTime")
		if err != nil {
			return nil, err
		}
		payload, err := e.requestJSON(ctx, credential, query, database, nil, settings, maxExecutionTime, false)
		if err != nil {
			return nil, err
		}
		return clickhouseQueryOutput(payload), nil
	case "clickhouse.list_databases":
		includeTables, _ := req.Input["includeTables"].(bool)
		query := strings.Join([]string{
			"SELECT name, engine, toString(uuid) AS uuid",
			"FROM system.databases",
			"WHERE ({pattern:String} = '' OR name LIKE {pattern:String})",
			"ORDER BY name",
		}, " ")
		if includeTables {
			query = strings.Join([]string{
				"SELECT d.name, d.engine, toString(d.uuid) AS uuid, groupArray(t.name) AS tables",
				"FROM system.databases AS d",
				"LEFT JOIN system.tables AS t ON t.database = d.name",
				"WHERE ({pattern:String} = '' OR d.name LIKE {pattern:String})",
				"GROUP BY d.name, d.engine, d.uuid",
				"ORDER BY d.name",
			}, " ")
		}
		payload, err := e.requestJSON(ctx, credential, query, credential.defaultDatabase, map[string]any{
			"pattern": strings.TrimSpace(providers.ProviderOptionalString(req.Input, "pattern")),
		}, nil, 0, false)
		if err != nil {
			return nil, err
		}
		databases := make([]any, 0)
		for _, row := range clickhouseRows(payload) {
			name, err := clickhouseResponseString(row["name"], "database name")
			if err != nil {
				return nil, err
			}
			databases = append(databases, map[string]any{
				"name":   name,
				"engine": clickhouseNullableString(row["engine"]),
				"uuid":   clickhouseNullableString(row["uuid"]),
				"tables": clickhouseStringArray(row["tables"]),
				"raw":    row,
			})
		}
		return map[string]any{"databases": databases, "total": len(databases), "raw": payload}, nil
	case "clickhouse.list_tables":
		return e.listTables(ctx, credential, req.Input)
	case "clickhouse.get_table_schema":
		return e.tableSchema(ctx, credential, req.Input)
	case "clickhouse.get_database_schema":
		return e.databaseSchema(ctx, credential, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity runs the validation query and reports baseUrl:username.
func (e *clickhouseExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := e.readCredential(credential)
	if err != nil {
		return "", err
	}
	payload, err := e.requestJSON(ctx, parsed, clickhouseValidationQuery, parsed.defaultDatabase, nil, nil, 0, true)
	if err != nil {
		return "", err
	}
	rows := clickhouseRows(payload)
	if len(rows) > 0 {
		if database := strings.TrimSpace(clickhouseOptionalString(rows[0]["database"])); database != "" {
			parsed.defaultDatabase = database
		}
	}

	return "clickhouse:" + parsed.baseURL + ":" + parsed.username, nil
}

func (e *clickhouseExecutor) readCredential(credentials string) (clickhouseContext, error) {
	if strings.TrimSpace(credentials) == "" {
		return clickhouseContext{}, contract.Errorf(contract.ErrCredentialInvalid, "The ClickHouse Connection credential is required.")
	}
	var credential clickhouseCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return clickhouseContext{}, contract.Errorf(contract.ErrCredentialInvalid, "The ClickHouse Connection credential must be a JSON object.")
	}
	baseURL, err := e.normalizeBaseURL(credential.BaseURL)
	if err != nil {
		return clickhouseContext{}, err
	}
	username := strings.TrimSpace(credential.Username)
	password := credential.Password
	if username == "" || password == "" {
		return clickhouseContext{}, contract.Errorf(contract.ErrCredentialInvalid, "The ClickHouse Connection credential needs username and password.")
	}
	database := strings.TrimSpace(credential.DefaultDatabase)
	if database == "" {
		database = clickhouseDefaultDatabase
	}

	return clickhouseContext{baseURL: baseURL, username: username, password: password, defaultDatabase: database}, nil
}

// normalizeBaseURL accepts an http(s) endpoint without embedded credentials,
// blocking private addresses unless explicitly allowed.
func (e *clickhouseExecutor) normalizeBaseURL(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "baseUrl is required.")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The ClickHouse Connection baseUrl must be an absolute URL.")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The ClickHouse Connection baseUrl must use http or https.")
	}
	if parsed.User != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The ClickHouse Connection baseUrl must not include credentials.")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The ClickHouse Connection baseUrl must not target a private address.")
		}
	}
	parsed.Fragment = ""

	return parsed.String(), nil
}

func (e *clickhouseExecutor) requestJSON(ctx context.Context, credential clickhouseContext, query, database string, parameters, settings map[string]any, maxExecutionTime int, validate bool) (map[string]any, error) {
	target, err := url.Parse(credential.baseURL)
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The ClickHouse Connection baseUrl is invalid.")
	}
	values := target.Query()
	values.Set("default_format", "JSON")
	values.Set("database", database)
	for key, value := range parameters {
		values.Set("param_"+key, clickhouseParameter(value))
	}
	for key, value := range settings {
		values.Set(key, clickhouseParameter(value))
	}
	if maxExecutionTime > 0 {
		values.Set("max_execution_time", strconv.Itoa(maxExecutionTime))
	}
	target.RawQuery = values.Encode()

	callCtx := ctx
	if e.timeout > 0 {
		var cancel context.CancelFunc
		callCtx, cancel = context.WithTimeout(ctx, e.timeout)
		defer cancel()
	}
	raw, status, err := providers.DoProviderCall(callCtx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     target.String(),
		RawBody: query,
		Headers: map[string]string{
			"accept":        "application/json",
			"content-type":  "text/plain; charset=utf-8",
			"authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(credential.username+":"+credential.password)),
		},
	})
	if err != nil {
		if callCtx.Err() == context.DeadlineExceeded {
			message := "ClickHouse request timed out"
			if e.timeout > 0 {
				message += " after " + e.timeout.String()
			}
			return nil, &contract.RuntimeError{Code: "provider_error", Status: http.StatusGatewayTimeout, Message: message}
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "ClickHouse request failed: %s", err)
	}
	text := string(raw)
	if status < 200 || status >= 300 {
		return nil, clickhouseError(status, text, validate)
	}
	if strings.TrimSpace(text) == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ClickHouse returned an empty response")
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ClickHouse returned invalid JSON")
	}

	return payload, nil
}

func clickhouseError(status int, text string, validate bool) error {
	message := strings.TrimSpace(text)
	if message == "" {
		message = fmt.Sprintf("ClickHouse request failed with %d", status)
	}
	if validate && (status == 400 || status == 401 || status == 403) {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}
	if status == 400 || status == 404 || status == 422 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if status == 429 {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}

	return providers.ProviderStatusError(status, message)
}

func clickhouseParameter(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return fmt.Sprint(typed)
	}
}

func clickhouseSettings(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	settings := map[string]any{}
	for key, setting := range record {
		switch setting.(type) {
		case string, float64, bool:
			settings[key] = setting
		}
	}
	if len(settings) == 0 {
		return nil
	}

	return settings
}

func clickhouseRows(payload map[string]any) []map[string]any {
	array, ok := payload["data"].([]any)
	if !ok {
		return nil
	}
	rows := make([]map[string]any, 0, len(array))
	for _, item := range array {
		if record, ok := item.(map[string]any); ok {
			rows = append(rows, record)
		}
	}

	return rows
}

func clickhouseQueryOutput(payload map[string]any) map[string]any {
	rows := clickhouseRows(payload)
	rowCount := len(rows)
	if number, ok := payload["rows"].(float64); ok && number == float64(int64(number)) {
		rowCount = int(number)
	}
	statistics, _ := payload["statistics"].(map[string]any)

	return map[string]any{
		"rows":     rows,
		"rowCount": rowCount,
		"columns":  clickhouseMeta(payload["meta"]),
		"statistics": map[string]any{
			"elapsed":   clickhouseNullableNumber(statistics["elapsed"]),
			"rowsRead":  clickhouseNullableInteger(statistics["rows_read"]),
			"bytesRead": clickhouseNullableInteger(statistics["bytes_read"]),
		},
		"raw": payload,
	}
}

func clickhouseMeta(value any) []any {
	array, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0)
	for _, item := range array {
		record, _ := item.(map[string]any)
		name := strings.TrimSpace(clickhouseOptionalString(record["name"]))
		columnType := strings.TrimSpace(clickhouseOptionalString(record["type"]))
		if name != "" && columnType != "" {
			out = append(out, map[string]any{"name": name, "type": columnType})
		}
	}

	return out
}

func clickhouseStringArray(value any) []any {
	array, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(array))
	for _, item := range array {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}

	return out
}

func clickhouseFlag(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case float64:
		return typed != 0
	case string:
		return typed == "1" || strings.EqualFold(typed, "true")
	default:
		return false
	}
}

func clickhouseNullableString(value any) any {
	if text, ok := value.(string); ok && text != "" {
		return text
	}

	return nil
}

func clickhouseNullableInteger(value any) any {
	if number, ok := value.(float64); ok && number == float64(int64(number)) {
		return int64(number)
	}

	return nil
}

func clickhouseNullableNumber(value any) any {
	if number, ok := value.(float64); ok {
		return number
	}

	return nil
}

func clickhouseResponseString(value any, field string) (string, error) {
	if text, ok := value.(string); ok && text != "" {
		return text, nil
	}

	return "", contract.Errorf(contract.ErrProviderRequest, "ClickHouse field %s is missing", field)
}

func clickhouseOptionalString(value any) string {
	text, _ := value.(string)

	return text
}

func clickhouseTableKey(database, table string) string {
	return database + "\x00" + table
}

func clickhouseNormalizeTables(rows []map[string]any, includePrimaryKey bool, columnsByTable map[string][]string) ([]any, error) {
	tables := make([]any, 0, len(rows))
	for _, row := range rows {
		database, err := clickhouseResponseString(row["database"], "table database")
		if err != nil {
			return nil, err
		}
		name, err := clickhouseResponseString(row["name"], "table name")
		if err != nil {
			return nil, err
		}
		table := map[string]any{
			"database":     database,
			"name":         name,
			"engine":       clickhouseNullableString(row["engine"]),
			"isTemporary":  clickhouseFlag(row["is_temporary"]),
			"primaryKey":   nil,
			"sortingKey":   nil,
			"partitionKey": nil,
			"columns":      []any{},
			"totalRows":    clickhouseNullableInteger(row["total_rows"]),
			"totalBytes":   clickhouseNullableInteger(row["total_bytes"]),
			"raw":          row,
		}
		if includePrimaryKey {
			table["primaryKey"] = clickhouseNullableString(row["primary_key"])
			table["sortingKey"] = clickhouseNullableString(row["sorting_key"])
			table["partitionKey"] = clickhouseNullableString(row["partition_key"])
		}
		if columns := columnsByTable[clickhouseTableKey(database, name)]; len(columns) > 0 {
			table["columns"] = stringsToAny(columns)
		}
		tables = append(tables, table)
	}

	return tables, nil
}

func stringsToAny(values []string) []any {
	out := make([]any, 0, len(values))
	for _, value := range values {
		out = append(out, value)
	}

	return out
}

func clickhouseGroupColumns(rows []map[string]any, fallbackDatabase string) map[string][]string {
	columnsByTable := map[string][]string{}
	for _, row := range rows {
		database := strings.TrimSpace(clickhouseOptionalString(row["database"]))
		if database == "" {
			database = fallbackDatabase
		}
		table := strings.TrimSpace(clickhouseOptionalString(row["table"]))
		name := strings.TrimSpace(clickhouseOptionalString(row["name"]))
		if database == "" || table == "" || name == "" {
			continue
		}
		key := clickhouseTableKey(database, table)
		columnsByTable[key] = append(columnsByTable[key], name)
	}

	return columnsByTable
}

func clickhouseSumMetric(tables []any, key string) any {
	total := int64(0)
	for _, item := range tables {
		table, _ := item.(map[string]any)
		value, ok := table[key].(int64)
		if !ok {
			return nil
		}
		total += value
	}

	return total
}

func (e *clickhouseExecutor) listTables(ctx context.Context, credential clickhouseContext, input map[string]any) (any, error) {
	database := strings.TrimSpace(providers.ProviderOptionalString(input, "database"))
	pattern := strings.TrimSpace(providers.ProviderOptionalString(input, "pattern"))
	includeViews := true
	if value, ok := input["includeViews"].(bool); ok {
		includeViews = value
	}
	includeColumns, _ := input["includeColumns"].(bool)
	includePrimaryKey, _ := input["includePrimaryKey"].(bool)
	parameters := map[string]any{
		"database":      database,
		"pattern":       pattern,
		"include_views": clickhouseFlagNumber(includeViews),
	}
	payload, err := e.requestJSON(ctx, credential, strings.Join([]string{
		"SELECT database, name, engine, is_temporary, total_rows, total_bytes,",
		"primary_key, sorting_key, partition_key",
		"FROM system.tables",
		"WHERE ({database:String} = '' OR database = {database:String})",
		"AND ({pattern:String} = '' OR name LIKE {pattern:String})",
		"AND is_temporary = 0",
		"AND ({include_views:UInt8} = 1",
		"OR engine NOT IN ('View', 'MaterializedView', 'LiveView', 'WindowView'))",
		"ORDER BY database, name",
	}, " "), credential.defaultDatabase, parameters, nil, 0, false)
	if err != nil {
		return nil, err
	}
	columnsByTable := map[string][]string{}
	if includeColumns {
		columnsPayload, err := e.requestJSON(ctx, credential, strings.Join([]string{
			"SELECT c.database, c.table, c.name",
			"FROM system.columns AS c",
			"INNER JOIN system.tables AS t ON t.database = c.database AND t.name = c.table",
			"WHERE ({database:String} = '' OR c.database = {database:String})",
			"AND ({pattern:String} = '' OR c.table LIKE {pattern:String})",
			"AND t.is_temporary = 0",
			"AND ({include_views:UInt8} = 1",
			"OR t.engine NOT IN ('View', 'MaterializedView', 'LiveView', 'WindowView'))",
			"ORDER BY c.database, c.table, c.position",
		}, " "), credential.defaultDatabase, parameters, nil, 0, false)
		if err != nil {
			return nil, err
		}
		columnsByTable = clickhouseGroupColumns(clickhouseRows(columnsPayload), "")
	}
	tables, err := clickhouseNormalizeTables(clickhouseRows(payload), includePrimaryKey, columnsByTable)
	if err != nil {
		return nil, err
	}

	return map[string]any{"tables": tables, "total": len(tables), "raw": payload}, nil
}

func (e *clickhouseExecutor) tableSchema(ctx context.Context, credential clickhouseContext, input map[string]any) (any, error) {
	database := credential.defaultDatabase
	if requested := strings.TrimSpace(providers.ProviderOptionalString(input, "database")); requested != "" {
		database = requested
	}
	table, err := providers.ProviderInputString(input, "table")
	if err != nil {
		return nil, err
	}
	parameters := map[string]any{"database": database, "table": table}
	tablePayload, err := e.requestJSON(ctx, credential, strings.Join([]string{
		"SELECT database, name, engine, is_temporary, total_rows, total_bytes,",
		"primary_key, sorting_key, partition_key",
		"FROM system.tables",
		"WHERE database = {database:String} AND name = {table:String}",
		"LIMIT 1",
	}, " "), credential.defaultDatabase, parameters, nil, 0, false)
	if err != nil {
		return nil, err
	}
	tableInfos, err := clickhouseNormalizeTables(clickhouseRows(tablePayload), true, nil)
	if err != nil {
		return nil, err
	}
	if len(tableInfos) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "ClickHouse table not found: %s.%s", database, table)
	}
	tableInfo := tableInfos[0].(map[string]any)
	columnsPayload, err := e.requestJSON(ctx, credential, strings.Join([]string{
		"SELECT name, type, default_kind, default_expression, comment,",
		"compression_codec, is_in_primary_key, is_in_sorting_key",
		"FROM system.columns",
		"WHERE database = {database:String} AND table = {table:String}",
		"ORDER BY position",
	}, " "), credential.defaultDatabase, parameters, nil, 0, false)
	if err != nil {
		return nil, err
	}
	var samplePayload map[string]any
	if includeSample, _ := input["includeSampleData"].(bool); includeSample {
		limit := 5
		if rows, ok, err := providers.ProviderOptionalInt(input, "sampleRows"); err != nil {
			return nil, err
		} else if ok {
			limit = rows
		}
		samplePayload, err = e.requestJSON(ctx, credential,
			"SELECT * FROM {database:Identifier}.{table:Identifier} LIMIT {limit:UInt64}",
			credential.defaultDatabase,
			map[string]any{"database": database, "table": table, "limit": limit}, nil, 0, false)
		if err != nil {
			return nil, err
		}
	}
	columns := make([]any, 0)
	for _, row := range clickhouseRows(columnsPayload) {
		name, err := clickhouseResponseString(row["name"], "column name")
		if err != nil {
			return nil, err
		}
		columnType, err := clickhouseResponseString(row["type"], "column type")
		if err != nil {
			return nil, err
		}
		columns = append(columns, map[string]any{
			"name":              name,
			"type":              columnType,
			"defaultKind":       clickhouseNullableString(row["default_kind"]),
			"defaultExpression": clickhouseNullableString(row["default_expression"]),
			"comment":           clickhouseNullableString(row["comment"]),
			"compressionCodec":  clickhouseNullableString(row["compression_codec"]),
			"isInPrimaryKey":    clickhouseFlag(row["is_in_primary_key"]),
			"isInSortingKey":    clickhouseFlag(row["is_in_sorting_key"]),
			"raw":               row,
		})
	}
	sampleData := []map[string]any{}
	if samplePayload != nil {
		sampleData = clickhouseRows(samplePayload)
	}
	raw := map[string]any{"table": tablePayload, "columns": columnsPayload}
	if samplePayload != nil {
		raw["sample"] = samplePayload
	}

	return map[string]any{
		"database":     database,
		"table":        table,
		"engine":       tableInfo["engine"],
		"primaryKey":   tableInfo["primaryKey"],
		"sortingKey":   tableInfo["sortingKey"],
		"partitionKey": tableInfo["partitionKey"],
		"totalRows":    tableInfo["totalRows"],
		"totalBytes":   tableInfo["totalBytes"],
		"columns":      columns,
		"sampleData":   sampleData,
		"raw":          raw,
	}, nil
}

func (e *clickhouseExecutor) databaseSchema(ctx context.Context, credential clickhouseContext, input map[string]any) (any, error) {
	database := credential.defaultDatabase
	if requested := strings.TrimSpace(providers.ProviderOptionalString(input, "database")); requested != "" {
		database = requested
	}
	includeTableSchemas, _ := input["includeTableSchemas"].(bool)
	parameters := map[string]any{"database": database}
	existence, err := e.requestJSON(ctx, credential,
		"SELECT name FROM system.databases WHERE name = {database:String} LIMIT 1",
		credential.defaultDatabase, parameters, nil, 0, false)
	if err != nil {
		return nil, err
	}
	if len(clickhouseRows(existence)) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "ClickHouse database not found: %s", database)
	}
	tablesPayload, err := e.requestJSON(ctx, credential, strings.Join([]string{
		"SELECT database, name, engine, is_temporary, total_rows, total_bytes,",
		"primary_key, sorting_key, partition_key",
		"FROM system.tables",
		"WHERE database = {database:String}",
		"ORDER BY name",
	}, " "), credential.defaultDatabase, parameters, nil, 0, false)
	if err != nil {
		return nil, err
	}
	columnsByTable := map[string][]string{}
	var columnsPayload map[string]any
	if includeTableSchemas {
		columnsPayload, err = e.requestJSON(ctx, credential, strings.Join([]string{
			"SELECT table, name",
			"FROM system.columns",
			"WHERE database = {database:String}",
			"ORDER BY table, position",
		}, " "), credential.defaultDatabase, parameters, nil, 0, false)
		if err != nil {
			return nil, err
		}
		columnsByTable = clickhouseGroupColumns(clickhouseRows(columnsPayload), database)
	}
	tables, err := clickhouseNormalizeTables(clickhouseRows(tablesPayload), true, columnsByTable)
	if err != nil {
		return nil, err
	}
	raw := map[string]any{"tables": tablesPayload}
	if columnsPayload != nil {
		raw["columns"] = columnsPayload
	}

	return map[string]any{
		"database":    database,
		"tables":      tables,
		"totalTables": len(tables),
		"totalRows":   clickhouseSumMetric(tables, "totalRows"),
		"totalBytes":  clickhouseSumMetric(tables, "totalBytes"),
		"raw":         raw,
	}, nil
}

func clickhouseFlagNumber(value bool) int {
	if value {
		return 1
	}

	return 0
}

// clickhouseProxy forwards caller requests to ClickHouse with Basic auth,
// reusing the bounded generic proxy.
type clickhouseProxy struct {
	executor *clickhouseExecutor
	forward  *providers.HTTPProxyExecutor
}

func NewClickhouseProxy() *clickhouseProxy {
	return &clickhouseProxy{
		executor: NewClickhouseExecutor(),
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "Authorization", "Basic " + apiKey
			},
		},
	}
}

func (p *clickhouseProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	executor := p.executor
	credential, err := executor.readCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{
		"baseUrl": credential.baseURL,
		"apiKey":  base64.StdEncoding.EncodeToString([]byte(credential.username + ":" + credential.password)),
	})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The ClickHouse Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
