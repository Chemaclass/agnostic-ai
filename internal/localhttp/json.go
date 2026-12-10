package localhttp

import (
	"encoding/json"
	"net/http"

	"github.com/chemaclass/agnostic-ai/internal/preview"
)

// WriteError sends a redacted error message in a JSON response.
func WriteError(w http.ResponseWriter, status int, err error) {
	WriteJSON(w, status, struct {
		Error string `json:"error"`
	}{Error: preview.RedactText(err.Error())})
}

// WriteJSON sends the response body as a JSON value.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}
