package llm

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/genai"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tui"
)

func TestGoogleConvertSchemaRequiredFromStringSlice(t *testing.T) {
	backend := &GoogleBackend{}

	schema := backend.convertSchemaToGenAI(map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"location": map[string]interface{}{
				"type": "string",
			},
		},
		"required": []string{"location"},
	})

	require.NotNil(t, schema)
	assert.Equal(t, []string{"location"}, schema.Required)
}

func TestGoogleConvertSchemaRequiredFromInterfaceSlice(t *testing.T) {
	backend := &GoogleBackend{}

	schema := backend.convertSchemaToGenAI(map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"location": map[string]interface{}{
				"type": "string",
			},
		},
		"required": []interface{}{"location"},
	})

	require.NotNil(t, schema)
	assert.Equal(t, []string{"location"}, schema.Required)
}

// Google retired the v1 endpoint for current models: on v1, gemini-3.6-flash
// and gemini-2.5-flash both 404 even though /v1/models still lists them, and
// gemini-2.0-flash returns "no longer available". v1beta serves all of them.
// AI Studio must therefore use v1beta. Vertex (aiplatform.googleapis.com) keeps
// v1, which is its correct convention.
func TestGoogleAPIVersionForBaseURL(t *testing.T) {
	cases := []struct {
		name    string
		baseURL string
		want    string
	}{
		{"ai studio default (empty)", "", "v1beta"},
		{"ai studio explicit", "https://generativelanguage.googleapis.com/v1beta", "v1beta"},
		{"ai studio openai-compat", "https://generativelanguage.googleapis.com/v1beta/openai", "v1beta"},
		{"vertex", "https://aiplatform.googleapis.com/v1/projects/p/locations/l", "v1"},
		{"vertex regional", "https://us-central1-aiplatform.googleapis.com/v1", "v1"},
		{"ai studio host only, not a path", "https://proxy.example.com/generativelanguage.googleapis.com", "v1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := googleAPIVersion(c.baseURL); got != c.want {
				t.Errorf("googleAPIVersion(%q) = %q, want %q", c.baseURL, got, c.want)
			}
		})
	}
}

// Gemini 3.x rejects the turn after a tool call with "Function call is missing
// a thought_signature" unless the signature that arrived on the functionCall
// part is echoed back verbatim. These cover both halves of that round trip.

func TestGoogleFunctionCallCapturesThoughtSignature(t *testing.T) {
	backend := &GoogleBackend{}
	sig := []byte("opaque-signature-bytes")

	result := backend.convertFunctionCallToResult(&genai.FunctionCall{
		Name: "read_file",
		Args: map[string]any{"path": "main.go"},
	}, sig)

	assert.Equal(t, "read_file", result.Name)
	assert.Equal(t, sig, result.ThoughtSignature,
		"signature from the enclosing Part must reach ToolCallResult")
}

func TestGoogleOutboundEchoesThoughtSignature(t *testing.T) {
	backend := &GoogleBackend{}
	sig := []byte("opaque-signature-bytes")

	contents := backend.convertMessagesToGenAI([]tui.ChatMessage{
		{
			Role: "assistant",
			ToolCalls: []tui.ToolCallInfo{
				{
					ID:               "call_read_file",
					Name:             "read_file",
					Arguments:        `{"path":"main.go"}`,
					ThoughtSignature: sig,
				},
			},
		},
	})

	require.Len(t, contents, 1)
	var fnPart *genai.Part
	for _, p := range contents[0].Parts {
		if p.FunctionCall != nil {
			fnPart = p
			break
		}
	}
	require.NotNil(t, fnPart, "expected a functionCall part on the outbound turn")
	assert.Equal(t, sig, fnPart.ThoughtSignature,
		"outbound functionCall must echo the signature or Gemini 3.x returns 400")
}

// A provider that never supplies a signature must not gain a bogus empty one.
func TestGoogleOutboundOmitsAbsentThoughtSignature(t *testing.T) {
	backend := &GoogleBackend{}

	contents := backend.convertMessagesToGenAI([]tui.ChatMessage{
		{
			Role:      "assistant",
			ToolCalls: []tui.ToolCallInfo{{ID: "c1", Name: "ls", Arguments: `{}`}},
		},
	})

	require.Len(t, contents, 1)
	for _, p := range contents[0].Parts {
		if p.FunctionCall != nil {
			assert.Empty(t, p.ThoughtSignature)
		}
	}
}

// W4 review 1: every call gets its own ID. Named "call_<tool>", every
// write_file of a session shared one, and /rewind could not tell the
// turns' file changes apart.
func TestGoogleFunctionCallIDsAreUnique(t *testing.T) {
	backend := &GoogleBackend{}
	fc := &genai.FunctionCall{Name: "write_file", Args: map[string]any{"path": "a.go"}}
	a := backend.convertFunctionCallToResult(fc, nil)
	b := backend.convertFunctionCallToResult(fc, nil)
	assert.NotEqual(t, a.ID, b.ID)
	assert.True(t, strings.HasPrefix(a.ID, "call_write_file_"), a.ID)

	withID := backend.convertFunctionCallToResult(&genai.FunctionCall{ID: "fc-123", Name: "ls"}, nil)
	assert.Equal(t, "fc-123", withID.ID, "an ID the API supplies is kept")
}

// The function response is named after the function it answers (paired by
// the call ID), not after the call ID.
func TestGoogleFunctionResponseNamesTheFunction(t *testing.T) {
	backend := &GoogleBackend{}
	contents := backend.convertMessagesToGenAI([]tui.ChatMessage{
		{Role: "assistant", ToolCalls: []tui.ToolCallInfo{{ID: "call_write_file_17", Name: "write_file", Arguments: `{}`}}},
		{Role: "tool", ToolCallID: "call_write_file_17", Content: "ok"},
		{Role: "tool", ToolCallID: "orphan", Name: "ls", Content: "x"},
		{Role: "tool", ToolCallID: "call_legacy", Content: "y"},
	})
	require.Len(t, contents, 4)
	names := []string{}
	for _, c := range contents[1:] {
		require.NotNil(t, c.Parts[0].FunctionResponse)
		names = append(names, c.Parts[0].FunctionResponse.Name)
	}
	assert.Equal(t, []string{"write_file", "ls", "call_legacy"}, names)
}

// A configured credentials file must reach the client directly. Setting
// GOOGLE_APPLICATION_CREDENTIALS process-wide handed the path to every
// child celeste starts, model-run bash included.
func TestGoogleCredentialsFileLeavesTheEnvironmentAlone(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	pemKey := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	sa, err := json.Marshal(map[string]string{
		"type":             "service_account",
		"project_id":       "p",
		"private_key_id":   "k",
		"private_key":      string(pemKey),
		"client_email":     "sa@p.iam.gserviceaccount.com",
		"client_id":        "1",
		"token_uri":        "https://oauth2.googleapis.com/token",
		"quota_project_id": "p",
	})
	require.NoError(t, err)
	file := filepath.Join(t.TempDir(), "sa.json")
	require.NoError(t, os.WriteFile(file, sa, 0o600))

	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "/user/own/setting.json")
	t.Setenv("GOOGLE_GENAI_USE_VERTEXAI", "true")
	t.Setenv("GOOGLE_CLOUD_PROJECT", "p")
	t.Setenv("GOOGLE_CLOUD_LOCATION", "us-central1")

	b, err := NewGoogleBackend(&Config{GoogleCredentialsFile: file})
	assert.Equal(t, "/user/own/setting.json", os.Getenv("GOOGLE_APPLICATION_CREDENTIALS"))
	require.NoError(t, err)
	assert.NotNil(t, b.client.ClientConfig().Credentials, "the file's credentials must be passed to the client")
}

// An authorized-user file (gcloud auth application-default login) loads
// too, as it did through GOOGLE_APPLICATION_CREDENTIALS.
func TestGoogleCredentialsFileAcceptsAuthorizedUser(t *testing.T) {
	au, err := json.Marshal(map[string]string{
		"type":          "authorized_user",
		"client_id":     "id",
		"client_secret": "secret",
		"refresh_token": "refresh",
	})
	require.NoError(t, err)
	file := filepath.Join(t.TempDir(), "adc.json")
	require.NoError(t, os.WriteFile(file, au, 0o600))
	t.Setenv("GOOGLE_GENAI_USE_VERTEXAI", "true")
	t.Setenv("GOOGLE_CLOUD_PROJECT", "p")
	t.Setenv("GOOGLE_CLOUD_LOCATION", "us-central1")

	b, err := NewGoogleBackend(&Config{GoogleCredentialsFile: file})
	require.NoError(t, err)
	assert.NotNil(t, b.client.ClientConfig().Credentials)
}
