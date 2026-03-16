package servicenow

import "encoding/json"

// Reference represents a ServiceNow reference field that can be
// either a plain string or an object with display_value and value.
type Reference struct {
	DisplayValue string `json:"display_value"`
	Value        string `json:"value"`
}

// UnmarshalJSON handles both string and object formats for ServiceNow reference fields.
func (r *Reference) UnmarshalJSON(data []byte) error {
	var str string
	if err := json.Unmarshal(data, &str); err == nil {
		r.Value = str
		r.DisplayValue = str
		return nil
	}

	var obj struct {
		DisplayValue string `json:"display_value"`
		Value        string `json:"value"`
	}
	if err := json.Unmarshal(data, &obj); err != nil {
		return err
	}
	r.DisplayValue = obj.DisplayValue
	r.Value = obj.Value
	return nil
}

// String returns the display value if present, otherwise the raw value.
func (r Reference) String() string {
	if r.DisplayValue != "" {
		return r.DisplayValue
	}
	return r.Value
}
