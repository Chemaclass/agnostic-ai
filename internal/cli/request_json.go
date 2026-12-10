package cli

import (
	"encoding/json"
	"errors"
	"io"
)

// errExtraJSONValue is a body that holds more than one JSON value.
var errExtraJSONValue = errors.New("the body holds more than one JSON value")

func decodeStrictJSON(reader io.Reader, v any) error {
	dec := json.NewDecoder(reader)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		return errExtraJSONValue
	}
	return nil
}
