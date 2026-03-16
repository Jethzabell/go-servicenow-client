# go-servicenow-client

A reusable Go client library for the ServiceNow Table API. Extracted from [go-capex-asset-manager](https://gitlab.cee.redhat.com/pwo/go-capex-asset-manager) to be used as a standalone dependency.

## Features

- Generic HTTP client for any ServiceNow table
- Automatic retry with configurable back-off
- Type-safe record fetching via Go generics (`FetchTyped`)
- Built-in pagination support (`FetchAll`)
- `Reference` type that handles ServiceNow's polymorphic reference fields (string or `{display_value, value}` object)
- Helper functions for ServiceNow datetime and nullable string patterns

## Installation

```bash
go get github.com/Jethzabell/go-servicenow-client
```

## Quick Start

```go
package main

import (
    "context"
    "fmt"
    "log"

    servicenow "github.com/Jethzabell/go-servicenow-client"
    "go.uber.org/zap"
)

// Define a struct matching your ServiceNow table fields.
type Incident struct {
    SysID            string               `json:"sys_id"`
    Number           string               `json:"number"`
    ShortDescription string               `json:"short_description"`
    State            string               `json:"state"`
    AssignedTo       servicenow.Reference `json:"assigned_to"`
}

func main() {
    logger, _ := zap.NewProduction()

    client := servicenow.NewClient(servicenow.Config{
        BaseURL:    "https://your-instance.service-now.com",
        Username:   "api-user",
        Password:   "api-password",
        MaxRetries: 3,
    }, logger)

    // Fetch a single page of typed records.
    incidents, err := servicenow.FetchTyped[Incident](
        context.Background(),
        client,
        servicenow.QueryOptions{
            Table:  "incident",
            Fields: []string{"sys_id", "number", "short_description", "state", "assigned_to"},
            Limit:  50,
            Query:  "active=true",
        },
    )
    if err != nil {
        log.Fatal(err)
    }

    for _, inc := range incidents {
        fmt.Printf("%s  %s  (assigned: %s)\n", inc.Number, inc.ShortDescription, inc.AssignedTo)
    }
}
```

## Pagination

`FetchAll` handles automatic pagination by repeatedly calling the API with increasing offsets:

```go
allIncidents, err := servicenow.FetchAll[Incident](
    ctx,
    client,
    servicenow.QueryOptions{
        Table:  "incident",
        Fields: []string{"sys_id", "number", "state"},
        Query:  "active=true",
    },
    1000, // batch size
)
```

## Raw JSON Access

If you prefer to work with raw JSON, use `FetchRecords` directly:

```go
records, err := client.FetchRecords(ctx, servicenow.QueryOptions{
    Table: "incident",
    Limit: 10,
})
// records is []json.RawMessage
```

## ServiceNow Reference Fields

ServiceNow reference fields can be either a plain string or an object. The `Reference` type handles both:

```go
type MyRecord struct {
    AssignedTo servicenow.Reference `json:"assigned_to"`
}

// Works with: "assigned_to": "John Doe"
// And also:   "assigned_to": {"display_value": "John Doe", "value": "abc123"}
fmt.Println(record.AssignedTo.String()) // "John Doe"
```

## Configuration

| Field        | Description                         | Default |
|-------------|-------------------------------------|---------|
| `BaseURL`   | ServiceNow instance URL             | *required* |
| `Username`  | Basic auth username                 | *required* |
| `Password`  | Basic auth password                 | *required* |
| `MaxRetries`| Retry attempts for failed requests  | 3       |
| `RetryDelay`| Base delay between retries          | 1s      |
| `Timeout`   | HTTP client timeout per request     | 60s     |

## Migrating from go-capex-asset-manager

If you were importing the ServiceNow client from `go-capex-asset-manager/internal/servicenow`, update your imports:

```go
// Before
import "gitlab.cee.redhat.com/pwo/go-capex-asset-manager/internal/servicenow"

// After
import servicenow "github.com/Jethzabell/go-servicenow-client"
```

Key changes:
- `servicenow.Config.URL` is now `servicenow.Config.BaseURL`
- `servicenow.Config.SysparmLimit` is now set via `QueryOptions.Limit`
- `ServiceNowReference` is now `servicenow.Reference`
- `FetchTicketsChunk` is replaced by `servicenow.FetchTyped[YourType](ctx, client, opts)`
- `stringToPtr` / `timeToPtr` are now exported as `servicenow.StringPtr` / `servicenow.TimePtr`
