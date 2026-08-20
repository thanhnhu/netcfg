package app

import (
	"context"
	"time"

	"netcfg/internal/domain"
)

// BluetoothStatus reports the local controller.
func (a *Agent) BluetoothStatus(ctx context.Context) (domain.BluetoothStatus, error) {
	if a.bt == nil {
		return domain.BluetoothStatus{Detail: domain.Msg("Bluetooth control is not configured")}, nil
	}
	return a.bt.Status(ctx)
}

// BluetoothPower turns the controller on or off.
func (a *Agent) BluetoothPower(ctx context.Context, on bool) (domain.BluetoothStatus, error) {
	if a.bt == nil {
		return domain.BluetoothStatus{}, domain.Unavailable("Bluetooth control is not configured")
	}
	if err := a.bt.SetPowered(ctx, on); err != nil {
		return domain.BluetoothStatus{}, err
	}
	status, err := a.bt.Status(ctx)
	if err != nil {
		return status, err
	}
	text := domain.Msg("Bluetooth turned off")
	if on {
		text = domain.Msg("Bluetooth turned on")
	}
	a.pub.Publish(domain.NewEvent(domain.EventBluetooth, "", text, status))
	return status, nil
}

// BluetoothDiscoverable makes the device visible to others, or hides it again.
func (a *Agent) BluetoothDiscoverable(ctx context.Context, on bool) (domain.BluetoothStatus, error) {
	if a.bt == nil {
		return domain.BluetoothStatus{}, domain.Unavailable("Bluetooth control is not configured")
	}
	if err := a.bt.SetDiscoverable(ctx, on); err != nil {
		return domain.BluetoothStatus{}, err
	}
	return a.bt.Status(ctx)
}

// BluetoothDevices lists what the controller already knows.
func (a *Agent) BluetoothDevices(ctx context.Context) ([]domain.BluetoothDevice, error) {
	if a.bt == nil {
		return nil, domain.Unavailable("Bluetooth control is not configured")
	}
	return a.bt.Devices(ctx)
}

// BluetoothScan runs a bounded discovery and returns the devices found.
func (a *Agent) BluetoothScan(ctx context.Context, window time.Duration) ([]domain.BluetoothDevice, error) {
	if a.bt == nil {
		return nil, domain.Unavailable("Bluetooth control is not configured")
	}
	return a.bt.Scan(ctx, domain.ClampBluetoothScan(window))
}

// BluetoothPair bonds with a device and trusts it.
func (a *Agent) BluetoothPair(ctx context.Context, addr string) ([]domain.BluetoothDevice, error) {
	return a.bluetoothDeviceAction(ctx, addr, a.btPair, domain.Msg("Bluetooth device paired"))
}

// BluetoothConnect opens a link to an already known device.
func (a *Agent) BluetoothConnect(ctx context.Context, addr string) ([]domain.BluetoothDevice, error) {
	return a.bluetoothDeviceAction(ctx, addr, a.btConnect, domain.Msg("Bluetooth device connected"))
}

// BluetoothDisconnect closes the link without forgetting the device.
func (a *Agent) BluetoothDisconnect(ctx context.Context, addr string) ([]domain.BluetoothDevice, error) {
	return a.bluetoothDeviceAction(ctx, addr, a.btDisconnect, domain.Msg("Bluetooth device disconnected"))
}

// BluetoothRemove forgets the bond entirely.
func (a *Agent) BluetoothRemove(ctx context.Context, addr string) ([]domain.BluetoothDevice, error) {
	return a.bluetoothDeviceAction(ctx, addr, a.btRemove, domain.Msg("Bluetooth device removed"))
}

func (a *Agent) btPair(ctx context.Context, addr string) error { return a.bt.Pair(ctx, addr) }

func (a *Agent) btConnect(ctx context.Context, addr string) error { return a.bt.Connect(ctx, addr) }

func (a *Agent) btDisconnect(ctx context.Context, addr string) error {
	return a.bt.Disconnect(ctx, addr)
}

func (a *Agent) btRemove(ctx context.Context, addr string) error { return a.bt.Remove(ctx, addr) }

// bluetoothDeviceAction validates the address once, runs the action and returns
// the refreshed device list so the caller never has to guess the new state.
func (a *Agent) bluetoothDeviceAction(ctx context.Context, addr string,
	action func(context.Context, string) error, text domain.Message,
) ([]domain.BluetoothDevice, error) {
	if a.bt == nil {
		return nil, domain.Unavailable("Bluetooth control is not configured")
	}
	addr, err := domain.NormalizeBluetoothAddress(addr)
	if err != nil {
		return nil, err
	}
	if err := action(ctx, addr); err != nil {
		return nil, err
	}
	a.pub.Publish(domain.NewEvent(domain.EventBluetooth, "", text, nil))
	return a.bt.Devices(ctx)
}
