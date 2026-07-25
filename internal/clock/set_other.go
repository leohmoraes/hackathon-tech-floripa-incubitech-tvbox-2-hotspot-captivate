//go:build !linux

package clock

import (
	"fmt"
	"runtime"
	"time"
)

// Set não é suportado fora do Linux (ambiente de desenvolvimento).
func Set(t time.Time) error {
	return fmt.Errorf("ajuste de relógio não suportado em %s", runtime.GOOS)
}
