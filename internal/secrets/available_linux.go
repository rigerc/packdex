package secrets

import (
	"slices"

	"github.com/godbus/dbus/v5"
)

const secretService = "org.freedesktop.secrets"

// available reports whether a Secret Service runs or can be started. It keeps a
// server without one quiet, and keeps go-keyring from running dbus-launch there.
func available() bool {
	conn, err := dbus.SessionBusPrivateNoAutoStartup()
	if err != nil {
		return false
	}
	defer func() { _ = conn.Close() }()
	if conn.Auth(nil) != nil || conn.Hello() != nil {
		return false
	}
	for _, method := range []string{"ListNames", "ListActivatableNames"} {
		var names []string
		if err := conn.BusObject().Call("org.freedesktop.DBus."+method, 0).Store(&names); err == nil && slices.Contains(names, secretService) {
			return true
		}
	}
	return false
}
