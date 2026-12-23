package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/agent/managed"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/fakeprovider"
)

func TestManagedReviewMCPHandle(t *testing.T) {
	srv := fakeprovider.NewOpenAI(t, fakeprovider.Turn{Text: "review finding"})
	cfg, ws := contractCfg(t, srv)
	s := New(cfg)
	defer s.Close()
	RegisterHandlers(s)
	ctx := context.Background()
	for _, args := range []map[string]any{
		{"mode": "chat", "access": "review", "prompt": "hello"},
		{"mode": "agent", "access": "edit", "prompt": "hello"},
		{"mode": "agent", "access": "review", "prompt": "hello", "auto_approve": true},
	} {
		_, err := s.handlers["celeste"](ctx, args)
		require.Error(t, err)
	}
	blocks, err := s.handlers["celeste"](ctx, map[string]any{"mode": "agent", "access": "review", "prompt": "hello"})
	require.NoError(t, err)
	var handle map[string]string
	require.NoError(t, json.Unmarshal([]byte(blocks[0].Text), &handle))
	require.Contains(t, handle["run_id"], "bg-")
	require.Contains(t, handle["agent_run_id"], "review-")
	require.Eventually(t, func() bool {
		run, ok := s.lookupRun(handle["run_id"])
		return ok && run.Status == "completed"
	}, 5*time.Second, 10*time.Millisecond)
	blocks, err = s.handlers["celeste_status"](ctx, map[string]any{"run_id": handle["run_id"]})
	require.NoError(t, err)
	var response struct {
		Result     string
		AgentRunID string `json:"agent_run_id"`
	}
	require.NoError(t, json.Unmarshal([]byte(blocks[0].Text), &response))
	require.Equal(t, handle["agent_run_id"], response.AgentRunID)
	var status bytes.Buffer
	require.Equal(t, 0, managed.Status(ctx, ws, response.AgentRunID, &status))
	require.JSONEq(t, response.Result, status.String())
	require.Contains(t, response.Result, "review finding")
	require.Len(t, srv.Requests(), 1)
}

func TestManagedReviewMCPCancellation(t *testing.T) {
	cfg, ws := contractCfg(t, nil)
	reqStarted := make(chan struct{}, 1)
	release := make(chan struct{})
	listener := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case reqStarted <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer listener.Close()
	defer close(release)
	cfg.CelesteConfig.BaseURL = listener.URL + "/v1"
	s := New(cfg)
	defer s.Close()
	RegisterHandlers(s)
	ctx := context.Background()
	blocks, err := s.handlers["celeste"](ctx, map[string]any{"mode": "agent", "access": "review", "prompt": "hello"})
	require.NoError(t, err)
	var h map[string]string
	require.NoError(t, json.Unmarshal([]byte(blocks[0].Text), &h))
	select {
	case <-reqStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("provider did not start")
	}
	require.False(t, s.cancelRun(h["agent_run_id"]))
	running, ok := s.lookupRun(h["run_id"])
	require.True(t, ok)
	require.Equal(t, h["agent_run_id"], running.AgentRunID)
	require.Equal(t, "running", running.Status)
	_, err = s.handlers["celeste_status"](ctx, map[string]any{"run_id": h["run_id"], "cancel": true})
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		var buf bytes.Buffer
		return managed.Status(ctx, ws, h["agent_run_id"], &buf) == 0 && bytes.Contains(buf.Bytes(), []byte(`"outcome":"cancelled"`))
	}, 5*time.Second, 20*time.Millisecond)
}
