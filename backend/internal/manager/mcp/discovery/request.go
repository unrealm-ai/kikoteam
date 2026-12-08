// Package discovery recognizes the metadata-only part of a stateless MCP request.
package discovery

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
)

// Normalize buffers a bounded request. A true result replaces the body with a
// single canonical JSON-RPC envelope, so it cannot dispatch a different
// method, a batch, or a second envelope after skipping execution authorization.
func Normalize(w http.ResponseWriter, r *http.Request, maxBytes int64) (bool, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	if r.Method != http.MethodPost {
		return false, nil
	}
	original := r.Body
	raw, err := io.ReadAll(original)
	closeErr := original.Close()
	if err != nil {
		return false, err
	}
	if closeErr != nil {
		return false, closeErr
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	var envelope map[string]json.RawMessage
	if json.Unmarshal(raw, &envelope) != nil || !allowed(envelope["method"]) {
		return false, nil
	}
	// Reject normalization of non-standard fields. Let the regular path,
	// including live authorization, handle non-canonical requests.
	for key := range envelope {
		switch key {
		case "jsonrpc", "id", "method", "params":
		default:
			return false, nil
		}
	}
	canonical, err := json.Marshal(envelope)
	if err != nil {
		return false, err
	}
	r.Body = io.NopCloser(bytes.NewReader(canonical))
	r.ContentLength = int64(len(canonical))
	r.Header.Set("Content-Length", strconv.Itoa(len(canonical)))
	return true, nil
}

func allowed(raw json.RawMessage) bool {
	var method string
	if json.Unmarshal(raw, &method) != nil {
		return false
	}
	switch method {
	case "initialize", "notifications/initialized", "tools/list", "ping":
		return true
	default:
		return false
	}
}
