// Package powerctl restarts the device through systemd.
package powerctl

import (
	"context"
	"time"

	"netcfg/internal/adapters/sysexec"
	"netcfg/internal/domain"
)

// Control implements ports.PowerControl.
type Control struct{}

func New() *Control { return &Control{} }

func (Control) Available() error {
	if !sysexec.Available("systemctl") {
		return domain.Unavailable("systemctl is missing; this device is not managed by systemd")
	}
	return nil
}

// Reboot asks systemd to restart the machine. systemctl returns as soon as the
// job is queued, but the shutdown that follows kills this process, so the reply
// to the operator has to be on its way before this is ever called.
func (c Control) Reboot(ctx context.Context) error {
	if err := c.Available(); err != nil {
		return err
	}
	_, err := sysexec.RunTimeout(ctx, 20*time.Second, "systemctl", "reboot")
	return err
}
