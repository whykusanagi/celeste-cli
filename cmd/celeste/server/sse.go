package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/secretstore"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools/mcp"
)

// tokenBucket implements a simple rate limiter.
type tokenBucket struct {
	mu         sync.Mutex
	tokens     float64
	maxTokens  float64
	refillRate float64 // tokens per second
	lastRefill time.Time
}

func newTokenBucket(reqPerMinute int) *tokenBucket {
	rate := float64(reqPerMinute) / 60.0
	return &tokenBucket{
		tokens:     float64(reqPerMinute),
		maxTokens:  float64(reqPerMinute),
		refillRate: rate,
		lastRefill: time.Now(),
	}
}

func (tb *tokenBucket) allow() bool {
	tb.mu.Lock()
	defer tb.mu.Unlock()

	now := time.Now()
	elapsed := now.Sub(tb.lastRefill).Seconds()
	tb.tokens += elapsed * tb.refillRate
	if tb.tokens > tb.maxTokens {
		tb.tokens = tb.maxTokens
	}
	tb.lastRefill = now

	if tb.tokens < 1 {
		return false
	}
	tb.tokens--
	return true
}

// refund gives back a token allow took for a request that was refused
// anyway.
func (tb *tokenBucket) refund() {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	tb.tokens = min(tb.tokens+1, tb.maxTokens)
}

// sseConnection tracks state for a single SSE client.
type sseConnection struct {
	id     string
	events chan []byte
	bucket *tokenBucket
	done   chan struct{}
}

const (
	// maxSSEConnections caps the event streams open at once, so a client
	// cannot hold an unbounded number of them (Aikido 806869493).
	maxSSEConnections = 16
	// sseWriteTimeout drops a stream whose reader stopped reading.
	sseWriteTimeout = 30 * time.Second
	// maxMessageBytes caps a POST /message body.
	maxMessageBytes = 1 << 20
)

// sseHandler serves GET /sse and POST /message for one SSE server.
type sseHandler struct {
	s     *Server
	ctx   context.Context
	token string
	mux   *http.ServeMux

	connections sync.Map // id -> *sseConnection
	connCounter atomic.Int64
	// slots holds one token per open event stream (maxSSEConnections).
	slots chan struct{}
	// global admits POST /message work across every stream, so opening
	// more streams does not multiply the configured rate (Aikido 806869493).
	global *tokenBucket
}

func (s *Server) newSSEHandler(ctx context.Context, token string) *sseHandler {
	h := &sseHandler{
		s:      s,
		ctx:    ctx,
		token:  token,
		mux:    http.NewServeMux(),
		slots:  make(chan struct{}, maxSSEConnections),
		global: newTokenBucket(s.config.RateLimit),
	}
	h.mux.HandleFunc("GET /sse", h.handleStream)
	h.mux.HandleFunc("POST /message", h.handleMessage)
	return h
}

func (h *sseHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) { h.mux.ServeHTTP(w, r) }

// handleStream establishes an SSE event stream.
func (h *sseHandler) handleStream(w http.ResponseWriter, r *http.Request) {
	if !validateBearerToken(r, h.token) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "SSE not supported", http.StatusInternalServerError)
		return
	}

	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		http.Error(w, "too many open streams", http.StatusServiceUnavailable)
		return
	}

	connID := fmt.Sprintf("conn-%d", h.connCounter.Add(1))
	conn := &sseConnection{
		id:     connID,
		events: make(chan []byte, 64),
		bucket: newTokenBucket(h.s.config.RateLimit),
		done:   make(chan struct{}),
	}
	h.connections.Store(connID, conn)
	defer func() {
		h.connections.Delete(connID)
		close(conn.done)
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	// Each write gets a deadline: a reader that stops reading ends its
	// stream instead of holding the handler forever (Aikido 806869667).
	rc := http.NewResponseController(w)
	write := func(format string, args ...any) bool {
		_ = rc.SetWriteDeadline(time.Now().Add(sseWriteTimeout))
		if _, err := fmt.Fprintf(w, format, args...); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	// Send endpoint event so client knows where to POST
	if !write("event: endpoint\ndata: /message?connectionId=%s\n\n", connID) {
		return
	}

	log.Printf("[mcp-server] SSE connection established: %s", connID)

	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-h.ctx.Done():
			return
		case <-r.Context().Done():
			log.Printf("[mcp-server] SSE connection closed: %s", connID)
			return
		case data := <-conn.events:
			if !write("event: message\ndata: %s\n\n", data) {
				return
			}
		case <-ticker.C:
			if !write(": keepalive\n\n") {
				return
			}
		}
	}
}

// handleMessage receives a JSON-RPC request and routes its response to the
// connection's SSE stream.
func (h *sseHandler) handleMessage(w http.ResponseWriter, r *http.Request) {
	if !validateBearerToken(r, h.token) {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	connID := r.URL.Query().Get("connectionId")
	if connID == "" {
		http.Error(w, "missing connectionId", http.StatusBadRequest)
		return
	}

	connVal, ok := h.connections.Load(connID)
	if !ok {
		http.Error(w, "unknown connection", http.StatusNotFound)
		return
	}
	conn := connVal.(*sseConnection)

	// Rate limit check: the connection's own bucket and the server-wide
	// one. A request the server-wide bucket refuses gives its stream's
	// token back.
	if !conn.bucket.allow() {
		http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
		return
	}
	if !h.global.allow() {
		conn.bucket.refund()
		http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
		return
	}

	// 1 MiB max: a larger body is refused, not cut and run.
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxMessageBytes))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "read error", http.StatusBadRequest)
		return
	}

	var req mcp.Request
	if err := json.Unmarshal(body, &req); err != nil {
		errResp := h.s.errorResponse(0, -32700, "parse error", nil)
		data, _ := json.Marshal(errResp)
		conn.send(r.Context(), data)
		w.WriteHeader(http.StatusAccepted)
		return
	}

	// Dispatch the request
	resp, err := h.s.dispatch(r.Context(), &req)
	if err != nil {
		errResp := h.s.errorResponse(req.ID, -32603, err.Error(), nil)
		data, _ := json.Marshal(errResp)
		conn.send(r.Context(), data)
		w.WriteHeader(http.StatusAccepted)
		return
	}

	if resp != nil {
		data, _ := json.Marshal(resp)
		conn.send(r.Context(), data)
	}

	w.WriteHeader(http.StatusAccepted)
}

// send queues data on the connection's stream. It gives up once the stream
// has closed or the POST's request has gone, so a stalled or departed
// reader never blocks a POST goroutine for good (Aikido 806869667).
func (c *sseConnection) send(ctx context.Context, data []byte) bool {
	select {
	case c.events <- data:
		return true
	case <-c.done:
		return false
	case <-ctx.Done():
		return false
	}
}

// serveSSE starts the HTTP server for SSE transport.
func (s *Server) serveSSE(ctx context.Context) error {
	// Decide the address and TLS before anything else, so a remote server
	// without a certificate refuses to start instead of sending the bearer
	// token in clear (Aikido 806869827).
	bindAddr, useTLS, err := s.config.sseListen()
	if err != nil {
		return err
	}

	// Load or generate bearer token
	token, err := serverToken(s.config, secretstore.Keyring{}, true)
	if err != nil {
		return fmt.Errorf("token setup: %w", err)
	}

	mux := s.newSSEHandler(ctx, token)

	httpServer := &http.Server{
		Addr:    bindAddr,
		Handler: mux,
		BaseContext: func(l net.Listener) context.Context {
			return ctx
		},
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 0, // SSE streams are long-lived
		IdleTimeout:  120 * time.Second,
	}

	log.Printf("[mcp-server] SSE transport starting on %s", bindAddr)
	switch {
	case s.config.TokenKeychain:
		log.Print("[mcp-server] SSE bearer loaded from OS keychain. Pipe celeste serve --token-stdout to a trusted local client.")
	case s.config.TokenFile != "":
		log.Print("[mcp-server] SSE bearer loaded from configured token file")
	default:
		log.Print("[mcp-server] Bearer token loaded (use ~/.celeste/server.token)")
	}

	// Start server in a goroutine and wait for context cancellation
	errCh := make(chan error, 1)
	go func() {
		var listenErr error
		if useTLS {
			log.Printf("[mcp-server] TLS enabled")
			listenErr = httpServer.ListenAndServeTLS(s.config.CertFile, s.config.KeyFile)
		} else {
			listenErr = httpServer.ListenAndServe()
		}
		if listenErr != nil && listenErr != http.ErrServerClosed {
			errCh <- listenErr
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		log.Printf("[mcp-server] SSE transport shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return httpServer.Shutdown(shutdownCtx)
	case err := <-errCh:
		return err
	}
}

// validateBearerToken checks the Authorization header against the expected token.
func validateBearerToken(r *http.Request, expected string) bool {
	auth := r.Header.Get("Authorization")
	if len(auth) < 7 || auth[:7] != "Bearer " {
		return false
	}
	// Constant time, so the comparison does not leak how much of a guess
	// matched.
	return subtle.ConstantTimeCompare([]byte(auth[7:]), []byte(expected)) == 1
}

// errRemoteNeedsTLS is returned when the SSE server would listen beyond
// loopback without a TLS certificate and key.
var errRemoteNeedsTLS = errors.New("celeste serve --remote needs TLS: pass --cert <file> and --key <file>; the bearer token is never sent over plaintext HTTP off loopback")

// sseListen returns the address the SSE server binds and whether it serves
// TLS. It fails closed: a half-given certificate pair is an error, and so
// is any address beyond loopback without TLS.
func (c Config) sseListen() (addr string, useTLS bool, err error) {
	if (c.CertFile == "") != (c.KeyFile == "") {
		return "", false, errors.New("TLS needs both --cert and --key")
	}
	useTLS = c.CertFile != ""
	host := c.BindAddr
	if host == "" {
		host = "127.0.0.1"
	}
	if c.Remote && host == "127.0.0.1" {
		host = "0.0.0.0"
	}
	if !useTLS && !isLoopbackHost(host) {
		return "", false, errRemoteNeedsTLS
	}
	return net.JoinHostPort(host, fmt.Sprint(c.Port)), useTLS, nil
}

// isLoopbackHost reports whether host is localhost or a loopback IP.
func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
