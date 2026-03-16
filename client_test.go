package servicenow

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go.uber.org/zap"
)

func testLogger(t *testing.T) *zap.Logger {
	t.Helper()
	logger, err := zap.NewDevelopment()
	if err != nil {
		t.Fatalf("creating test logger: %v", err)
	}
	return logger
}

// --- Reference tests ---

func TestReference_UnmarshalJSON_String(t *testing.T) {
	data := []byte(`"some-value"`)
	var ref Reference
	if err := json.Unmarshal(data, &ref); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ref.Value != "some-value" {
		t.Errorf("Value = %q, want %q", ref.Value, "some-value")
	}
	if ref.DisplayValue != "some-value" {
		t.Errorf("DisplayValue = %q, want %q", ref.DisplayValue, "some-value")
	}
}

func TestReference_UnmarshalJSON_Object(t *testing.T) {
	data := []byte(`{"display_value":"Display","value":"abc123"}`)
	var ref Reference
	if err := json.Unmarshal(data, &ref); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ref.Value != "abc123" {
		t.Errorf("Value = %q, want %q", ref.Value, "abc123")
	}
	if ref.DisplayValue != "Display" {
		t.Errorf("DisplayValue = %q, want %q", ref.DisplayValue, "Display")
	}
}

func TestReference_String(t *testing.T) {
	tests := []struct {
		name string
		ref  Reference
		want string
	}{
		{"display value preferred", Reference{DisplayValue: "Display", Value: "raw"}, "Display"},
		{"falls back to value", Reference{Value: "raw"}, "raw"},
		{"empty", Reference{}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.ref.String(); got != tt.want {
				t.Errorf("String() = %q, want %q", got, tt.want)
			}
		})
	}
}

// --- Helper tests ---

func TestStringPtr(t *testing.T) {
	if got := StringPtr(""); got != nil {
		t.Error("StringPtr(\"\") should be nil")
	}
	if got := StringPtr("hello"); got == nil || *got != "hello" {
		t.Error("StringPtr(\"hello\") should point to \"hello\"")
	}
}

func TestTimePtr(t *testing.T) {
	if got := TimePtr(""); got != nil {
		t.Error("TimePtr(\"\") should be nil")
	}
	if got := TimePtr("not-a-date"); got != nil {
		t.Error("TimePtr(\"not-a-date\") should be nil")
	}
	got := TimePtr("2025-03-15 10:30:00")
	if got == nil {
		t.Fatal("TimePtr should parse valid datetime")
	}
	if got.Year() != 2025 || got.Month() != time.March || got.Day() != 15 {
		t.Errorf("parsed time = %v, want 2025-03-15", got)
	}
}

// --- QueryOptions tests ---

func TestQueryOptions_BuildURL(t *testing.T) {
	opts := QueryOptions{
		Table:  "incident",
		Fields: []string{"sys_id", "number"},
		Limit:  50,
		Offset: 100,
		Query:  "active=true",
	}
	u := opts.buildURL("https://example.service-now.com")
	if u == "" {
		t.Fatal("URL should not be empty")
	}
	for _, want := range []string{
		"https://example.service-now.com/api/now/table/incident",
		"sysparm_limit=50",
		"sysparm_offset=100",
		"sysparm_fields=sys_id%2Cnumber",
		"sysparm_query=active%3Dtrue",
	} {
		if !contains(u, want) {
			t.Errorf("URL %q missing expected substring %q", u, want)
		}
	}
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && searchSubstring(s, substr)
}

func searchSubstring(s, sub string) bool {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// --- Client tests ---

func TestFetchRecords_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/now/table/incident" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		user, pass, ok := r.BasicAuth()
		if !ok || user != "admin" || pass != "secret" {
			t.Error("missing or incorrect basic auth")
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"result": []map[string]interface{}{
				{"sys_id": "abc123", "number": "INC001"},
				{"sys_id": "def456", "number": "INC002"},
			},
		})
	}))
	defer server.Close()

	client := NewClient(Config{
		BaseURL:  server.URL,
		Username: "admin",
		Password: "secret",
	}, testLogger(t))

	records, err := client.FetchRecords(context.Background(), QueryOptions{
		Table: "incident",
		Limit: 10,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(records) != 2 {
		t.Fatalf("expected 2 records, got %d", len(records))
	}
}

func TestFetchRecords_APIError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"message":"Access denied"}}`))
	}))
	defer server.Close()

	client := NewClient(Config{
		BaseURL:    server.URL,
		Username:   "admin",
		Password:   "wrong",
		MaxRetries: 1,
	}, testLogger(t))

	_, err := client.FetchRecords(context.Background(), QueryOptions{Table: "incident"})
	if err == nil {
		t.Fatal("expected error for 403 response")
	}

	apiErr, ok := err.(*APIError)
	if !ok {
		// Might be wrapped in retry error
		t.Logf("error type: %T, message: %v", err, err)
	} else if apiErr.StatusCode != http.StatusForbidden {
		t.Errorf("expected status 403, got %d", apiErr.StatusCode)
	}
}

func TestFetchRecords_Retry(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		attempts++
		if attempts < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("retry later"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"result": []map[string]interface{}{
				{"sys_id": "abc"},
			},
		})
	}))
	defer server.Close()

	client := NewClient(Config{
		BaseURL:    server.URL,
		Username:   "admin",
		Password:   "secret",
		MaxRetries: 3,
		RetryDelay: 10 * time.Millisecond,
	}, testLogger(t))

	records, err := client.FetchRecords(context.Background(), QueryOptions{Table: "incident"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("expected 1 record, got %d", len(records))
	}
	if attempts != 3 {
		t.Errorf("expected 3 attempts, got %d", attempts)
	}
}

// --- FetchTyped tests ---

type testRecord struct {
	SysID  string `json:"sys_id"`
	Number string `json:"number"`
	State  string `json:"state"`
}

func TestFetchTyped(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"result": []map[string]interface{}{
				{"sys_id": "a1", "number": "INC001", "state": "open"},
				{"sys_id": "b2", "number": "INC002", "state": "closed"},
			},
		})
	}))
	defer server.Close()

	client := NewClient(Config{
		BaseURL:  server.URL,
		Username: "admin",
		Password: "secret",
	}, testLogger(t))

	records, err := FetchTyped[testRecord](context.Background(), client, QueryOptions{
		Table: "incident",
		Limit: 10,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(records) != 2 {
		t.Fatalf("expected 2 records, got %d", len(records))
	}
	if records[0].SysID != "a1" || records[0].Number != "INC001" {
		t.Errorf("unexpected first record: %+v", records[0])
	}
	if records[1].State != "closed" {
		t.Errorf("unexpected second record state: %s", records[1].State)
	}
}

// --- FetchAll tests ---

func TestFetchAll_Pagination(t *testing.T) {
	call := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call++
		w.Header().Set("Content-Type", "application/json")
		switch call {
		case 1:
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"result": []map[string]interface{}{
					{"sys_id": "a1", "number": "INC001", "state": "open"},
					{"sys_id": "a2", "number": "INC002", "state": "open"},
				},
			})
		case 2:
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"result": []map[string]interface{}{
					{"sys_id": "b1", "number": "INC003", "state": "closed"},
				},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"result": []interface{}{}})
		}
	}))
	defer server.Close()

	client := NewClient(Config{
		BaseURL:  server.URL,
		Username: "admin",
		Password: "secret",
	}, testLogger(t))

	records, err := FetchAll[testRecord](context.Background(), client, QueryOptions{
		Table: "incident",
	}, 2)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(records) != 3 {
		t.Fatalf("expected 3 records across 2 pages, got %d", len(records))
	}
}

// --- Config defaults tests ---

func TestConfigDefaults(t *testing.T) {
	cfg := Config{}.withDefaults()
	if cfg.MaxRetries != 3 {
		t.Errorf("default MaxRetries = %d, want 3", cfg.MaxRetries)
	}
	if cfg.RetryDelay != time.Second {
		t.Errorf("default RetryDelay = %v, want 1s", cfg.RetryDelay)
	}
	if cfg.Timeout != 60*time.Second {
		t.Errorf("default Timeout = %v, want 60s", cfg.Timeout)
	}
}

func TestNewClient_NilLogger(t *testing.T) {
	client := NewClient(Config{BaseURL: "https://example.com"}, nil)
	if client.logger == nil {
		t.Error("nil logger should be replaced with nop logger")
	}
}

// --- APIError tests ---

func TestAPIError_Error(t *testing.T) {
	err := &APIError{StatusCode: 404, Body: "Not Found"}
	got := err.Error()
	if got == "" {
		t.Error("Error() should not be empty")
	}
}

func TestAPIError_LongBody(t *testing.T) {
	longBody := string(make([]byte, 500))
	err := &APIError{StatusCode: 500, Body: longBody}
	got := err.Error()
	if len(got) > 300 {
		t.Error("Error() should truncate long bodies")
	}
}

// --- truncate tests ---

func TestTruncate(t *testing.T) {
	if got := truncate("short", 100); got != "short" {
		t.Errorf("truncate short string = %q, want %q", got, "short")
	}
	if got := truncate("hello world", 5); got != "hello..." {
		t.Errorf("truncate long string = %q, want %q", got, "hello...")
	}
}

// --- QueryOptions extra params ---

func TestQueryOptions_ExtraParams(t *testing.T) {
	opts := QueryOptions{
		Table:  "incident",
		Params: map[string]string{"sysparm_display_value": "true"},
	}
	u := opts.buildURL("https://example.com")
	if !contains(u, "sysparm_display_value=true") {
		t.Errorf("URL %q missing extra param", u)
	}
}

func TestQueryOptions_NoOptionalFields(t *testing.T) {
	opts := QueryOptions{Table: "incident"}
	u := opts.buildURL("https://example.com")
	if u == "" {
		t.Fatal("URL should not be empty")
	}
	if contains(u, "sysparm_limit") {
		t.Error("URL should not contain sysparm_limit when Limit is 0")
	}
	if contains(u, "sysparm_offset") {
		t.Error("URL should not contain sysparm_offset when Offset is 0")
	}
}

// --- Reference edge cases ---

func TestReference_UnmarshalJSON_Invalid(t *testing.T) {
	var ref Reference
	err := json.Unmarshal([]byte(`12345`), &ref)
	if err == nil {
		t.Error("expected error for non-string non-object JSON")
	}
}

// --- FetchRecords error paths ---

func TestFetchRecords_InvalidJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`not json`))
	}))
	defer server.Close()

	client := NewClient(Config{
		BaseURL:    server.URL,
		Username:   "admin",
		Password:   "secret",
		MaxRetries: 1,
	}, testLogger(t))

	_, err := client.FetchRecords(context.Background(), QueryOptions{Table: "incident"})
	if err == nil {
		t.Fatal("expected error for invalid JSON response")
	}
}

func TestFetchRecords_InvalidResultArray(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result": "not-an-array"}`))
	}))
	defer server.Close()

	client := NewClient(Config{
		BaseURL:    server.URL,
		Username:   "admin",
		Password:   "secret",
		MaxRetries: 1,
	}, testLogger(t))

	_, err := client.FetchRecords(context.Background(), QueryOptions{Table: "incident"})
	if err == nil {
		t.Fatal("expected error when result is not an array")
	}
}

// --- FetchTyped unmarshal skip ---

type strictRecord struct {
	SysID int `json:"sys_id"` // int forces unmarshal error on string values
}

func TestFetchTyped_SkipsBadRecords(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result": [{"sys_id": "not-a-number"}, {"sys_id": 42}]}`))
	}))
	defer server.Close()

	client := NewClient(Config{
		BaseURL:    server.URL,
		Username:   "admin",
		Password:   "secret",
		MaxRetries: 1,
	}, testLogger(t))

	records, err := FetchTyped[strictRecord](context.Background(), client, QueryOptions{Table: "incident"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("expected 1 valid record (skipping bad one), got %d", len(records))
	}
	if records[0].SysID != 42 {
		t.Errorf("expected SysID=42, got %d", records[0].SysID)
	}
}

// --- FetchAll error mid-pagination ---

func TestFetchAll_ErrorMidPagination(t *testing.T) {
	call := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		call++
		if call == 1 {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"result": []map[string]interface{}{
					{"sys_id": "a1", "number": "INC001", "state": "open"},
					{"sys_id": "a2", "number": "INC002", "state": "open"},
				},
			})
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("server error"))
	}))
	defer server.Close()

	client := NewClient(Config{
		BaseURL:    server.URL,
		Username:   "admin",
		Password:   "secret",
		MaxRetries: 1,
	}, testLogger(t))

	records, err := FetchAll[testRecord](context.Background(), client, QueryOptions{
		Table: "incident",
	}, 2)
	if err == nil {
		t.Fatal("expected error on second page")
	}
	if len(records) != 2 {
		t.Errorf("expected 2 records from first page, got %d", len(records))
	}
}

func TestFetchAll_DefaultBatchSize(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"result": []map[string]interface{}{},
		})
	}))
	defer server.Close()

	client := NewClient(Config{
		BaseURL:  server.URL,
		Username: "admin",
		Password: "secret",
	}, testLogger(t))

	records, err := FetchAll[testRecord](context.Background(), client, QueryOptions{Table: "incident"}, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(records) != 0 {
		t.Errorf("expected 0 records, got %d", len(records))
	}
}

// --- doRequest error paths ---

func TestFetchRecords_ConnectionRefused(t *testing.T) {
	client := NewClient(Config{
		BaseURL:    "http://127.0.0.1:1", // nothing listening
		Username:   "admin",
		Password:   "secret",
		MaxRetries: 1,
		RetryDelay: time.Millisecond,
		Timeout:    500 * time.Millisecond,
	}, testLogger(t))

	_, err := client.FetchRecords(context.Background(), QueryOptions{Table: "incident"})
	if err == nil {
		t.Fatal("expected error when server is unreachable")
	}
}

func TestFetchRecords_BrokenResponseBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "9999") // claim large body
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{`)) // write partial then close
	}))
	defer server.Close()

	client := NewClient(Config{
		BaseURL:    server.URL,
		Username:   "admin",
		Password:   "secret",
		MaxRetries: 1,
	}, testLogger(t))

	_, err := client.FetchRecords(context.Background(), QueryOptions{Table: "incident"})
	if err == nil {
		t.Fatal("expected error for broken/partial response body")
	}
}

// --- FetchRecords malformed URL ---

func TestFetchRecords_MalformedURL(t *testing.T) {
	client := NewClient(Config{
		BaseURL:  "://bad-url",
		Username: "admin",
		Password: "secret",
	}, testLogger(t))

	_, err := client.FetchRecords(context.Background(), QueryOptions{Table: "incident"})
	if err == nil {
		t.Fatal("expected error for malformed base URL")
	}
}

// --- FetchRecords retry exhaustion path ---

func TestFetchRecords_AllRetriesFail(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("bad gateway"))
	}))
	defer server.Close()

	client := NewClient(Config{
		BaseURL:    server.URL,
		Username:   "admin",
		Password:   "secret",
		MaxRetries: 2,
		RetryDelay: time.Millisecond,
	}, testLogger(t))

	_, err := client.FetchRecords(context.Background(), QueryOptions{Table: "incident"})
	if err == nil {
		t.Fatal("expected error after all retries fail")
	}
}
