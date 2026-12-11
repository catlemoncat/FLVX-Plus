//go:build windows

package panelupgrade

import (
	"errors"
	"os"
)

// The upgrade runner drives Docker Compose on a Linux host. Windows builds
// exist only so the panel can be developed and tested there, so every upgrade
// operation fails closed instead of running without a cross-process lock.
var errUpgradeLockUnsupported = errors.New("panel upgrades require a Linux/Docker host")

func lockExclusiveNB(*os.File) error { return errUpgradeLockUnsupported }

func unlockFile(*os.File) {}
