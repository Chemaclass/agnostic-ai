package cli

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every other route refuses text after its JSON object; this one read
// the object and ignored the rest.
func TestUserCreate_RefusesTextAfterTheBody(t *testing.T) {
	root := filepath.Join(t.TempDir(), "home")
	rec := postCreate(t, newUserCreateHandler(root), `{"git":false} trailing`, nil)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("create = %d %s, want 400", rec.Code, rec.Body)
	}
	if _, err := os.Stat(root); err == nil {
		t.Error("the user setup was created from a malformed request")
	}
}

// A body over the limit gets the 413 JSON reply the client can show,
// not a plain-text 400 that reads as a malformed request.
func TestBufferAPIBody_AnswersAnOversizeBodyWith413JSON(t *testing.T) {
	reached := false
	h := bufferAPIBody(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/conversations/send", strings.NewReader(strings.Repeat("a", 1<<20+1))))
	if rec.Code != http.StatusRequestEntityTooLarge || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") || reached {
		t.Errorf("status = %d, type = %q, handler reached = %v", rec.Code, rec.Header().Get("Content-Type"), reached)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/conversations/send", strings.NewReader(`{}`)))
	if !reached {
		t.Error("a small body did not reach the handler")
	}
}
