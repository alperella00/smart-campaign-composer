package migrations

import (
	"testing"
	"time"
)

// SetLockTimeout, testin 1 dakika beklememesi içindir.
func SetLockTimeout(t *testing.T, d time.Duration) {
	old := lockTimeout
	lockTimeout = d
	t.Cleanup(func() { lockTimeout = old })
}
