package tools

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
)

// ApprovalReview is ephemeral. Never persist the arguments or send them to
// an agent. File evidence is supplied by the same tools that resolve paths.
type ApprovalReview struct {
	Digest, Workspace, Files, Arguments string
}

type approvalTarget interface {
	ApprovalTarget(map[string]any) (string, string, error)
}

func approvalReview(tool Tool, name string, input map[string]any) (ApprovalReview, error) {
	var r ApprovalReview
	if t, ok := tool.(approvalTarget); ok {
		ws, files, err := t.ApprovalTarget(input)
		if err != nil {
			return r, err
		}
		r.Workspace, r.Files = ws, files
	}
	b, err := json.MarshalIndent(input, "", "  ")
	if err != nil {
		return r, err
	}
	r.Arguments = string(b)
	r.Digest = fmt.Sprintf("%x", sha256.Sum256([]byte(name+"\x00"+r.Workspace+"\x00"+r.Files+"\x00"+r.Arguments)))
	return r, nil
}
