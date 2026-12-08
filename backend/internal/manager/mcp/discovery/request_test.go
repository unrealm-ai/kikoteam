package discovery

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNormalizeCanonicalizesOnlySingleMetadataEnvelope(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		fast       bool
	}{
		{"list", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, true},
		{"canonical duplicate", `{"jsonrpc":"2.0","id":1,"method":"tools/call","method":"tools/list"}`, true},
		{"last method is a call", `{"jsonrpc":"2.0","id":1,"method":"tools/list","method":"tools/call"}`, false},
		{"ambiguous spelling", `{"jsonrpc":"2.0","id":1,"method":"tools/list","Method":"tools/call"}`, false},
		{"batch", `[{"jsonrpc":"2.0","id":1,"method":"tools/list"}]`, false},
		{"trailing", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}{}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/mcp", strings.NewReader(tc.body))
			got, err := Normalize(httptest.NewRecorder(), r, 1024)
			if err != nil || got != tc.fast {
				t.Fatalf("got %t, %v", got, err)
			}
			if got {
				var decoded struct{ Method string }
				if err = json.NewDecoder(r.Body).Decode(&decoded); err != nil || decoded.Method != "tools/list" {
					t.Fatalf("invalid normalized method: %v %+v", err, decoded)
				}
			}
		})
	}
}
