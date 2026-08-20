package btctl

import (
	"context"
	"testing"
	"time"

	"netcfg/internal/domain"
)

// TestStatusWithoutAController is the contract the rest of the application
// relies on: a host with no Bluetooth hardware must produce a describable
// status, never an error, so the panel renders instead of the operator seeing a
// failure. It must also be quick, because bluetoothctl itself is not: asked for
// a controller that does not exist, it blocks until it is killed.
func TestStatusWithoutAController(t *testing.T) {
	controllerDir = t.TempDir() // exists but is empty, like a host with no radio

	start := time.Now()
	status, err := New().Status(context.Background())
	elapsed := time.Since(start)

	if err != nil {
		t.Fatalf("a host without a controller must not produce an error, got %v", err)
	}
	if status.Available {
		t.Fatal("an empty controller directory must not report an available controller")
	}
	if status.Detail.Empty() {
		t.Fatal("an unavailable controller must explain itself")
	}
	if elapsed > time.Second {
		t.Fatalf("the check took %s; it must not wait on bluetoothctl", elapsed)
	}
}

func TestActionsWithoutAControllerFailFast(t *testing.T) {
	controllerDir = t.TempDir()
	ctl := New()
	ctx := context.Background()

	actions := map[string]func() error{
		"SetPowered":      func() error { return ctl.SetPowered(ctx, true) },
		"SetDiscoverable": func() error { return ctl.SetDiscoverable(ctx, true) },
		"Pair":            func() error { return ctl.Pair(ctx, "AA:BB:CC:DD:EE:FF") },
		"Connect":         func() error { return ctl.Connect(ctx, "AA:BB:CC:DD:EE:FF") },
		"Disconnect":      func() error { return ctl.Disconnect(ctx, "AA:BB:CC:DD:EE:FF") },
		"Remove":          func() error { return ctl.Remove(ctx, "AA:BB:CC:DD:EE:FF") },
	}

	for name, action := range actions {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			err := action()
			if elapsed := time.Since(start); elapsed > time.Second {
				t.Fatalf("took %s; it must not wait on bluetoothctl", elapsed)
			}
			if err == nil {
				t.Fatal("an action without a controller must fail")
			}
			if got := domain.CodeOf(err); got != domain.CodeUnavailable {
				t.Fatalf("got code %s, want %s", got, domain.CodeUnavailable)
			}
		})
	}

	if _, err := ctl.Scan(ctx, 5*time.Second); domain.CodeOf(err) != domain.CodeUnavailable {
		t.Fatalf("Scan must report the missing controller, got %v", err)
	}
	if _, err := ctl.Devices(ctx); domain.CodeOf(err) != domain.CodeUnavailable {
		t.Fatalf("Devices must report the missing controller, got %v", err)
	}
}

func TestControllerAddress(t *testing.T) {
	tests := []struct {
		name, out, want string
	}{
		{
			name: "a present controller",
			out:  "Controller B8:27:EB:12:34:56 (public)\n\tName: pi\n\tPowered: yes\n",
			want: "B8:27:EB:12:34:56",
		},
		{
			name: "no controller at all",
			out:  "No default controller available\n",
			want: "",
		},
		{
			name: "lowercase is normalised",
			out:  "Controller b8:27:eb:ab:cd:ef (public)\n",
			want: "B8:27:EB:AB:CD:EF",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := controllerAddress(tc.out); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestParseDeviceLine(t *testing.T) {
	tests := []struct {
		name, line, addr, device string
		ok                       bool
	}{
		{
			name: "a named device",
			line: "Device AA:BB:CC:DD:EE:FF Keyboard K380",
			addr: "AA:BB:CC:DD:EE:FF", device: "Keyboard K380", ok: true,
		},
		{
			name: "no name",
			line: "Device AA:BB:CC:DD:EE:FF",
			addr: "AA:BB:CC:DD:EE:FF", ok: true,
		},
		{name: "the no-controller notice", line: "No default controller available"},
		{name: "an empty line", line: ""},
		{name: "a truncated address", line: "Device AA:BB:CC Something"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			addr, name, ok := parseDeviceLine(tc.line)
			if ok != tc.ok {
				t.Fatalf("ok is %v, want %v", ok, tc.ok)
			}
			if addr != tc.addr || name != tc.device {
				t.Fatalf("got (%q, %q), want (%q, %q)", addr, name, tc.addr, tc.device)
			}
		})
	}
}

func TestParseFieldsKeepsTheFirstOfARepeatedKey(t *testing.T) {
	out := "Device AA:BB:CC:DD:EE:FF (public)\n" +
		"\tAlias: Speaker\n\tPaired: yes\n\tConnected: no\n" +
		"\tUUID: Audio Sink   (0000110b-0000-1000-8000-00805f9b34fb)\n" +
		"\tUUID: Headset      (00001108-0000-1000-8000-00805f9b34fb)\n\tRSSI: -61\n"

	fields := parseFields(out)
	if fields["Alias"] != "Speaker" || fields["Paired"] != "yes" || fields["RSSI"] != "-61" {
		t.Fatalf("fields were misparsed: %#v", fields)
	}
	if got := fields["UUID"]; got != "Audio Sink   (0000110b-0000-1000-8000-00805f9b34fb)" {
		t.Fatalf("a repeated key must keep the first value, got %q", got)
	}
}

// TestDiscoverableTimeoutIsNotMistakenForDiscoverable guards the one pair of
// keys in bluetoothctl's output where a prefix match would silently lie.
func TestDiscoverableTimeoutIsNotMistakenForDiscoverable(t *testing.T) {
	out := "Controller AA:BB:CC:DD:EE:FF (public)\n" +
		"\tPowered: yes\n\tDiscoverable: no\n\tDiscoverableTimeout: 0x000000b4\n\tPairable: yes\n"

	if got := parseFields(out)["Discoverable"]; got != "no" {
		t.Fatalf("got %q, want %q", got, "no")
	}
}
