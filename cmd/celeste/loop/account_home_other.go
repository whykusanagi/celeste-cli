//go:build !unix

package loop

import (
	"os"
	"os/user"
)

// On Windows, also check the profile of the process account.
func accountHomes(_ os.FileInfo) []string {
	if u, err := user.Current(); err == nil {
		return []string{u.HomeDir}
	}
	return nil
}
