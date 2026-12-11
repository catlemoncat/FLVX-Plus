package loginshield

import (
	"encoding/json"
	"errors"
	"io"
)

// DecodeJSON consumes the entire body, so MaxBytesReader cannot be bypassed by
// appending data after the first valid JSON object. Whitespace is still allowed.
func DecodeJSON(body io.ReadCloser, out interface{}) error {
	return decodeWhole(body, out, true)
}

// DecodeJSONCompatible preserves existing unknown-field behavior while requiring EOF.
func DecodeJSONCompatible(body io.ReadCloser, out interface{}) error {
	return decodeWhole(body, out, false)
}

func decodeWhole(body io.ReadCloser, out interface{}, strict bool) error {
	defer body.Close()
	d := json.NewDecoder(body)
	if strict {
		d.DisallowUnknownFields()
	}
	if err := d.Decode(out); err != nil {
		return err
	}
	var extra interface{}
	if err := d.Decode(&extra); err != io.EOF {
		return errors.New("invalid trailing login body")
	}
	return nil
}
