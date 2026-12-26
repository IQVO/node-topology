package postgres

import (
	"encoding/json"
	"errors"
	"fmt"
)

// unmarshalStored is json.Unmarshal for stored documents. Its error names what
// went wrong without quoting the document, because it reaches logs and the
// outbox row's last_error.
func unmarshalStored(data []byte, dst any) error {
	err := json.Unmarshal(data, dst)
	if err == nil {
		return nil
	}
	var syntax *json.SyntaxError
	if errors.As(err, &syntax) {
		return fmt.Errorf("invalid JSON at offset %d", syntax.Offset)
	}
	var wrongType *json.UnmarshalTypeError
	if errors.As(err, &wrongType) {
		return fmt.Errorf("JSON field %q has the wrong type, want %s", wrongType.Field, wrongType.Type)
	}
	return fmt.Errorf("invalid stored JSON (%T)", err)
}
