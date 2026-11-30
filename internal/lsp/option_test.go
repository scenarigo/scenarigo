package lsp

import (
	"slices"
	"testing"
)

func TestExitRunsBeforeExit(t *testing.T) {
	for _, c := range []struct {
		name     string
		shutdown bool
		code     int
	}{
		{name: "after shutdown", shutdown: true, code: 0},
		{name: "without shutdown", shutdown: false, code: 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			var calls []string
			srv := NewServer(WithBeforeExit(func() { calls = append(calls, "beforeExit") }))
			srv.exitProcess = func(code int) { calls = append(calls, "exit", string(rune('0'+code))) }
			srv.shutdownRequested = c.shutdown
			srv.handleMessage(&Request{JSONRPC: "2.0", Method: "exit"})
			want := []string{"beforeExit", "exit", string(rune('0' + c.code))}
			if !slices.Equal(calls, want) {
				t.Fatalf("calls = %q, want %q", calls, want)
			}
		})
	}
}
