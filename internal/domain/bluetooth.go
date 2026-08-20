package domain

import (
	"strings"
	"time"
)

// DefaultBluetoothScan is how long a discovery run lasts when the operator does
// not choose otherwise.
const DefaultBluetoothScan = 10 * time.Second

const (
	minBluetoothScan = 3 * time.Second
	maxBluetoothScan = 60 * time.Second
)

// BluetoothStatus describes the local controller. Available is false whenever
// the host has no BlueZ or no controller at all, in which case Detail explains
// what is missing.
type BluetoothStatus struct {
	Available    bool    `json:"available"`
	Powered      bool    `json:"powered"`
	Discoverable bool    `json:"discoverable"`
	Pairable     bool    `json:"pairable"`
	Discovering  bool    `json:"discovering"`
	Name         string  `json:"name,omitempty"`
	Address      string  `json:"address,omitempty"`
	Detail       Message `json:"detail,omitempty"`
}

// BluetoothDevice is one remote device the controller knows about, either from
// a discovery run or because it is already paired.
type BluetoothDevice struct {
	Address   string `json:"address"`
	Name      string `json:"name,omitempty"`
	Icon      string `json:"icon,omitempty"`
	Paired    bool   `json:"paired"`
	Trusted   bool   `json:"trusted"`
	Connected bool   `json:"connected"`
	Blocked   bool   `json:"blocked"`
	RSSI      int    `json:"rssi,omitempty"`
}

// ClampBluetoothScan keeps a discovery run within a sane range.
func ClampBluetoothScan(d time.Duration) time.Duration {
	switch {
	case d <= 0:
		return DefaultBluetoothScan
	case d < minBluetoothScan:
		return minBluetoothScan
	case d > maxBluetoothScan:
		return maxBluetoothScan
	default:
		return d
	}
}

// NormalizeBluetoothAddress validates a controller or device address and
// returns it upper-cased, the form BlueZ itself prints. Every address reaching
// this package comes from the browser and is handed to an external command, so
// nothing but the exact 17 characters of a MAC may pass.
func NormalizeBluetoothAddress(addr string) (string, error) {
	addr = strings.ToUpper(strings.TrimSpace(addr))
	if len(addr) != 17 {
		return "", Invalid("invalid Bluetooth address: %q", addr)
	}
	for i := 0; i < len(addr); i++ {
		c := addr[i]
		if i%3 == 2 {
			if c != ':' {
				return "", Invalid("invalid Bluetooth address: %q", addr)
			}
			continue
		}
		isHex := (c >= '0' && c <= '9') || (c >= 'A' && c <= 'F')
		if !isHex {
			return "", Invalid("invalid Bluetooth address: %q", addr)
		}
	}
	return addr, nil
}
