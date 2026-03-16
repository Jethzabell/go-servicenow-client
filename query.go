package servicenow

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// QueryOptions configures a ServiceNow Table API request.
type QueryOptions struct {
	// Table is the ServiceNow table name (e.g. "incident", "u_budget_request").
	Table string

	// Fields restricts which fields are returned (sysparm_fields).
	// An empty slice returns all fields.
	Fields []string

	// Limit is the maximum number of records per request (sysparm_limit).
	// Zero uses the ServiceNow default (typically 10,000).
	Limit int

	// Offset is the starting record index for pagination (sysparm_offset).
	Offset int

	// Query is the encoded query string (sysparm_query).
	// Example: "active=true^priority=1"
	Query string

	// Params holds arbitrary extra query parameters that are
	// passed through to the API (e.g. sysparm_display_value).
	Params map[string]string
}

// buildURL constructs the full API URL from the client base URL and the query options.
func (o QueryOptions) buildURL(baseURL string) string {
	qv := url.Values{}

	if o.Limit > 0 {
		qv.Set("sysparm_limit", strconv.Itoa(o.Limit))
	}
	if o.Offset > 0 {
		qv.Set("sysparm_offset", strconv.Itoa(o.Offset))
	}
	if len(o.Fields) > 0 {
		qv.Set("sysparm_fields", strings.Join(o.Fields, ","))
	}
	if o.Query != "" {
		qv.Set("sysparm_query", o.Query)
	}
	for k, v := range o.Params {
		qv.Set(k, v)
	}

	return fmt.Sprintf("%s/api/now/table/%s?%s", baseURL, o.Table, qv.Encode())
}
