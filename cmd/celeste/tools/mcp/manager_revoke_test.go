package mcp

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools"
)

// gatedTransport answers like mockTransport but blocks the second Receive
// (tools/list) until release is closed, so a test can act while a connect
// is in flight.
type gatedTransport struct {
	mu      sync.Mutex
	inner   *mockTransport
	n       int
	reached chan struct{}
	release chan struct{}
}

func (g *gatedTransport) Send(req *Request) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.inner.Send(req)
}

func (g *gatedTransport) SendNotification(n *Notification) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.inner.SendNotification(n)
}

func (g *gatedTransport) Receive() (*Response, error) {
	g.mu.Lock()
	g.n++
	n := g.n
	g.mu.Unlock()
	if n == 2 {
		close(g.reached)
		<-g.release
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.inner.Receive()
}

func (g *gatedTransport) Close() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.inner.Close()
}

func (g *gatedTransport) isClosed() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.inner.closed
}

// TestConnectInFlightHonoursDisconnectAndStop: a Disconnect or Stop that
// lands while a connect is in flight wins: the connect installs no client
// and leaves no tools (Aikido 806869778).
func TestConnectInFlightHonoursDisconnectAndStop(t *testing.T) {
	for _, revoke := range []struct {
		name string
		do   func(m *Manager)
	}{
		{"disconnect", func(m *Manager) { _ = m.Disconnect("srv") }},
		{"stop", func(m *Manager) { _ = m.Stop() }},
	} {
		t.Run(revoke.name, func(t *testing.T) {
			registry := tools.NewRegistry()
			m := NewManager("", registry)
			gt := &gatedTransport{
				inner:   &mockTransport{responses: []*Response{makeInitResponse(), makeToolsListResponse("t1")}},
				reached: make(chan struct{}),
				release: make(chan struct{}),
			}
			done := make(chan error, 1)
			go func() {
				done <- m.connectClient(context.Background(), "srv", NewClient(gt, "celeste", "1.0"), "stdio", false)
			}()
			select {
			case <-gt.reached:
			case <-time.After(5 * time.Second):
				t.Fatal("connect never reached tools/list")
			}
			revoke.do(m)
			close(gt.release)
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("connect did not return")
			}
			if m.IsConnected("srv") {
				t.Fatal("a connect revoked while in flight installed its client")
			}
			if n := registry.Count(); n != 0 {
				t.Fatalf("a revoked connect left %d tools registered", n)
			}
			if !gt.isClosed() {
				t.Fatal("a revoked connect left its transport open")
			}
		})
	}
}

// TestReconnectAfterDisconnectDuringConnect: switching a server off while it
// connects and straight back on is not refused as "already connecting"; the
// new connect waits for the revoked one to end and keeps every tool.
func TestReconnectAfterDisconnectDuringConnect(t *testing.T) {
	registry := tools.NewRegistry()
	m := NewManager("", registry)
	gt := &gatedTransport{
		inner:   &mockTransport{responses: []*Response{makeInitResponse(), makeToolsListResponse("t1")}},
		reached: make(chan struct{}),
		release: make(chan struct{}),
	}
	first := make(chan error, 1)
	go func() {
		first <- m.connectClient(context.Background(), "srv", NewClient(gt, "celeste", "1.0"), "stdio", false)
	}()
	select {
	case <-gt.reached:
	case <-time.After(5 * time.Second):
		t.Fatal("connect never reached tools/list")
	}
	// Hold the revoked connect just before it ends, as a slow one would.
	hookReached, hookRelease := make(chan struct{}), make(chan struct{})
	testHookConnectEnding = func() { close(hookReached); <-hookRelease }
	t.Cleanup(func() { testHookConnectEnding = nil })
	_ = m.Disconnect("srv")
	close(gt.release)
	select {
	case <-hookReached:
	case <-time.After(5 * time.Second):
		t.Fatal("the revoked connect never ended")
	}
	testHookConnectEnding = nil

	second := make(chan error, 1)
	go func() {
		mt := &mockTransport{responses: []*Response{makeInitResponse(), makeToolsListResponse("t1")}}
		second <- m.connectClient(context.Background(), "srv", NewClient(mt, "celeste", "1.0"), "stdio", false)
	}()
	// Let the reconnect reach the in-flight check before the revoked one ends.
	time.Sleep(50 * time.Millisecond)
	close(hookRelease)
	<-first
	select {
	case err := <-second:
		if err != nil {
			t.Fatalf("reconnect after a disconnect was refused: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reconnect did not return")
	}
	if !m.IsConnected("srv") {
		t.Fatal("the reconnect installed no client")
	}
	if n := registry.Count(); n != 1 {
		t.Fatalf("after the reconnect %d tools are registered, want 1", n)
	}
}

// TestDisconnectDuringTransportCreationWins: a Disconnect that lands while
// Connect is still building the transport (spawning the process, before
// any client exists) is not missed: the connect installs nothing and
// closes the transport (Aikido review of #424).
func TestDisconnectDuringTransportCreationWins(t *testing.T) {
	registry := tools.NewRegistry()
	m := NewManager("", registry)
	mt := &mockTransport{responses: []*Response{makeInitResponse(), makeToolsListResponse("t1")}}
	testHookNewTransport = func(ServerConfig) (Transport, error) {
		_ = m.Disconnect("srv") // the person switched it off meanwhile
		return mt, nil
	}
	t.Cleanup(func() { testHookNewTransport = nil })

	err := m.Connect(context.Background(), "srv", ServerConfig{Command: "x"})
	if err == nil {
		t.Fatal("a connect disconnected while its transport was created succeeded")
	}
	if m.IsConnected("srv") {
		t.Fatal("a connect disconnected while its transport was created installed its client")
	}
	if n := registry.Count(); n != 0 {
		t.Fatalf("it left %d tools registered", n)
	}
	if !mt.closed {
		t.Fatal("it left its transport open")
	}

	// The server can be switched back on.
	testHookNewTransport = func(ServerConfig) (Transport, error) {
		return &mockTransport{responses: []*Response{makeInitResponse(), makeToolsListResponse("t1")}}, nil
	}
	if err := m.Connect(context.Background(), "srv", ServerConfig{Command: "x"}); err != nil {
		t.Fatalf("reconnect: %v", err)
	}
	if !m.IsConnected("srv") {
		t.Fatal("the reconnect installed no client")
	}
}

// Stopping the agent must let a revoked stdio child finish Close before
// the process exits, including when its prompt already returned cancelled.
func TestStopDrainsRevokedConnect(t *testing.T) {
	m := NewManager("", tools.NewRegistry())
	attempt, ctx, err := m.reserveConnect(t.Context(), "partial")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- m.Stop() }()
	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("pending connect not revoked")
	}
	select {
	case <-done:
		t.Fatal("stop returned before pending child cleanup")
	case <-time.After(40 * time.Millisecond):
	}
	go m.endConnect("partial", attempt)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stop blocked endConnect")
	}
	if _, _, err := m.reserveConnect(ctx, "partial"); err == nil {
		t.Fatal("cancelled connect acquired a slot")
	}
}
