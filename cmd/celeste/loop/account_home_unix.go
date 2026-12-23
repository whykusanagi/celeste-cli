//go:build unix

package loop

import (
	"os"
	"os/user"
	"strconv"
	"syscall"
)

// A switched account can inherit HOME. Also protect the effective user,
// real user and the workspace owner (e.g. root working in another home).
// Containers may have no matching passwd entries.
func accountHomes(info os.FileInfo) []string {
	ids := []int{os.Geteuid(), os.Getuid()}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		ids = append(ids, int(st.Uid))
	}
	var homes []string
	seen := map[int]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		if u, err := user.LookupId(strconv.Itoa(id)); err == nil {
			homes = append(homes, u.HomeDir)
		}
	}
	return homes
}
