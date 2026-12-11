//go:build !windows

package panelupgrade

import (
	"errors"
	"os"
	"syscall"
)

// errUpgradeLockUnsupported is never returned on Unix; declared for symmetry.
var errUpgradeLockUnsupported = errors.New("panel upgrades require a Linux/Docker host")

func lockExclusiveNB(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
}

func unlockFile(f *os.File) { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }
