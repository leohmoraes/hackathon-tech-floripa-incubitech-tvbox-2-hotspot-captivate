//go:build linux

package clock

import (
	"time"

	"golang.org/x/sys/unix"
)

// Set ajusta o relógio do sistema. Requer CAP_SYS_TIME (concedida na unit
// systemd via AmbientCapabilities).
func Set(t time.Time) error {
	tv := unix.NsecToTimeval(t.UnixNano())
	return unix.Settimeofday(&tv)
}
