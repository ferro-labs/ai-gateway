package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	mcpgo "github.com/mark3labs/mcp-go/mcp"
)

// TestNewStdioClientInvalidCommand verifies that starting a non-existent
// executable returns an errClient whose Initialize method surfaces the error.
func TestNewStdioClientInvalidCommand(t *testing.T) {
	c := newStdioClient("test", "/nonexistent/binary-that-does-not-exist", nil, nil)
	if c == nil {
		t.Fatal("expected non-nil client")
	}

	_, err := c.Initialize(context.Background())
	if err == nil {
		t.Fatal("expected error from Initialize on bad command, got nil")
	}

	_, err = c.ListTools(context.Background())
	if err == nil {
		t.Fatal("expected error from ListTools on bad command, got nil")
	}

	_, err = c.CallTool(context.Background(), "any", json.RawMessage("{}"))
	if err == nil {
		t.Fatal("expected error from CallTool on bad command, got nil")
	}

	if err := c.Close(); err != nil {
		t.Fatalf("errClient.Close() unexpected error: %v", err)
	}
}

// TestRegistryStdioConfigDispatch verifies that a ServerConfig with a Command
// field creates a stdio client (not an HTTP client) in the registry.
// It uses an invalid command so no subprocess actually starts.
func TestRegistryStdioConfigDispatch(t *testing.T) {
	reg := NewRegistry(nil)
	reg.RegisterConfig(ServerConfig{
		Name:    "stdio-srv",
		Command: "/nonexistent/mcp-server",
		Args:    []string{"--stdio"},
	})

	if !reg.HasServers() {
		t.Fatal("expected HasServers true")
	}

	var initErr error
	reg.InitializeAll(context.Background(), func(_ string, err error) {
		initErr = err
	})

	// The server should fail to initialize (bad command), not panic.
	if initErr == nil {
		t.Fatal("expected initialization error for non-existent command")
	}
	if reg.IsReady("stdio-srv") {
		t.Fatal("expected server not ready after failed init")
	}
}

// realCmd returns a command guaranteed to exist on the current platform, or
// skips the test if none is found. The command exits immediately without
// speaking the MCP protocol, so all stdioClient methods must return errors.
func realCmd(t *testing.T) string {
	t.Helper()
	for _, p := range []string{"/usr/bin/true", "/bin/true"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	t.Skip("no suitable real command found for stdio tests on this platform")
	return ""
}

// TestStdioClientHappyPathCreation verifies that newStdioClient returns a
// *stdioClient (not an errClient) when the command exists on disk.
func TestStdioClientHappyPathCreation(t *testing.T) {
	cmd := realCmd(t)
	c := newStdioClient("test", cmd, nil, nil)
	if c == nil {
		t.Fatal("expected non-nil client")
	}
	if _, isErr := c.(*errClient); isErr {
		t.Fatal("expected stdioClient, got errClient for valid command")
	}
	_ = c.Close()
}

// TestStdioClientEnvOverrides verifies that env overrides are merged without
// panic. Uses an invalid command so no subprocess is actually started.
func TestStdioClientEnvOverrides(t *testing.T) {
	c := newStdioClient("test", "/nonexistent/mcp-srv", nil, map[string]string{
		"CUSTOM_KEY": "custom_val",
		"OTHER_KEY":  "other_val",
	})
	if c == nil {
		t.Fatal("expected non-nil client")
	}
	_, err := c.Initialize(context.Background())
	if err == nil {
		t.Fatal("expected error from errClient Initialize")
	}
}

// TestStdioClientInitializeError verifies that stdioClient.Initialize returns
// a non-nil error when the subprocess exits without sending an MCP response.
func TestStdioClientInitializeError(t *testing.T) {
	cmd := realCmd(t)
	c := newStdioClient("test", cmd, nil, nil)
	if _, isErr := c.(*errClient); isErr {
		t.Skip("command failed to start — skipping stdioClient path")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := c.Initialize(ctx)
	if err == nil {
		t.Fatal("expected error initializing with non-MCP subprocess")
	}
	_ = c.Close()
}

// TestStdioClientListToolsError verifies that stdioClient.ListTools returns a
// non-nil error when the subprocess has not completed MCP initialization.
func TestStdioClientListToolsError(t *testing.T) {
	cmd := realCmd(t)
	c := newStdioClient("test", cmd, nil, nil)
	if _, isErr := c.(*errClient); isErr {
		t.Skip("command failed to start — skipping stdioClient path")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := c.ListTools(ctx)
	if err == nil {
		t.Fatal("expected error calling ListTools on non-MCP subprocess")
	}
	_ = c.Close()
}

// TestStdioClientCallToolError verifies that stdioClient.CallTool returns a
// non-nil error when the subprocess has not completed MCP initialization.
func TestStdioClientCallToolError(t *testing.T) {
	cmd := realCmd(t)
	c := newStdioClient("test", cmd, nil, nil)
	if _, isErr := c.(*errClient); isErr {
		t.Skip("command failed to start — skipping stdioClient path")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := c.CallTool(ctx, "test-tool", json.RawMessage(`{"key":"val"}`))
	if err == nil {
		t.Fatal("expected error calling CallTool on non-MCP subprocess")
	}
	_ = c.Close()
}

// TestStdioClientCloseAfterError verifies that Close does not panic on a
// stdioClient whose subprocess exited before any MCP handshake.
func TestStdioClientCloseAfterError(t *testing.T) {
	cmd := realCmd(t)
	c := newStdioClient("test", cmd, nil, nil)
	if _, isErr := c.(*errClient); isErr {
		t.Skip("command failed to start — skipping stdioClient path")
	}
	if err := c.Close(); err != nil {
		// Some transports return an error on close after subprocess exit; that
		// is acceptable as long as Close does not panic.
		t.Logf("Close returned (acceptable) error: %v", err)
	}
}

// TestRegistryReregistration verifies that re-registering a server with the
// same name preserves registration order and does not duplicate entries.
func TestRegistryReregistration(t *testing.T) {
	reg := NewRegistry(nil)
	cfg := ServerConfig{
		Name:    "reregister-srv",
		Command: "/nonexistent/mcp-server",
	}
	reg.RegisterConfig(cfg)
	reg.RegisterConfig(cfg) // second registration of the same name

	names := reg.ServerNames()
	if len(names) != 1 {
		t.Fatalf("expected 1 server after re-registration, got %d", len(names))
	}
	if names[0] != "reregister-srv" {
		t.Fatalf("unexpected server name: %s", names[0])
	}
}

// TestRegistryStdioClose verifies that Registry.Close() does not panic when
// stdio clients are registered (even if they failed to start).
func TestRegistryStdioClose(t *testing.T) {
	reg := NewRegistry(nil)
	reg.RegisterConfig(ServerConfig{
		Name:    "stdio-close",
		Command: "/nonexistent/mcp-server",
	})
	// Close must not panic regardless of client state.
	if err := reg.Close(); err != nil {
		// errClient.Close() returns nil, so this is unexpected.
		t.Fatalf("Registry.Close() unexpected error: %v", err)
	}
}

// sleepCmd finds a command that stays alive without reading stdin, so the
// teardown ladder has to escalate past its grace period to end it.
func sleepCmd(t *testing.T) string {
	t.Helper()
	for _, p := range []string{"/bin/sleep", "/usr/bin/sleep"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	t.Skip("no sleep command found for stdio teardown tests on this platform")
	return ""
}

// TestStdioClientTerminatesAServerThatIgnoresStdin exercises the teardown ladder
// the gateway owns now that it spawns the subprocess itself.
//
// An MCP server that never watches its stdin is the ordinary case, not an
// exotic one, so closing stdin cannot be the whole of shutdown: the ladder has
// to escalate. The status Wait then reports is teardown working, and Close must
// not present it as a failure — the registry logs a warning on a non-nil Close,
// and one on every shutdown that needed a signal is noise that hides the real
// leak it exists to report.
func TestStdioClientTerminatesAServerThatIgnoresStdin(t *testing.T) {
	cmd := sleepCmd(t)
	c := newStdioClient("test", cmd, []string{"120"}, nil)
	// sleepCmd already established the executable exists, so a failure to spawn
	// here is a regression rather than an unsupported platform. Skipping would
	// let this test pass without ever reaching the teardown it exists to cover.
	if ec, failed := c.(*errClient); failed {
		t.Fatalf("newStdioClient failed to start %q: %v", cmd, ec.err)
	}
	sc, ok := c.(*stdioClient)
	if !ok {
		t.Fatalf("expected a *stdioClient, got %T", c)
	}
	if sc.cmd == nil || sc.cmd.Process == nil {
		t.Fatal("expected a spawned process")
	}

	start := time.Now()
	if err := c.Close(); err != nil {
		t.Fatalf("Close reported a failure for a successful teardown: %v", err)
	}
	if elapsed := time.Since(start); elapsed < stdioGraceTimeout {
		t.Fatalf("Close returned in %v, before the %v grace period — the child cannot have been reaped",
			elapsed, stdioGraceTimeout)
	}

	// Reaped, not merely signalled. Wait sets ProcessState before it returns and
	// Close does not return until it has, so an unset one means a child left
	// running with the pipes still open.
	if sc.cmd.ProcessState == nil {
		t.Error("subprocess was not reaped by Close")
	}

	// Close is reachable twice — re-registration, then shutdown — and cmd.Wait
	// may be called exactly once.
	if err := c.Close(); err != nil {
		t.Fatalf("second Close changed its answer: %v", err)
	}
}

// TestExitStatusKeepsAnUnsignalledFailure covers the rule the teardown ladder
// reports by. The race it guards — a child exiting on its own in the window
// between the grace period elapsing and the signal being delivered — cannot be
// staged from a real subprocess, so the decision is tested where it is made.
func TestExitStatusKeepsAnUnsignalledFailure(t *testing.T) {
	exit := &exec.ExitError{ProcessState: &os.ProcessState{}}
	other := errors.New("wait delay expired")

	tests := []struct {
		name      string
		err       error
		signalled bool
		want      error
	}{
		{
			name:      "a status we caused is teardown working",
			err:       exit,
			signalled: true,
		},
		{
			name:      "a status we did not cause is the child's own failure",
			err:       exit,
			signalled: false,
			want:      exit,
		},
		{
			name:      "a wait failure survives a signal we delivered",
			err:       other,
			signalled: true,
			want:      other,
		},
		{
			name:      "a clean exit stays clean",
			err:       nil,
			signalled: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := exitStatus(tt.err, tt.signalled); !errors.Is(got, tt.want) {
				t.Fatalf("exitStatus(%v, %t) = %v, want %v", tt.err, tt.signalled, got, tt.want)
			}
		})
	}
}

// shellCmd finds a POSIX shell, which is the portable way to build a child that
// refuses SIGTERM.
func shellCmd(t *testing.T) string {
	t.Helper()
	for _, p := range []string{"/bin/sh", "/usr/bin/sh"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	t.Skip("no POSIX shell found for stdio teardown tests on this platform")
	return ""
}

// TestStdioClientForceKillsAServerThatIgnoresSIGTERM drives the last rung of the
// ladder, and the reason the ladder has rungs at all.
//
// A server that ignores both its stdin closing and SIGTERM has to be taken by
// force, or it outlives the gateway holding the pipes open. The shell here also
// leaves a descendant behind — the same shape an npx or uvx launcher produces —
// so the process-group sweep is what finally reaps the tree.
func TestStdioClientForceKillsAServerThatIgnoresSIGTERM(t *testing.T) {
	sh := shellCmd(t)
	c := newStdioClient("test", sh, []string{"-c", `trap "" TERM; sleep 120`}, nil)
	if ec, failed := c.(*errClient); failed {
		t.Fatalf("newStdioClient failed to start %q: %v", sh, ec.err)
	}
	sc, ok := c.(*stdioClient)
	if !ok {
		t.Fatalf("expected a *stdioClient, got %T", c)
	}

	start := time.Now()
	if err := c.Close(); err != nil {
		t.Fatalf("Close reported a failure for a successful teardown: %v", err)
	}

	// Both timed rungs must have elapsed: stdin closing did nothing, and neither
	// did the SIGTERM after it.
	if elapsed, floor := time.Since(start), stdioGraceTimeout+stdioKillTimeout; elapsed < floor {
		t.Fatalf("Close returned in %v, before the %v the ladder needs to reach SIGKILL", elapsed, floor)
	}
	if sc.cmd.ProcessState == nil {
		t.Error("subprocess was not reaped by Close")
	}
}

// TestStdioInitializeNegotiatesGatewayRevision checks the revision the stdio
// session actually runs on against a stateful-only server, not just the
// constant: the helper accepts the revision it is asked for.
func TestStdioInitializeNegotiatesGatewayRevision(t *testing.T) {
	reg := initHelperServer(t, "revision", helperModeServe)
	sc, ok := helperClient(t, reg, "revision").(*stdioClient)
	if !ok {
		t.Fatal("helper server is not served by a stdioClient")
	}
	if got := sc.inner.ProtocolVersion(); got != protocolVersion {
		t.Errorf("stdio session negotiated %q, want the gateway's %q", got, protocolVersion)
	}
}

// TestStdioInitializeRefusesStatelessRevision covers a server that speaks the
// stateless revision. Whichever way the session reaches it — an initialize
// answered with it, or a server/discover the client tried first — the library
// switches to the core where ping succeeds without I/O, which would leave the
// server's death undetectable. The handshake must fail instead.
func TestStdioInitializeRefusesStatelessRevision(t *testing.T) {
	cfg := helperServerConfig(t, "stateless", helperModeStatelessReply)
	client := newStdioClient(cfg.Name, cfg.Command, cfg.Args, cfg.Env)
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Errorf("Close after the refused handshake: %v", err)
		}
	})

	_, err := client.Initialize(t.Context())
	if err == nil {
		t.Fatal("Initialize accepted a stateless revision negotiated through initialize; " +
			"ping would stop reaching the server and its death would go undetected")
	}
	if !strings.Contains(err.Error(), mcpgo.ProtocolVersion20260728) {
		t.Errorf("error %q does not name the revision the server negotiated", err)
	}
}

// TestStdioCloseLetsServerLogItsShutdown covers a server that writes to stderr
// while shutting down. The transport's Close used to close the gateway's end of
// the stderr pipe before the server had exited, so that write killed the server
// with SIGPIPE and Close reported "signal: broken pipe" for a clean shutdown.
func TestStdioCloseLetsServerLogItsShutdown(t *testing.T) {
	cfg := helperServerConfig(t, "shutdown-logger", helperModeStderrOnExit)
	client := newStdioClient(cfg.Name, cfg.Command, cfg.Args, cfg.Env)
	// Reaps the helper if the test stops early. Close runs once and caches its
	// result, so the error is asserted below, not here.
	t.Cleanup(func() { _ = client.Close() })
	sc, ok := client.(*stdioClient)
	if !ok {
		t.Fatalf("newStdioClient returned %T, want *stdioClient", client)
	}
	if _, err := sc.Initialize(t.Context()); err != nil {
		t.Fatalf("Initialize: %v", err)
	}

	if err := sc.Close(); err != nil {
		t.Fatalf("Close = %v; a server that logs its shutdown to stderr must be able to exit cleanly", err)
	}
	// Close hides an exit status the gateway's own signal caused, so a nil
	// error alone would also pass for a helper killed after the grace period.
	// The process must have exited by itself, with status 0.
	ps := sc.cmd.ProcessState
	if ps == nil || !ps.Exited() || ps.ExitCode() != 0 {
		t.Fatalf("helper process state = %v; want a clean exit with status 0", ps)
	}
}
