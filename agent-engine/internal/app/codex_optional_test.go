package app

import (
	"log/slog"
	"net"
	"testing"
)

func TestOptionalCodexBridgeCannotBlockEngine(t *testing.T) {
	t.Setenv("KIKO_CODEX_MCP_BRIDGE_LISTEN", "127.0.0.1:0")
	t.Setenv("KIKO_CODEX_MCP_BRIDGE_INNER_ORIGIN", "bad-origin")
	if bridge, stop := optionalCodexBridge(t.Context(), "http://127.0.0.1:8080", slog.Default()); bridge != nil {
		stop()
		t.Fatal("invalid bridge unexpectedly started")
	}
	used, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = used.Close() })
	t.Setenv("KIKO_CODEX_MCP_BRIDGE_LISTEN", used.Addr().String())
	t.Setenv("KIKO_CODEX_MCP_BRIDGE_INNER_ORIGIN", "http://"+used.Addr().String())
	if bridge, stop := optionalCodexBridge(t.Context(), "http://127.0.0.1:8080", slog.Default()); bridge != nil {
		stop()
		t.Fatal("occupied bridge unexpectedly started")
	}
}
