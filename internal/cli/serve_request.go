package cli

import (
	"net/http"
)

// errApplyWithoutPreview answers an apply that carries no expected value.
const errApplyWithoutPreview = "apply needs the expected value a preview returned; send action preview first"

// decodeOneJSON reads exactly one JSON value from the request body into
// v, at most limit bytes, and refuses fields v does not have. A body over
// limit fails with *http.MaxBytesError while the first value is read, and
// with errExtraJSONValue when anything follows it.
func decodeOneJSON(w http.ResponseWriter, r *http.Request, limit int64, v any) error {
	return decodeStrictJSON(http.MaxBytesReader(w, r.Body, limit), v)
}
