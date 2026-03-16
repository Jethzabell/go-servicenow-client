package servicenow

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"go.uber.org/zap"
)

// Config holds ServiceNow connection parameters.
type Config struct {
	// BaseURL is the ServiceNow instance URL (e.g. "https://your-instance.service-now.com").
	BaseURL string

	// Username for basic authentication.
	Username string

	// Password for basic authentication.
	Password string

	// MaxRetries is the number of retry attempts for failed requests.
	// Defaults to 3 when zero.
	MaxRetries int

	// RetryDelay is the base delay between retries (multiplied by the attempt number).
	// Defaults to 1s when zero.
	RetryDelay time.Duration

	// Timeout is the HTTP client timeout per request.
	// Defaults to 60s when zero.
	Timeout time.Duration
}

func (c Config) withDefaults() Config {
	if c.MaxRetries <= 0 {
		c.MaxRetries = 3
	}
	if c.RetryDelay <= 0 {
		c.RetryDelay = time.Second
	}
	if c.Timeout <= 0 {
		c.Timeout = 60 * time.Second
	}
	return c
}

// Client is a ServiceNow Table API client.
type Client struct {
	config     Config
	httpClient *http.Client
	logger     *zap.Logger
}

// NewClient creates a new ServiceNow API client.
// A nil logger is replaced with a no-op logger.
func NewClient(cfg Config, logger *zap.Logger) *Client {
	cfg = cfg.withDefaults()
	if logger == nil {
		logger = zap.NewNop()
	}
	return &Client{
		config: cfg,
		logger: logger,
		httpClient: &http.Client{
			Timeout: cfg.Timeout,
		},
	}
}

// tableResponse wraps the ServiceNow Table API JSON envelope.
type tableResponse struct {
	Result json.RawMessage `json:"result"`
}

// FetchRecords fetches raw JSON records from a ServiceNow table.
// The returned slice contains one json.RawMessage per record, which
// callers can unmarshal into their own types.
func (c *Client) FetchRecords(ctx context.Context, opts QueryOptions) ([]json.RawMessage, error) {
	fullURL := opts.buildURL(c.config.BaseURL)

	c.logger.Info("Fetching records",
		zap.String("table", opts.Table),
		zap.Int("offset", opts.Offset),
		zap.Int("limit", opts.Limit))

	reqCtx, cancel := context.WithTimeout(ctx, c.config.Timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, fullURL, nil)
	if err != nil {
		return nil, fmt.Errorf("creating request: %w", err)
	}
	req.SetBasicAuth(c.config.Username, c.config.Password)
	req.Header.Set("Accept", "application/json")

	var body []byte
	for attempt := 1; attempt <= c.config.MaxRetries; attempt++ {
		body, err = c.doRequest(req)
		if err == nil {
			break
		}
		if attempt == c.config.MaxRetries {
			return nil, fmt.Errorf("request failed after %d retries: %w", c.config.MaxRetries, err)
		}
		c.logger.Warn("Request attempt failed, retrying",
			zap.Int("attempt", attempt),
			zap.Error(err))
		time.Sleep(time.Duration(attempt) * c.config.RetryDelay)
	}

	var resp tableResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		c.logger.Error("JSON decode failed",
			zap.Error(err),
			zap.String("response_body", truncate(string(body), 500)))
		return nil, fmt.Errorf("JSON decode failed: %w", err)
	}

	var records []json.RawMessage
	if err := json.Unmarshal(resp.Result, &records); err != nil {
		return nil, fmt.Errorf("unmarshaling result array: %w", err)
	}

	c.logger.Info("Received records",
		zap.String("table", opts.Table),
		zap.Int("count", len(records)),
		zap.Int("offset", opts.Offset))

	return records, nil
}

// FetchTyped fetches records from a ServiceNow table and unmarshals them
// into a slice of the provided type T.
func FetchTyped[T any](ctx context.Context, c *Client, opts QueryOptions) ([]T, error) {
	raw, err := c.FetchRecords(ctx, opts)
	if err != nil {
		return nil, err
	}

	results := make([]T, 0, len(raw))
	for _, r := range raw {
		var v T
		if err := json.Unmarshal(r, &v); err != nil {
			c.logger.Warn("Skipping record with unmarshal error", zap.Error(err))
			continue
		}
		results = append(results, v)
	}
	return results, nil
}

// FetchAll fetches all records from a table by paginating through the API.
// It repeatedly calls FetchTyped with the given batch size until fewer
// records than the batch size are returned.
func FetchAll[T any](ctx context.Context, c *Client, opts QueryOptions, batchSize int) ([]T, error) {
	if batchSize <= 0 {
		batchSize = 1000
	}
	opts.Limit = batchSize

	var all []T
	for {
		batch, err := FetchTyped[T](ctx, c, opts)
		if err != nil {
			return all, err
		}
		all = append(all, batch...)
		if len(batch) < batchSize {
			break
		}
		opts.Offset += batchSize
	}
	return all, nil
}

// doRequest performs an HTTP request and returns the response body.
func (c *Client) doRequest(req *http.Request) ([]byte, error) {
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading response body: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, &APIError{
			StatusCode: resp.StatusCode,
			Body:       string(body),
		}
	}

	return body, nil
}

// APIError represents a non-200 response from the ServiceNow API.
type APIError struct {
	StatusCode int
	Body       string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("ServiceNow API error %d: %s", e.StatusCode, truncate(e.Body, 200))
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}
