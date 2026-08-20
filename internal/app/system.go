package app

import (
	"context"
	"time"

	"netcfg/internal/domain"
)

// rebootDelay gives the HTTP reply time to reach the browser before the machine
// goes down. Without it the operator sees a dropped connection and cannot tell
// a restart apart from a crash.
const rebootDelay = 2 * time.Second

// Reboot restarts the device. It returns as soon as the restart is scheduled,
// not when it happens: nothing survives to report that.
func (a *Agent) Reboot(ctx context.Context) error {
	if a.power == nil {
		return domain.Unavailable("restarting the device is not configured")
	}
	if err := a.power.Available(); err != nil {
		return err
	}

	a.log.Warn("device restart requested")
	a.pub.Publish(domain.NewEvent(domain.EventSystem, "", domain.Msg("The device is restarting"), nil))

	// Detached from the request: its context is cancelled the moment the reply
	// is written, which is exactly when the restart still has to go ahead.
	a.clock.AfterFunc(rebootDelay, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := a.power.Reboot(ctx); err != nil {
			a.log.Error("restart failed", "err", err)
		}
	})
	return nil
}
