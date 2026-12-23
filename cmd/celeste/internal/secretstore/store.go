// Package secretstore defines the credential-store boundary used by config migration.
package secretstore

import (
	"encoding/base64"
	"errors"
	"regexp"
	"strings"

	keyring "github.com/zalando/go-keyring"
)

const Service = "celeste-cli"

const referencePrefix = "keychain:" + Service + "/v1:"

var fieldName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// Store can be replaced by an in-memory implementation in migration tests.
// Errors must not contain credential values.
type Store interface {
	Get(account string) (string, error)
	Set(account, value string) error
	Delete(account string) error
}

// ErrNotFound distinguishes an absent entry from an inaccessible credential store.
var ErrNotFound = errors.New("credential not found")

// Keyring uses the platform keychain without requiring cgo.
type Keyring struct{}

func (Keyring) get(account string) (string, error) {
	value, err := keyring.Get(Service, account)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", errors.New("could not read credential from OS keychain")
	}
	return value, nil
}

func (Keyring) set(account, value string) error {
	if err := keyring.Set(Service, account, value); err != nil {
		return errors.New("could not write credential to OS keychain")
	}
	return nil
}

func (Keyring) deleteOne(account string) error {
	if err := keyring.Delete(Service, account); err != nil {
		if errors.Is(err, keyring.ErrNotFound) {
			return ErrNotFound
		}
		return errors.New("could not delete credential from OS keychain")
	}
	return nil
}

// Reference identifies one credential without including its value. A scope
// identifies its owning file/profile (e.g. profile/default, shared/skills).
// Encoding the scope avoids collisions between profile names and field names.
func Reference(scope, field string) (string, error) {
	if scope == "" || len(scope) > 128 || strings.ContainsAny(scope, "\x00\r\n") || !fieldName.MatchString(field) {
		return "", errors.New("invalid credential identity")
	}
	account := "v1:" + base64.RawURLEncoding.EncodeToString([]byte(scope)) + ":" + field
	return "keychain:" + Service + "/" + account, nil
}

// ParseReference returns the account only for canonical references issued by
// Reference; an arbitrary string must never become a keychain lookup.
func ParseReference(ref string) (string, bool) {
	if !strings.HasPrefix(ref, referencePrefix) {
		return "", false
	}
	account := strings.TrimPrefix(ref, "keychain:"+Service+"/")
	body := strings.TrimPrefix(ref, referencePrefix)
	scope, field, ok := strings.Cut(body, ":")
	if !ok || !fieldName.MatchString(field) {
		return "", false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(scope)
	if err != nil {
		return "", false
	}
	canonical, err := Reference(string(decoded), field)
	return account, err == nil && canonical == ref
}
