package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func elasticsearchTestCredential(serverURL, fields string) string {
	return `{"baseUrl":"` + serverURL + `"` + fields + `}`
}

func elasticsearchReadBody(t *testing.T, r *http.Request) []byte {
	t.Helper()

	body, err := io.ReadAll(r.Body)
	if err != nil {
		t.Errorf("read body: %v", err)
	}

	return body
}

func elasticsearchDecode(t *testing.T, raw []byte) any {
	t.Helper()

	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Errorf("decode %q: %v", raw, err)
	}

	return value
}

func elasticsearchAssertAuth(t *testing.T, r *http.Request, want string) {
	t.Helper()

	if got := r.Header.Get("authorization"); got != want {
		t.Errorf("authorization = %q, want %q", got, want)
	}
}

func elasticsearchAssertQuery(t *testing.T, r *http.Request, want map[string]string) {
	t.Helper()

	for key, value := range want {
		if got := r.URL.Query().Get(key); got != value {
			t.Errorf("query %s = %q, want %q", key, got, value)
		}
	}
}

func elasticsearchWriteJSON(w http.ResponseWriter, raw string) {
	w.Header().Set("content-type", "application/json")
	_, _ = io.WriteString(w, raw)
}

type elasticsearchActionCase struct {
	name       string
	action     string
	input      map[string]any
	credential string
	handle     func(t *testing.T, w http.ResponseWriter, r *http.Request)
	want       any
}

func TestElasticsearchActions(t *testing.T) {
	cases := []elasticsearchActionCase{
		{
			name:   "ping_cluster",
			action: "elasticsearch.ping_cluster",
			input:  map[string]any{},
			handle: func(t *testing.T, w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/_cluster/health" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				elasticsearchAssertAuth(t, r, "ApiKey test-key")
				elasticsearchWriteJSON(w, `{"cluster_name":"es-cluster","status":"yellow","timed_out":false,"number_of_nodes":3}`)
			},
			want: map[string]any{
				"isRunning":   true,
				"statusCode":  200,
				"status":      "yellow",
				"clusterName": "es-cluster",
				"message":     "Elasticsearch cluster is reachable with yellow health.",
			},
		},
		{
			name:   "list_indices",
			action: "elasticsearch.list_indices",
			input: map[string]any{
				"index": "logs-*", "health": "green", "sortBy": "docs.count:desc",
				"expandWildcards": "open,hidden", "includePrimaryShardsOnly": true,
			},
			handle: func(t *testing.T, w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/_cat/indices/logs-*" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				elasticsearchAssertAuth(t, r, "ApiKey test-key")
				elasticsearchAssertQuery(t, r, map[string]string{
					"format": "json", "h": strings.Join(elasticsearchIndexInfoColumns, ","),
					"health": "green", "s": "docs.count:desc", "expand_wildcards": "open,hidden", "pri": "true",
				})
				elasticsearchWriteJSON(w, `[{"health":"green","status":"open","index":"logs-1","uuid":"u1","pri":"1","rep":"0","docs.count":"10","docs.deleted":"2","store.size":"1kb","pri.store.size":"1kb","creation.date":"1","creation.date.string":"2020"}]`)
			},
			want: map[string]any{"indices": []any{
				map[string]any{
					"index": "logs-1", "health": "green", "status": "open", "uuid": "u1",
					"primaryShards": "1", "replicaShards": "0", "docsCount": "10", "docsDeleted": "2",
					"storeSize": "1kb", "primaryStoreSize": "1kb", "creationDate": "1", "creationDateString": "2020",
				},
			}},
		},
		{
			name:   "get_index_schema",
			action: "elasticsearch.get_index_schema",
			input:  map[string]any{"indexName": "books"},
			handle: func(t *testing.T, w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/books" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				elasticsearchAssertQuery(t, r, map[string]string{"features": "aliases,mappings,settings"})
				elasticsearchWriteJSON(w, `{"books":{"aliases":{"books-alias":{"is_write_index":true}},"mappings":{"properties":{"title":{"type":"text"},"meta":{"properties":{"year":{"type":"integer"}}}}},"settings":{"number_of_shards":"1"}}}`)
			},
			want: map[string]any{
				"indexName": "books",
				"schema": map[string]any{
					"aliases":  map[string]any{"books-alias": map[string]any{"is_write_index": true}},
					"mappings": map[string]any{"properties": map[string]any{"title": map[string]any{"type": "text"}, "meta": map[string]any{"properties": map[string]any{"year": map[string]any{"type": "integer"}}}}},
					"settings": map[string]any{"number_of_shards": "1"},
				},
				"statistics": map[string]any{
					"totalFields": 3,
					"fieldTypes":  map[string]any{"text": 1, "object": 1, "integer": 1},
				},
			},
		},
		{
			name:   "query_index",
			action: "elasticsearch.query_index",
			input: map[string]any{
				"indexName": "books", "query": "harry", "from": float64(5), "size": float64(2),
				"fields":    []any{"title", "author"},
				"highlight": true,
				"sort":      []any{map[string]any{"field": "title"}},
				"termFilters": []any{
					map[string]any{"field": "genre", "value": "fantasy"},
				},
				"rangeFilters": []any{
					map[string]any{"field": "year", "gte": float64(2000)},
				},
				"timeFilter": map[string]any{"field": "published", "lt": "2020-01-01"},
				"aggregations": []any{
					map[string]any{"name": "by_genre", "type": "terms", "field": "genre"},
				},
			},
			handle: func(t *testing.T, w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/books/_search" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				got := elasticsearchDecode(t, elasticsearchReadBody(t, r))
				want := map[string]any{
					"from": float64(5),
					"size": float64(2),
					"query": map[string]any{"bool": map[string]any{
						"must": []any{map[string]any{"query_string": map[string]any{"query": "harry"}}},
						"filter": []any{
							map[string]any{"term": map[string]any{"genre": "fantasy"}},
							map[string]any{"range": map[string]any{"year": map[string]any{"gte": float64(2000)}}},
							map[string]any{"range": map[string]any{"published": map[string]any{"lt": "2020-01-01"}}},
						},
					}},
					"_source": []any{"title", "author"},
					"sort":    []any{map[string]any{"title": map[string]any{"order": "asc"}}},
					"highlight": map[string]any{"fields": map[string]any{
						"title": map[string]any{}, "author": map[string]any{},
					}},
					"aggs": map[string]any{"by_genre": map[string]any{"terms": map[string]any{
						"field": "genre", "size": float64(10), "order": map[string]any{"_count": "desc"},
					}}},
				}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("body = %#v, want %#v", got, want)
				}
				elasticsearchWriteJSON(w, `{"took":7,"timed_out":false,"hits":{"total":{"value":9,"relation":"eq"},"max_score":1.5,"hits":[{"_index":"books","_id":"1","_score":1.5,"_source":{"title":"Harry"},"highlight":{"title":["<em>Harry</em>"],"miss":[]}}]},"aggregations":{"by_genre":{"buckets":[{"key":"fantasy","doc_count":3}]}}}`)
			},
			want: map[string]any{
				"indexName": "books",
				"totalHits": 9,
				"hits": []any{
					map[string]any{
						"index": "books", "id": "1", "score": 1.5,
						"source":    map[string]any{"title": "Harry"},
						"highlight": map[string]any{"title": []any{"<em>Harry</em>"}},
					},
				},
				"pagination": map[string]any{"from": 5, "size": 2, "returned": 1, "hasMore": true},
				"took":       7,
				"timedOut":   false,
				"maxScore":   1.5,
				"aggregations": []any{
					map[string]any{"name": "by_genre", "result": map[string]any{"buckets": []any{map[string]any{"key": "fantasy", "doc_count": float64(3)}}}},
				},
			},
		},
		{
			name:   "create_index",
			action: "elasticsearch.create_index",
			input: map[string]any{
				"indexName": "new-index",
				"mappings":  map[string]any{"properties": map[string]any{"title": map[string]any{"type": "text"}}},
				"settings":  map[string]any{"number_of_shards": "1"},
			},
			handle: func(t *testing.T, w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPut || r.URL.Path != "/new-index" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				got := elasticsearchDecode(t, elasticsearchReadBody(t, r))
				want := map[string]any{
					"mappings": map[string]any{"properties": map[string]any{"title": map[string]any{"type": "text"}}},
					"settings": map[string]any{"number_of_shards": "1"},
				}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("body = %#v, want %#v", got, want)
				}
				elasticsearchWriteJSON(w, `{"acknowledged":true,"shards_acknowledged":true,"index":"new-index"}`)
			},
			want: map[string]any{"indexName": "new-index", "acknowledged": true, "shardsAcknowledged": true},
		},
		{
			name:   "delete_index",
			action: "elasticsearch.delete_index",
			input:  map[string]any{"indices": []any{"a", "b"}, "expectedCount": float64(2), "ignoreUnavailable": true},
			handle: func(t *testing.T, w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodDelete || r.URL.Path != "/a,b" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				elasticsearchAssertQuery(t, r, map[string]string{"ignore_unavailable": "true"})
				elasticsearchWriteJSON(w, `{"acknowledged":true}`)
			},
			want: map[string]any{"acknowledged": true, "deletedIndices": []string{"a", "b"}},
		},
		{
			name:   "update_index_mappings",
			action: "elasticsearch.update_index_mappings",
			input: map[string]any{
				"indexName":  "books",
				"properties": map[string]any{"new_field": map[string]any{"type": "keyword"}},
				"dynamic":    "strict",
			},
			handle: func(t *testing.T, w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPut || r.URL.Path != "/books/_mapping" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				got := elasticsearchDecode(t, elasticsearchReadBody(t, r))
				want := map[string]any{
					"properties": map[string]any{"new_field": map[string]any{"type": "keyword"}},
					"dynamic":    "strict",
				}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("body = %#v, want %#v", got, want)
				}
				elasticsearchWriteJSON(w, `{"acknowledged":true}`)
			},
			want: map[string]any{"indexName": "books", "acknowledged": true},
		},
		{
			name:   "get_index_stats",
			action: "elasticsearch.get_index_stats",
			input:  map[string]any{"index": "logs-*"},
			handle: func(t *testing.T, w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/logs-*/_stats/docs,store,search,indexing,get":
					if r.Method != http.MethodGet {
						t.Errorf("method = %s", r.Method)
					}
					elasticsearchWriteJSON(w, `{"indices":{"b":{"health":"green","status":"open","uuid":"u2","total":{"docs":{"count":5,"deleted":1},"store":{"size_in_bytes":100},"search":{"query_total":10,"query_time_in_millis":2,"fetch_total":3},"get":{"total":1,"time_in_millis":1},"indexing":{"index_total":4,"delete_total":0}}},"a":{"total":{"docs":{"count":1}}}}}`)
				case "/_nodes/stats/jvm":
					elasticsearchAssertQuery(t, r, map[string]string{"filter_path": elasticsearchNodeUptimeFilterPath})
					elasticsearchWriteJSON(w, `{"nodes":{"n2":{"name":"node-b","jvm":{"uptime_in_millis":1234}},"n1":{"name":"node-a","jvm":{"uptime_in_millis":1000}}}}`)
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
				}
			},
			want: map[string]any{
				"indices": []any{
					map[string]any{
						"index": "a", "health": nil, "status": nil, "uuid": nil, "docsCount": 1,
						"docsDeleted": nil, "storeSizeBytes": nil, "searchQueryTotal": nil, "searchQueryTimeMs": nil,
						"searchFetchTotal": nil, "getTotal": nil, "getTimeMs": nil, "indexingIndexTotal": nil, "indexingDeleteTotal": nil,
					},
					map[string]any{
						"index": "b", "health": "green", "status": "open", "uuid": "u2", "docsCount": 5,
						"docsDeleted": 1, "storeSizeBytes": 100, "searchQueryTotal": 10, "searchQueryTimeMs": 2,
						"searchFetchTotal": 3, "getTotal": 1, "getTimeMs": 1, "indexingIndexTotal": 4, "indexingDeleteTotal": 0,
					},
				},
				"counterWindow": map[string]any{
					"note": elasticsearchCounterWindowNote,
					"nodes": []any{
						map[string]any{"name": "node-a", "uptimeMs": 1000},
						map[string]any{"name": "node-b", "uptimeMs": 1234},
					},
				},
			},
		},
		{
			name:   "list_aliases",
			action: "elasticsearch.list_aliases",
			input:  map[string]any{"alias": "logs", "index": "logs-*"},
			handle: func(t *testing.T, w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/logs-*/_alias/logs" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				elasticsearchWriteJSON(w, `{"logs-1":{"aliases":{"logs":{"is_write_index":true,"index_routing":"r1"}}}}`)
			},
			want: map[string]any{"aliases": []any{
				map[string]any{
					"alias": "logs", "index": "logs-1", "isWriteIndex": true, "filter": nil,
					"indexRouting": "r1", "searchRouting": nil,
				},
			}},
		},
		{
			name:   "update_aliases",
			action: "elasticsearch.update_aliases",
			input: map[string]any{"actions": []any{
				map[string]any{"type": "add", "index": "logs-1", "alias": "logs", "isWriteIndex": true, "filter": map[string]any{"term": map[string]any{"env": "prod"}}, "indexRouting": "r1"},
				map[string]any{"type": "remove", "index": "logs-0", "alias": "logs"},
			}},
			handle: func(t *testing.T, w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/_aliases" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				got := elasticsearchDecode(t, elasticsearchReadBody(t, r))
				want := map[string]any{"actions": []any{
					map[string]any{"add": map[string]any{"index": "logs-1", "alias": "logs", "is_write_index": true, "filter": map[string]any{"term": map[string]any{"env": "prod"}}, "index_routing": "r1"}},
					map[string]any{"remove": map[string]any{"index": "logs-0", "alias": "logs"}},
				}}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("body = %#v, want %#v", got, want)
				}
				elasticsearchWriteJSON(w, `{"acknowledged":true}`)
			},
			want: map[string]any{"acknowledged": true, "appliedActions": 2},
		},
		{
			name:   "get_cluster_health",
			action: "elasticsearch.get_cluster_health",
			input:  map[string]any{"index": "logs-*", "level": "indices"},
			handle: func(t *testing.T, w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/_cluster/health/logs-*" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				elasticsearchAssertQuery(t, r, map[string]string{"level": "indices"})
				elasticsearchWriteJSON(w, `{"cluster_name":"es","status":"yellow","timed_out":false,"number_of_nodes":3,"number_of_data_nodes":2,"active_primary_shards":4,"active_shards":6,"relocating_shards":1,"initializing_shards":2,"unassigned_shards":3,"delayed_unassigned_shards":1,"number_of_pending_tasks":5,"active_shards_percent_as_number":50.5,"indices":{"b":{"status":"yellow","number_of_shards":1,"number_of_replicas":1,"active_primary_shards":1,"active_shards":2,"relocating_shards":0,"initializing_shards":0,"unassigned_shards":1},"a":{"status":"green"}}}`)
			},
			want: map[string]any{
				"clusterName": "es", "status": "yellow", "timedOut": false,
				"numberOfNodes": 3, "numberOfDataNodes": 2, "activePrimaryShards": 4, "activeShards": 6,
				"relocatingShards": 1, "initializingShards": 2, "unassignedShards": 3,
				"delayedUnassignedShards": 1, "numberOfPendingTasks": 5, "activeShardsPercent": 50.5,
				"indices": []any{
					map[string]any{"index": "a", "status": "green", "numberOfShards": 0, "numberOfReplicas": 0, "activePrimaryShards": 0, "activeShards": 0, "relocatingShards": 0, "initializingShards": 0, "unassignedShards": 0},
					map[string]any{"index": "b", "status": "yellow", "numberOfShards": 1, "numberOfReplicas": 1, "activePrimaryShards": 1, "activeShards": 2, "relocatingShards": 0, "initializingShards": 0, "unassignedShards": 1},
				},
			},
		},
		{
			name:   "get_cluster_nodes",
			action: "elasticsearch.get_cluster_nodes",
			input:  map[string]any{},
			handle: func(t *testing.T, w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/_nodes/stats" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				elasticsearchAssertQuery(t, r, map[string]string{"filter_path": elasticsearchClusterNodesPath})
				elasticsearchWriteJSON(w, `{"cluster_name":"es","nodes":{"n1":{"name":"b-node","roles":["master","data"],"host":"10.0.0.1","jvm":{"uptime_in_millis":100,"mem":{"heap_used_percent":42}},"fs":{"total":{"total_in_bytes":1000,"free_in_bytes":400}},"os":{"cpu":{"percent":7}}},"n0":{"name":"a-node","roles":[],"jvm":{"uptime_in_millis":200}}}}`)
			},
			want: map[string]any{"clusterName": "es", "nodes": []any{
				map[string]any{"id": "n0", "name": "a-node", "host": nil, "roles": []any{}, "uptimeMs": 200, "heapUsedPercent": nil, "cpuPercent": nil, "diskTotalBytes": nil, "diskFreeBytes": nil},
				map[string]any{"id": "n1", "name": "b-node", "host": "10.0.0.1", "roles": []any{"master", "data"}, "uptimeMs": 100, "heapUsedPercent": 42, "cpuPercent": 7, "diskTotalBytes": 1000, "diskFreeBytes": 400},
			}},
		},
		{
			name:   "list_shards",
			action: "elasticsearch.list_shards",
			input:  map[string]any{"index": "logs-*", "sortBy": "store:desc", "state": "STARTED"},
			handle: func(t *testing.T, w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/_cat/shards/logs-*" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				elasticsearchAssertQuery(t, r, map[string]string{
					"format": "json", "h": strings.Join(elasticsearchShardColumns, ","), "s": "store:desc",
				})
				elasticsearchWriteJSON(w, `[{"index":"logs-1","shard":"0","prirep":"p","state":"STARTED","docs":"5","store":"1kb","node":"n1","unassigned.reason":"-"},{"state":"UNASSIGNED","index":"logs-1"}]`)
			},
			want: map[string]any{"shards": []any{
				map[string]any{"index": "logs-1", "shard": "0", "prirep": "p", "state": "STARTED", "docs": "5", "store": "1kb", "node": "n1", "unassignedReason": nil},
			}},
		},
		{
			name:   "get_document",
			action: "elasticsearch.get_document",
			input:  map[string]any{"indexName": "books", "documentId": "1/2", "fields": []any{"title"}},
			handle: func(t *testing.T, w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.EscapedPath() != "/books/_doc/1%2F2" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				elasticsearchAssertQuery(t, r, map[string]string{"_source_includes": "title"})
				elasticsearchWriteJSON(w, `{"_index":"books","_id":"1/2","found":true,"_version":3,"_source":{"title":"x"}}`)
			},
			want: map[string]any{"index": "books", "id": "1/2", "found": true, "version": 3, "source": map[string]any{"title": "x"}},
		},
		{
			name:   "get_document_missing",
			action: "elasticsearch.get_document",
			input:  map[string]any{"indexName": "books", "documentId": "missing"},
			handle: func(t *testing.T, w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNotFound)
				elasticsearchWriteJSON(w, `{"_index":"books","_id":"missing","found":false}`)
			},
			want: map[string]any{"index": "books", "id": "missing", "found": false, "version": nil, "source": nil},
		},
		{
			name:   "index_document",
			action: "elasticsearch.index_document",
			input: map[string]any{
				"indexName": "books", "documentId": "7", "opType": "create", "refresh": "wait_for",
				"document": map[string]any{"title": "x"},
			},
			handle: func(t *testing.T, w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPut || r.URL.Path != "/books/_create/7" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				elasticsearchAssertQuery(t, r, map[string]string{"refresh": "wait_for"})
				if got := elasticsearchDecode(t, elasticsearchReadBody(t, r)); !reflect.DeepEqual(got, map[string]any{"title": "x"}) {
					t.Errorf("body = %#v", got)
				}
				elasticsearchWriteJSON(w, `{"_index":"books","_id":"7","result":"created","_version":1,"_shards":{"total":2,"successful":1,"failed":0}}`)
			},
			want: map[string]any{"index": "books", "id": "7", "result": "created", "version": 1, "successfulShards": 1, "failedShards": 0},
		},
		{
			name:   "delete_document",
			action: "elasticsearch.delete_document",
			input:  map[string]any{"indexName": "books", "documentId": "7", "refresh": "true"},
			handle: func(t *testing.T, w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodDelete || r.URL.Path != "/books/_doc/7" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				elasticsearchAssertQuery(t, r, map[string]string{"refresh": "true"})
				elasticsearchWriteJSON(w, `{"_index":"books","_id":"7","result":"deleted","_version":2}`)
			},
			want: map[string]any{"index": "books", "id": "7", "result": "deleted", "version": 2},
		},
		{
			name:   "bulk_index_documents",
			action: "elasticsearch.bulk_index_documents",
			input: map[string]any{
				"refresh": "true",
				"operations": []any{
					map[string]any{"action": "index", "indexName": "books", "documentId": "1", "document": map[string]any{"title": "a"}},
					map[string]any{"action": "delete", "indexName": "books", "documentId": "2"},
					map[string]any{"action": "update", "indexName": "books", "documentId": "3", "document": map[string]any{"title": "c"}},
				},
			},
			handle: func(t *testing.T, w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/_bulk" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				elasticsearchAssertQuery(t, r, map[string]string{"refresh": "true"})
				if got := r.Header.Get("content-type"); got != "application/x-ndjson" {
					t.Errorf("content-type = %q", got)
				}
				want := "{\"index\":{\"_index\":\"books\",\"_id\":\"1\"}}\n" +
					"{\"title\":\"a\"}\n" +
					"{\"delete\":{\"_index\":\"books\",\"_id\":\"2\"}}\n" +
					"{\"update\":{\"_index\":\"books\",\"_id\":\"3\"}}\n" +
					"{\"doc\":{\"title\":\"c\"}}\n"
				if got := string(elasticsearchReadBody(t, r)); got != want {
					t.Errorf("body = %q, want %q", got, want)
				}
				elasticsearchWriteJSON(w, `{"took":3,"errors":true,"items":[{"index":{"_index":"books","_id":"1","status":201,"result":"created"}},{"delete":{"_index":"books","_id":"2","status":404,"result":"not_found"}},{"update":{"_index":"books","_id":"3","status":409,"error":{"type":"version_conflict_engine_exception","reason":"version conflict"}}}]}`)
			},
			want: map[string]any{
				"took": 3, "errors": true, "successCount": 2, "failureCount": 1,
				"items": []any{
					map[string]any{"action": "index", "index": "books", "id": "1", "status": 201, "result": "created", "error": nil},
					map[string]any{"action": "delete", "index": "books", "id": "2", "status": 404, "result": "not_found", "error": nil},
					map[string]any{"action": "update", "index": "books", "id": "3", "status": 409, "result": nil, "error": "version conflict (version_conflict_engine_exception)"},
				},
			},
		},
		{
			name:   "count_documents",
			action: "elasticsearch.count_documents",
			input: map[string]any{
				"indexName":   "logs-*",
				"termFilters": []any{map[string]any{"field": "env", "value": "prod"}},
			},
			handle: func(t *testing.T, w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/logs-*/_count" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				got := elasticsearchDecode(t, elasticsearchReadBody(t, r))
				want := map[string]any{"query": map[string]any{"bool": map[string]any{
					"filter": []any{map[string]any{"term": map[string]any{"env": "prod"}}},
				}}}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("body = %#v, want %#v", got, want)
				}
				elasticsearchWriteJSON(w, `{"count":12,"_shards":{"total":2,"successful":2,"failed":0}}`)
			},
			want: map[string]any{"indexName": "logs-*", "count": 12, "successfulShards": 2, "failedShards": 0},
		},
		{
			name:   "delete_by_query",
			action: "elasticsearch.delete_by_query",
			input:  map[string]any{"indexName": "logs-2020", "query": "error", "maxDocs": float64(5), "conflicts": "proceed", "refresh": true},
			handle: func(t *testing.T, w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/logs-2020/_delete_by_query" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				elasticsearchAssertQuery(t, r, map[string]string{
					"conflicts": "proceed", "max_docs": "5", "refresh": "true", "wait_for_completion": "true",
				})
				got := elasticsearchDecode(t, elasticsearchReadBody(t, r))
				want := map[string]any{"query": map[string]any{"bool": map[string]any{
					"must": []any{map[string]any{"query_string": map[string]any{"query": "error"}}},
				}}}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("body = %#v, want %#v", got, want)
				}
				elasticsearchWriteJSON(w, `{"took":4,"timed_out":false,"total":2,"deleted":2,"batches":1,"version_conflicts":0,"failures":[]}`)
			},
			want: map[string]any{
				"indexName": "logs-2020", "took": 4, "timedOut": false, "total": 2, "deleted": 2,
				"batches": 1, "versionConflicts": 0, "failures": []any{},
			},
		},
		{
			name:   "reindex",
			action: "elasticsearch.reindex",
			input: map[string]any{
				"sourceIndex": "src", "destIndex": "dst", "maxDocs": float64(10), "opType": "create",
				"conflicts": "proceed", "requestsPerSecond": float64(5),
				"termFilters": []any{map[string]any{"field": "env", "value": "prod"}},
			},
			handle: func(t *testing.T, w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/_reindex" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				elasticsearchAssertQuery(t, r, map[string]string{"wait_for_completion": "false", "requests_per_second": "5"})
				got := elasticsearchDecode(t, elasticsearchReadBody(t, r))
				want := map[string]any{
					"source": map[string]any{"index": "src", "query": map[string]any{"bool": map[string]any{
						"filter": []any{map[string]any{"term": map[string]any{"env": "prod"}}},
					}}},
					"dest":      map[string]any{"index": "dst", "op_type": "create"},
					"conflicts": "proceed",
					"max_docs":  float64(10),
				}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("body = %#v, want %#v", got, want)
				}
				elasticsearchWriteJSON(w, `{"task":"node:1"}`)
			},
			want: map[string]any{"taskId": "node:1", "sourceIndex": "src", "destIndex": "dst"},
		},
		{
			name:   "get_task",
			action: "elasticsearch.get_task",
			input:  map[string]any{"taskId": "node:1"},
			handle: func(t *testing.T, w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.EscapedPath() != "/_tasks/node%3A1" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				elasticsearchWriteJSON(w, `{"completed":true,"task":{"node":"n","id":1,"action":"indices:data/write/reindex","description":"reindex","start_time_in_millis":100,"running_time_in_nanos":2500000,"status":{"total":10,"created":8,"updated":1,"deleted":0,"batches":2,"version_conflicts":0,"noops":0}},"response":{"total":10,"created":8,"updated":1,"deleted":0,"batches":2,"version_conflicts":0,"noops":0,"failures":[]}}`)
			},
			want: map[string]any{
				"taskId": "node:1", "state": "completed", "completed": true,
				"action": "indices:data/write/reindex", "description": "reindex",
				"startTimeMs": 100, "runningTimeMs": 2,
				"progress": map[string]any{
					"total": 10, "created": 8, "updated": 1, "deleted": 0,
					"batches": 2, "versionConflicts": 0, "noops": 0,
				},
				"failures": []any{},
			},
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				if got := r.Header.Get("authorization"); got != "ApiKey test-key" {
					t.Errorf("authorization = %q", got)
				}
				if got := r.Header.Get("accept"); got != "application/json" {
					t.Errorf("accept = %q", got)
				}
				testCase.handle(t, w, r)
			})
			executor := &elasticsearchExecutor{client: server.Client(), AllowPrivateNetwork: true}
			credential := testCase.credential
			if credential == "" {
				credential = elasticsearchTestCredential(server.URL, `,"apiKey":"test-key"`)
			}
			output, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    testCase.action,
				Input:       testCase.input,
				Credentials: credential,
			})
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if !reflect.DeepEqual(output, testCase.want) {
				t.Fatalf("output = %#v, want %#v", output, testCase.want)
			}
		})
	}
}

func TestElasticsearchErrorMapping(t *testing.T) {
	t.Run("rate limited", func(t *testing.T) {
		server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			elasticsearchWriteJSON(w, `{"error":{"type":"rate_limit","reason":"too many requests"}}`)
		})
		executor := &elasticsearchExecutor{client: server.Client(), AllowPrivateNetwork: true}
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "elasticsearch.ping_cluster", Input: map[string]any{},
			Credentials: elasticsearchTestCredential(server.URL, `,"apiKey":"k"`),
		})
		providertest.AssertRuntimeCode(t, err, "rate_limited")
	})

	t.Run("bad request", func(t *testing.T) {
		server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			elasticsearchWriteJSON(w, `{"error":{"type":"illegal_argument_exception","reason":"bad query"}}`)
		})
		executor := &elasticsearchExecutor{client: server.Client(), AllowPrivateNetwork: true}
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "elasticsearch.query_index", Input: map[string]any{"indexName": "books"},
			Credentials: elasticsearchTestCredential(server.URL, `,"apiKey":"k"`),
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	})

	t.Run("unauthorized action", func(t *testing.T) {
		server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			elasticsearchWriteJSON(w, `{"error":"unauthorized"}`)
		})
		executor := &elasticsearchExecutor{client: server.Client(), AllowPrivateNetwork: true}
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "elasticsearch.ping_cluster", Input: map[string]any{},
			Credentials: elasticsearchTestCredential(server.URL, `,"apiKey":"k"`),
		})
		providertest.AssertRuntimeCode(t, err, "provider_error")
	})

	t.Run("forbidden action", func(t *testing.T) {
		server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			elasticsearchWriteJSON(w, `{"error":"forbidden"}`)
		})
		executor := &elasticsearchExecutor{client: server.Client(), AllowPrivateNetwork: true}
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "elasticsearch.ping_cluster", Input: map[string]any{},
			Credentials: elasticsearchTestCredential(server.URL, `,"apiKey":"k"`),
		})
		providertest.AssertRuntimeCode(t, err, "provider_error")
	})

	t.Run("rejected identity", func(t *testing.T) {
		server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			elasticsearchWriteJSON(w, `{"error":"unauthorized"}`)
		})
		executor := &elasticsearchExecutor{client: server.Client(), AllowPrivateNetwork: true}
		_, err := executor.QueryIdentity(context.Background(), elasticsearchTestCredential(server.URL, `,"apiKey":"k"`))
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	})
}

func TestElasticsearchValidation(t *testing.T) {
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		elasticsearchWriteJSON(w, `{"acknowledged":true}`)
	})
	executor := &elasticsearchExecutor{client: server.Client(), AllowPrivateNetwork: true}
	credential := elasticsearchTestCredential(server.URL, `,"apiKey":"k"`)

	cases := []struct {
		name   string
		action string
		input  map[string]any
		code   string
	}{
		{"delete_by_query match_all", "elasticsearch.delete_by_query", map[string]any{"indexName": "logs", "maxDocs": float64(1)}, "invalid_input"},
		{"delete_by_query wildcard", "elasticsearch.delete_by_query", map[string]any{"indexName": "logs-*", "maxDocs": float64(1), "query": "x"}, "invalid_input"},
		{"delete_index expectedCount", "elasticsearch.delete_index", map[string]any{"indices": []any{"a"}, "expectedCount": float64(2)}, "invalid_input"},
		{"delete_index wildcard", "elasticsearch.delete_index", map[string]any{"indices": []any{"a*"}, "expectedCount": float64(1)}, "invalid_input"},
		{"bulk missing document", "elasticsearch.bulk_index_documents", map[string]any{"operations": []any{map[string]any{"action": "index", "indexName": "books"}}}, "invalid_input"},
		{"bulk delete without id", "elasticsearch.bulk_index_documents", map[string]any{"operations": []any{map[string]any{"action": "delete", "indexName": "books"}}}, "invalid_input"},
		{"range without bounds", "elasticsearch.count_documents", map[string]any{"indexName": "books", "rangeFilters": []any{map[string]any{"field": "year"}}}, "invalid_input"},
		{"aggregation interval", "elasticsearch.query_index", map[string]any{"indexName": "books", "aggregations": []any{map[string]any{"name": "d", "type": "date_histogram", "field": "ts"}}}, "invalid_input"},
		{"indexName required", "elasticsearch.query_index", map[string]any{}, "invalid_input"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: testCase.action, Input: testCase.input, Credentials: credential,
			})
			providertest.AssertRuntimeCode(t, err, testCase.code)
		})
	}
}

func TestElasticsearchCredential(t *testing.T) {
	executor := &elasticsearchExecutor{client: http.DefaultClient}
	cases := []struct {
		name        string
		credentials string
		wantBaseURL string
		wantAuth    string
		wantCode    string
	}{
		{"normalizes url", `{"baseUrl":"https://93.184.216.34:9200/prefix/?a=1#f","apiKey":" k "}`, "https://93.184.216.34:9200/prefix", "ApiKey k", ""},
		{"root url", `{"baseUrl":"https://93.184.216.34:9200","apiKey":"k"}`, "https://93.184.216.34:9200", "ApiKey k", ""},
		{"basic auth", `{"baseUrl":"https://93.184.216.34","username":"user","password":"pass"}`, "https://93.184.216.34", "Basic dXNlcjpwYXNz", ""},
		{"missing baseUrl", `{"apiKey":"k"}`, "", "", "connection_credential_invalid"},
		{"http blocked", `{"baseUrl":"http://es.example.com","apiKey":"k"}`, "", "", "connection_credential_invalid"},
		{"private address blocked", `{"baseUrl":"https://127.0.0.1:9200","apiKey":"k"}`, "", "", "connection_credential_invalid"},
		{"loopback hostname blocked", `{"baseUrl":"https://localhost:9200","apiKey":"k"}`, "", "", "connection_credential_invalid"},
		{"embedded credentials", `{"baseUrl":"https://user:pass@es.example.com","apiKey":"k"}`, "", "", "connection_credential_invalid"},
		{"missing auth", `{"baseUrl":"https://93.184.216.34"}`, "", "", "connection_credential_invalid"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			credential, err := executor.readCredential(testCase.credentials)
			if testCase.wantCode != "" {
				providertest.AssertRuntimeCode(t, err, testCase.wantCode)
				return
			}
			if err != nil {
				t.Fatalf("read credential: %v", err)
			}
			if credential.baseURL != testCase.wantBaseURL || credential.authorization != testCase.wantAuth {
				t.Fatalf("credential = %#v", credential)
			}
		})
	}

	t.Run("private network allowed", func(t *testing.T) {
		permissive := &elasticsearchExecutor{client: http.DefaultClient, AllowPrivateNetwork: true}
		credential, err := permissive.readCredential(`{"baseUrl":"http://127.0.0.1:9200/","apiKey":"k"}`)
		if err != nil || credential.baseURL != "http://127.0.0.1:9200" {
			t.Fatalf("credential = %#v, %v", credential, err)
		}
	})
}

func TestElasticsearchQueryIdentity(t *testing.T) {
	t.Run("api key", func(t *testing.T) {
		server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != "/_security/_authenticate" {
				t.Errorf("request = %s %s", r.Method, r.URL.Path)
			}
			elasticsearchAssertAuth(t, r, "ApiKey k")
			elasticsearchWriteJSON(w, `{"username":"elastic","full_name":"Elastic User","api_key":{"id":"kid","name":"my-key"}}`)
		})
		executor := &elasticsearchExecutor{client: server.Client(), AllowPrivateNetwork: true}
		identity, err := executor.QueryIdentity(context.Background(), elasticsearchTestCredential(server.URL, `,"apiKey":"k"`))
		if err != nil {
			t.Fatalf("identity: %v", err)
		}
		want := "elasticsearch:" + strings.TrimPrefix(server.URL, "http://") + ":kid"
		if identity != want {
			t.Fatalf("identity = %q, want %q", identity, want)
		}
	})

	t.Run("basic auth", func(t *testing.T) {
		server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			elasticsearchAssertAuth(t, r, "Basic dXNlcjpwYXNz")
			elasticsearchWriteJSON(w, `{"username":"authenticated"}`)
		})
		executor := &elasticsearchExecutor{client: server.Client(), AllowPrivateNetwork: true}
		identity, err := executor.QueryIdentity(context.Background(), elasticsearchTestCredential(server.URL+"/proxy", `,"username":"user","password":"pass"`))
		if err != nil {
			t.Fatalf("identity: %v", err)
		}
		want := "elasticsearch:" + strings.TrimPrefix(server.URL, "http://") + "/proxy:authenticated"
		if identity != want {
			t.Fatalf("identity = %q, want %q", identity, want)
		}
	})
}

func TestElasticsearchMissingTask(t *testing.T) {
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		elasticsearchWriteJSON(w, `{"error":{"type":"resource_not_found_exception","reason":"task not found"}}`)
	})
	executor := &elasticsearchExecutor{client: server.Client(), AllowPrivateNetwork: true}
	output, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "elasticsearch.get_task", Input: map[string]any{"taskId": "node:9"},
		Credentials: elasticsearchTestCredential(server.URL, `,"apiKey":"k"`),
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result := output.(map[string]any)
	if result["state"] != "failed" || result["completed"] != true {
		t.Fatalf("output = %#v", result)
	}
	failures := result["failures"].([]any)
	if len(failures) != 1 || !strings.Contains(failures[0].(string), "node:9") {
		t.Fatalf("failures = %#v", failures)
	}
}

func TestElasticsearchReindexWithoutTask(t *testing.T) {
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		elasticsearchWriteJSON(w, `{"acknowledged":true}`)
	})
	executor := &elasticsearchExecutor{client: server.Client(), AllowPrivateNetwork: true}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "elasticsearch.reindex", Input: map[string]any{"sourceIndex": "a", "destIndex": "b"},
		Credentials: elasticsearchTestCredential(server.URL, `,"apiKey":"k"`),
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestElasticsearchUnknownAction(t *testing.T) {
	executor := &elasticsearchExecutor{client: http.DefaultClient, AllowPrivateNetwork: true}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "elasticsearch.nope", Input: map[string]any{},
		Credentials: `{"baseUrl":"http://127.0.0.1:9200","apiKey":"k"}`,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestElasticsearchEscapeSegment(t *testing.T) {
	cases := map[string]string{
		"logs-*":    "logs-*",
		"a b":       "a%20b",
		"a/b":       "a%2Fb",
		"a:b":       "a%3Ab",
		"a@b":       "a%40b",
		"a,b":       "a%2Cb",
		"a'b(c)":    "a'b(c)",
		"caf\u00e9": "caf%C3%A9",
	}
	for input, want := range cases {
		if got := elasticsearchEscapeSegment(input); got != want {
			t.Errorf("escape(%q) = %q, want %q", input, got, want)
		}
	}
}
