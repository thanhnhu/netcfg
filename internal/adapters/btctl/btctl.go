// Package btctl drives the local Bluetooth controller through BlueZ's
// bluetoothctl. It shells out rather than speaking D-Bus so the agent keeps its
// no-dependency build, and every address is validated in the domain before it
// reaches an argument list.
package btctl

import (
	"context"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"netcfg/internal/adapters/sysexec"
	"netcfg/internal/domain"
)

// controllerDir is where the kernel lists Bluetooth controllers. It is a
// variable so tests can point it at a fixture.
var controllerDir = "/sys/class/bluetooth"

// Timeouts are explicit rather than sysexec's default because bluetoothctl
// blocks on D-Bus: on a host where bluetoothd is installed but wedged, or where
// the kernel has no controller at all, an unbounded call would stall the whole
// request. bluetoothctl's own --timeout flag cannot be used here: setting it
// makes BlueZ skip its non-interactive quit, so a query would always run for the
// full duration instead of returning as soon as it has an answer.
const (
	queryTimeout  = 8 * time.Second
	actionTimeout = 20 * time.Second
	// pairTimeout covers pairing and connecting, which wait on the remote device.
	pairTimeout = 45 * time.Second
)

// Control implements ports.BluetoothControl.
type Control struct {
	// mu serialises access: bluetoothctl talks to one controller, and two runs
	// at once produce interleaved discovery sessions.
	mu sync.Mutex
}

func New() *Control { return &Control{} }

// available explains why Bluetooth cannot be used here, or returns nil.
//
// The controller check is not an optimisation. Asked for a default controller
// that does not exist, bluetoothctl blocks forever rather than reporting the
// absence, so without this every call on a device with no Bluetooth hardware
// would sit until its deadline expired.
func (c *Control) available() error {
	if !sysexec.Available("bluetoothctl") {
		return domain.Unavailable("bluetoothctl is missing; install it with: apt install bluez")
	}
	entries, err := os.ReadDir(controllerDir)
	if err != nil || len(entries) == 0 {
		return domain.Unavailable("no Bluetooth controller found")
	}
	return nil
}

func (c *Control) run(ctx context.Context, timeout time.Duration, args ...string) (string, error) {
	if err := c.available(); err != nil {
		return "", err
	}
	return sysexec.RunTimeout(ctx, timeout, "bluetoothctl", args...)
}

func (c *Control) Status(ctx context.Context) (domain.BluetoothStatus, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status(ctx)
}

func (c *Control) status(ctx context.Context) (domain.BluetoothStatus, error) {
	if err := c.available(); err != nil {
		return domain.BluetoothStatus{Detail: domain.MessageOf(err)}, nil
	}

	out, err := c.run(ctx, queryTimeout, "show")
	if err != nil {
		return domain.BluetoothStatus{Detail: domain.MessageOf(err)}, nil
	}

	fields := parseFields(out)
	status := domain.BluetoothStatus{
		Address:      controllerAddress(out),
		Name:         fields["Alias"],
		Powered:      fields["Powered"] == "yes",
		Discoverable: fields["Discoverable"] == "yes",
		Pairable:     fields["Pairable"] == "yes",
		Discovering:  fields["Discovering"] == "yes",
	}
	if status.Name == "" {
		status.Name = fields["Name"]
	}
	if status.Address == "" {
		return domain.BluetoothStatus{Detail: domain.Msg("no Bluetooth controller found")}, nil
	}
	status.Available = true
	return status, nil
}

func (c *Control) SetPowered(ctx context.Context, on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	// Checked here, not left to run(), so the reason reaches the operator as a
	// translatable message of its own rather than as %v inside another one.
	if err := c.available(); err != nil {
		return err
	}
	if _, err := c.run(ctx, actionTimeout, "power", onOff(on)); err != nil {
		return domain.Unavailable("cannot change Bluetooth power: %v", err)
	}
	return nil
}

func (c *Control) SetDiscoverable(ctx context.Context, on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.available(); err != nil {
		return err
	}
	if _, err := c.run(ctx, actionTimeout, "discoverable", onOff(on)); err != nil {
		return domain.Unavailable("cannot change Bluetooth visibility: %v", err)
	}
	return nil
}

func (c *Control) Devices(ctx context.Context) ([]domain.BluetoothDevice, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.available(); err != nil {
		return nil, err
	}
	return c.devices(ctx)
}

// Scan runs a bounded discovery and then reports everything the controller
// knows, so freshly seen devices arrive next to the already paired ones.
func (c *Control) Scan(ctx context.Context, d time.Duration) ([]domain.BluetoothDevice, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	status, err := c.status(ctx)
	if err != nil {
		return nil, err
	}
	if !status.Available {
		// status() reports why as Detail rather than as an error, so the panel
		// can render it. Here it has to become the error itself, and re-wording
		// it would drop the part that says which package is missing.
		return nil, &domain.Error{Code: domain.CodeUnavailable, Msg: status.Detail}
	}
	if !status.Powered {
		return nil, domain.Conflict("the Bluetooth controller is powered off")
	}

	d = domain.ClampBluetoothScan(d)
	seconds := strconv.Itoa(int(d.Seconds()))
	// --timeout is what ends a discovery run: with it set, bluetoothctl keeps the
	// scan alive for the whole window instead of returning at once.
	if _, err := c.run(ctx, d+15*time.Second, "--timeout", seconds, "scan", "on"); err != nil {
		return nil, domain.Unavailable("Bluetooth discovery failed: %v", err)
	}
	return c.devices(ctx)
}

func (c *Control) devices(ctx context.Context) ([]domain.BluetoothDevice, error) {
	out, err := c.run(ctx, queryTimeout, "devices")
	if err != nil {
		return nil, domain.Unavailable("cannot list Bluetooth devices: %v", err)
	}

	var devices []domain.BluetoothDevice
	for _, line := range strings.Split(out, "\n") {
		addr, name, ok := parseDeviceLine(line)
		if !ok {
			continue
		}
		device := domain.BluetoothDevice{Address: addr, Name: name}
		if info, err := c.run(ctx, queryTimeout, "info", addr); err == nil {
			fillInfo(&device, info)
		}
		devices = append(devices, device)
	}
	return devices, nil
}

// Pair also trusts the device: without that BlueZ refuses the reconnection the
// device itself starts, and an operator who paired a keyboard expects it back
// after a reboot.
func (c *Control) Pair(ctx context.Context, addr string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.available(); err != nil {
		return err
	}
	if _, err := c.run(ctx, pairTimeout, "pair", addr); err != nil {
		return domain.Unavailable("pairing with %s failed: %v", addr, err)
	}
	if _, err := c.run(ctx, actionTimeout, "trust", addr); err != nil {
		return domain.Unavailable("cannot trust %s: %v", addr, err)
	}
	return nil
}

func (c *Control) Connect(ctx context.Context, addr string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.available(); err != nil {
		return err
	}
	if _, err := c.run(ctx, pairTimeout, "connect", addr); err != nil {
		return domain.Unavailable("connecting to %s failed: %v", addr, err)
	}
	return nil
}

func (c *Control) Disconnect(ctx context.Context, addr string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.available(); err != nil {
		return err
	}
	if _, err := c.run(ctx, actionTimeout, "disconnect", addr); err != nil {
		return domain.Unavailable("disconnecting %s failed: %v", addr, err)
	}
	return nil
}

func (c *Control) Remove(ctx context.Context, addr string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.available(); err != nil {
		return err
	}
	if _, err := c.run(ctx, actionTimeout, "remove", addr); err != nil {
		return domain.Unavailable("removing %s failed: %v", addr, err)
	}
	return nil
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

// parseFields collects the "Key: value" lines bluetoothctl indents under a
// Controller or Device header.
func parseFields(out string) map[string]string {
	fields := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), ": ")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if _, seen := fields[key]; seen {
			continue // UUID repeats; the first one is enough
		}
		fields[key] = strings.TrimSpace(value)
	}
	return fields
}

// controllerAddress reads the address out of "Controller AA:BB:.. (public)".
func controllerAddress(out string) string {
	for _, line := range strings.Split(out, "\n") {
		rest, ok := strings.CutPrefix(strings.TrimSpace(line), "Controller ")
		if !ok {
			continue
		}
		addr, _, _ := strings.Cut(rest, " ")
		if normalized, err := domain.NormalizeBluetoothAddress(addr); err == nil {
			return normalized
		}
	}
	return ""
}

// parseDeviceLine reads "Device AA:BB:CC:DD:EE:FF Some name". Newer builds
// prefix the line with an ANSI-cleared marker, so the prefix is searched for
// rather than anchored.
func parseDeviceLine(line string) (addr, name string, ok bool) {
	index := strings.Index(line, "Device ")
	if index < 0 {
		return "", "", false
	}
	rest := line[index+len("Device "):]
	raw, name, _ := strings.Cut(rest, " ")
	addr, err := domain.NormalizeBluetoothAddress(raw)
	if err != nil {
		return "", "", false
	}
	return addr, strings.TrimSpace(name), true
}

func fillInfo(device *domain.BluetoothDevice, out string) {
	fields := parseFields(out)
	if name := fields["Alias"]; name != "" {
		device.Name = name
	} else if name := fields["Name"]; name != "" {
		device.Name = name
	}
	device.Icon = fields["Icon"]
	device.Paired = fields["Paired"] == "yes"
	device.Trusted = fields["Trusted"] == "yes"
	device.Connected = fields["Connected"] == "yes"
	device.Blocked = fields["Blocked"] == "yes"
	if rssi, err := strconv.Atoi(fields["RSSI"]); err == nil {
		device.RSSI = rssi
	}
}
