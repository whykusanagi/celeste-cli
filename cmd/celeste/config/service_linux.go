//go:build linux

package config

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/godbus/dbus/v5"
)

// Distinguish a system without a Secret Service from one where the
// collection merely needs unlocking. Do not attempt to unlock or start it.
func secretServiceAbsent() bool {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" && os.Getenv("DISPLAY") == "" {
		runtimeDir := os.Getenv("XDG_RUNTIME_DIR")
		if runtimeDir == "" {
			runtimeDir = filepath.Join("/run/user", strconv.Itoa(os.Getuid()))
		}
		if _, err := os.Stat(filepath.Join(runtimeDir, "bus")); os.IsNotExist(err) {
			return true
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	done := make(chan bool, 1)
	go func() {
		conn, err := dbus.ConnectSessionBus(dbus.WithContext(ctx))
		if err != nil {
			done <- false
			return
		}
		defer conn.Close()
		for _, method := range []string{"ListNames", "ListActivatableNames"} {
			var names []string
			err := conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus."+method, 0).Store(&names)
			if err != nil || slices.Contains(names, "org.freedesktop.secrets") {
				done <- false
				return
			}
		}
		done <- true
	}()
	select {
	case result := <-done:
		return result
	case <-ctx.Done():
		return false
	}
}
