// Package hookport JSON helpers kept separate so the rest of the package
// does not import encoding/json directly in every file.
package hookport

import "encoding/json"

func marshalJSON(v interface{}) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func unmarshalJSON(s string, v interface{}) error {
	return json.Unmarshal([]byte(s), v)
}