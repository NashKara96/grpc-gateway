package runtime

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPreserveRequestBodyOnError(t *testing.T) {
	var capturedBody []byte
	var middlewareCalled bool

	// Middleware that wraps the mux and inspects r.Body on error
	middleware := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rec := httptest.NewRecorder()
			next.ServeHTTP(rec, r)

			// Copy headers and status code to the actual response writer
			for k, v := range rec.Header() {
				w.Header()[k] = v
			}
			w.WriteHeader(rec.Code)
			w.Write(rec.Body.Bytes())

			if rec.Code >= 400 {
				middlewareCalled = true
				var err error
				capturedBody, err = io.ReadAll(r.Body)
				if err != nil {
					t.Errorf("failed to read body in middleware: %v", err)
				}
			}
		})
	}

	mux := NewServeMux(WithPreserveRequestBodyOnError(1024))
	err := mux.Handle("POST", MustPattern(NewPattern(1, []int{2, 0, 0}, []string{"v1"}, "")), func(w http.ResponseWriter, r *http.Request, pathParams map[string]string) {
		marshaler, _ := mux.MarshalerForRequest(r)
		var msg map[string]interface{}
		err := marshaler.NewDecoder(r.Body).Decode(&msg)
		if err != nil {
			HTTPError(r.Context(), mux, marshaler, w, r, err)
			return
		}
	})
	if err != nil {
		t.Fatalf("failed to register handler: %v", err)
	}

	handler := middleware(mux)

	// Send invalid JSON
	invalidJSON := `{"foo": `
	req := httptest.NewRequest("POST", "/v1", bytes.NewBufferString(invalidJSON))
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()

	handler.ServeHTTP(resp, req)

	if resp.Code != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d", resp.Code)
	}
	if !middlewareCalled {
		t.Error("expected middleware to be called")
	}
	if string(capturedBody) != invalidJSON {
		t.Errorf("expected captured body %q, got %q", invalidJSON, string(capturedBody))
	}
}

func BenchmarkServeHTTPWithoutPreserveBody(b *testing.B) {
	mux := NewServeMux()
	err := mux.Handle("POST", MustPattern(NewPattern(1, []int{2, 0, 0}, []string{"v1"}, "")), func(w http.ResponseWriter, r *http.Request, pathParams map[string]string) {
		marshaler, _ := mux.MarshalerForRequest(r)
		var msg map[string]interface{}
		_ = marshaler.NewDecoder(r.Body).Decode(&msg)
	})
	if err != nil {
		b.Fatalf("failed to register handler: %v", err)
	}

	payload := []byte(`{"foo": "bar"}`)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest("POST", "/v1", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		resp := httptest.NewRecorder()
		mux.ServeHTTP(resp, req)
	}
}

func BenchmarkServeHTTPWithPreserveBody(b *testing.B) {
	mux := NewServeMux(WithPreserveRequestBodyOnError(1024))
	err := mux.Handle("POST", MustPattern(NewPattern(1, []int{2, 0, 0}, []string{"v1"}, "")), func(w http.ResponseWriter, r *http.Request, pathParams map[string]string) {
		marshaler, _ := mux.MarshalerForRequest(r)
		var msg map[string]interface{}
		_ = marshaler.NewDecoder(r.Body).Decode(&msg)
	})
	if err != nil {
		b.Fatalf("failed to register handler: %v", err)
	}

	payload := []byte(`{"foo": "bar"}`)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest("POST", "/v1", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		resp := httptest.NewRecorder()
		mux.ServeHTTP(resp, req)
	}
}
