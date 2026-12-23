package server

import (
	"encoding/hex"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/secretstore"
)

var errTokenSource = errors.New("expected a private server.token without symbolic or hard links with a Celeste-generated 64-digit hex bearer")
var errTokenMismatch = errors.New("SSE file and keychain disagree; restore the matching original before continuing")

// ImportServerToken is a separate, local operation. The default file
// remains discoverable until the operator has moved all its clients.
func ImportServerToken() error {
	return importServerToken(secretstore.Keyring{})
}

func importServerToken(store secretstore.Store) error {
	_, err := accessServerToken(Config{TokenKeychain: true}, store, tokenImport)
	return err
}

// A missing file is normal after the operator retires file discovery.
// Never treat a file that cannot be safely opened as absent.
func tokenSource(root *os.Root) (string, error) {
	info, err := root.Lstat(tokenOwner)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 128 {
		return "", errTokenSource
	}
	f, err := openTokenSource(root)
	if err != nil {
		return "", errTokenSource
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) {
		return "", errTokenSource
	}
	b, err := io.ReadAll(io.LimitReader(f, 129))
	if err != nil || int64(len(b)) != info.Size() {
		return "", errTokenSource
	}
	token := strings.TrimSpace(string(b))
	if len(token) != tokenLength*2 {
		return "", errTokenSource
	}
	if _, err := hex.DecodeString(token); err != nil {
		return "", errTokenSource
	}
	return token, nil
}
