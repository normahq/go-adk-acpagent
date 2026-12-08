package acpagent

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	acp "github.com/coder/acp-go-sdk"
)

func TestAgentCleanupSession(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name                                       string
		id                                         acp.SessionId
		supportClose, supportDelete, deleteHistory bool
		wantMethods                                string
		wantError                                  string
	}{
		{name: "missing ID", wantError: errSessionIDRequired.Error()},
		{name: "close and delete", id: "s", supportClose: true, supportDelete: true, deleteHistory: true, wantMethods: "session/close\nsession/delete"},
		{name: "already closed", id: "unknown", supportClose: true, wantMethods: "session/close"},
		{name: "delete only", id: "s", supportDelete: true, deleteHistory: true, wantMethods: "session/delete"},
		{name: "unsupported close skipped", id: "s"},
		{name: "unsupported delete reported", id: "s", supportClose: true, deleteHistory: true, wantMethods: "session/close", wantError: "required session/delete is unsupported"},
		{name: "delete attempted after close fails", id: "broken", supportClose: true, supportDelete: true, deleteHistory: true, wantMethods: "session/close\nsession/delete", wantError: "required session/delete"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			methodLog := t.TempDir() + "/methods"
			env := map[string]string{"GO_METHOD_LOG": methodLog}
			if tt.supportClose {
				env["GO_SUPPORT_SESSION_CLOSE"] = "1"
			}
			if tt.supportDelete {
				env["GO_SUPPORT_SESSION_DELETE"] = "1"
			}
			a, err := NewWithContext(t.Context(), Config{Command: helperCommandWithEnv(t, env), WorkingDir: t.TempDir()})
			if err != nil {
				t.Fatalf("create ACP agent: %v", err)
			}
			defer closeTestCloser(t, a)

			checkErr := a.CheckSessionDeletion(t.Context())
			if tt.supportDelete && checkErr != nil || !tt.supportDelete && !errors.Is(checkErr, errSessionDeleteUnsupported) {
				t.Errorf("CheckSessionDeletion error = %v, support = %t", checkErr, tt.supportDelete)
			}

			err = a.CleanupSession(t.Context(), tt.id, tt.deleteHistory)
			if tt.wantError == "" && err != nil || tt.wantError != "" && (err == nil || !strings.Contains(err.Error(), tt.wantError)) {
				t.Errorf("CleanupSession error = %v, want %q", err, tt.wantError)
			}
			logged, err := os.ReadFile(methodLog)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.TrimSpace(strings.TrimPrefix(string(logged), "initialize")); got != tt.wantMethods {
				t.Errorf("cleanup calls = %q, want %q", got, tt.wantMethods)
			}
		})
	}
}

func TestAgentCleanupSessionUnavailable(t *testing.T) {
	t.Parallel()
	a := &Agent{initializationGate: make(chan struct{}, 1)}
	if err := a.CleanupSession(t.Context(), "s", false); err == nil {
		t.Fatal("CleanupSession succeeded without a running client")
	}

	a.initializationGate <- struct{}{}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := a.CleanupSession(ctx, "s", false); !errors.Is(err, context.Canceled) {
		t.Fatalf("CleanupSession error = %v, want context.Canceled", err)
	}
}
