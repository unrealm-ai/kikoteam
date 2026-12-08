package runtime

import "testing"

func TestTerminalReceiptCannotFallThroughToNormalCompletion(t *testing.T) {
	for _, c := range []struct {
		name    string
		writer  eventWriter
		stopped bool
		want    string
	}{
		{name: "confirmation receipt without a durable match", writer: eventWriter{humanRequest: "receipt"}, want: humanBoundaryKind},
		{name: "handoff receipt without a durable match", writer: eventWriter{workBoundary: "receipt"}, want: workBoundaryKind},
		{name: "confirmation transport lost", writer: eventWriter{humanUnresolved: true}, want: humanBoundaryKind},
		{name: "handoff transport lost", writer: eventWriter{workUnresolved: true}, want: workBoundaryKind},
		{name: "stop wins", writer: eventWriter{humanRequest: "receipt"}, stopped: true},
		{name: "ordinary chat"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := (executionBoundary{}).kind(&c.writer, c.stopped); got != c.want {
				t.Fatalf("boundary kind = %q, want %q", got, c.want)
			}
		})
	}
}
