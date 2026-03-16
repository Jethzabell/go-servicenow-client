package servicenow

import "time"

// StringPtr returns a pointer to s, or nil if s is empty.
func StringPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// TimePtr parses a ServiceNow datetime string ("2006-01-02 15:04:05") and
// returns a pointer to the resulting time.Time, or nil on failure.
func TimePtr(s string) *time.Time {
	if s == "" {
		return nil
	}
	parsed, err := time.Parse("2006-01-02 15:04:05", s)
	if err != nil {
		return nil
	}
	return &parsed
}
