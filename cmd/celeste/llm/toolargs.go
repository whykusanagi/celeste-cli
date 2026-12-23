package llm

import (
	"encoding/json"
	"fmt"
)

// validateToolArgs returns a non-empty error message when args is present but is
// not valid JSON — the signature of a dropped/corrupted stream delta. An empty
// args string is treated as valid (no-arg tool calls); the tool itself validates
// any required fields. The returned message is safe to surface to the model.
func validateToolArgs(tool, args string) string {
	if args == "" {
		return ""
	}
	if !json.Valid([]byte(args)) {
		return fmt.Sprintf("streamed tool-call arguments for %q were not valid JSON (likely a dropped stream delta); retry the call", tool)
	}
	return ""
}

// Caps on the tool calls one streamed reply may build up (Aikido
// 806869862). A provider, or anything between it and celeste, that keeps
// sending argument deltas or new tool-call indices would otherwise grow
// memory without bound. Going past either ends the stream with an error:
// truncated arguments would run a tool with input the provider never sent.
const (
	maxToolArgBytes      = 4 << 20 // per tool call
	maxToolCallsPerReply = 128
)

// appendToolArgs adds a streamed argument delta to *args, or fails when
// the call's arguments would pass maxToolArgBytes.
func appendToolArgs(args *string, delta string) error {
	if len(*args)+len(delta) > maxToolArgBytes {
		return fmt.Errorf("provider sent more than %d bytes of tool arguments for one call", maxToolArgBytes)
	}
	*args += delta
	return nil
}

// checkToolCallIndex fails for a tool-call index (or, for a new call, the
// count so far) outside the maxToolCallsPerReply a reply may hold.
func checkToolCallIndex(i int) error {
	if i < 0 {
		return fmt.Errorf("provider sent tool call index %d", i)
	}
	if i >= maxToolCallsPerReply {
		return fmt.Errorf("provider sent more than %d tool calls in one response", maxToolCallsPerReply)
	}
	return nil
}
