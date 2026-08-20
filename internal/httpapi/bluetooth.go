package httpapi

import (
	"context"
	"net/http"
	"time"

	"netcfg/internal/domain"
	"netcfg/internal/rpc"
)

// btActionTimeout covers pairing and connecting, which wait on a remote device.
const btActionTimeout = 60 * time.Second

func (s *Server) handleBluetoothStatus(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	status, err := s.opts.Agent.BluetoothStatus(ctx)
	if err != nil {
		s.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rpc.BluetoothResult{Status: status})
}

func (s *Server) handleBluetoothDevices(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	devices, err := s.opts.Agent.BluetoothDevices(ctx)
	if err != nil {
		s.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rpc.BluetoothDevicesResult{Devices: devices})
}

type bluetoothToggleRequest struct {
	On bool `json:"on"`
}

func (s *Server) handleBluetoothPower(w http.ResponseWriter, r *http.Request) {
	s.bluetoothToggle(w, r, "bluetooth.power", s.opts.Agent.BluetoothPower)
}

func (s *Server) handleBluetoothDiscoverable(w http.ResponseWriter, r *http.Request) {
	s.bluetoothToggle(w, r, "bluetooth.discoverable", s.opts.Agent.BluetoothDiscoverable)
}

func (s *Server) bluetoothToggle(w http.ResponseWriter, r *http.Request, action string,
	call func(context.Context, bool) (domain.BluetoothStatus, error),
) {
	var req bluetoothToggleRequest
	if !s.decode(w, r, &req) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	status, err := call(ctx, req.On)
	if err != nil {
		s.writeProblem(w, r, err)
		return
	}
	s.audit(r, action, "on", req.On)
	writeJSON(w, http.StatusOK, rpc.BluetoothResult{Status: status})
}

type bluetoothScanRequest struct {
	Seconds int `json:"seconds"`
}

func (s *Server) handleBluetoothScan(w http.ResponseWriter, r *http.Request) {
	var req bluetoothScanRequest
	if !s.decode(w, r, &req) {
		return
	}
	window := domain.ClampBluetoothScan(time.Duration(req.Seconds) * time.Second)
	// The agent blocks for the whole discovery, so the deadline must outlast it.
	ctx, cancel := context.WithTimeout(r.Context(), window+45*time.Second)
	defer cancel()

	devices, err := s.opts.Agent.BluetoothScan(ctx, window)
	if err != nil {
		s.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rpc.BluetoothDevicesResult{Devices: devices})
}

type bluetoothDeviceRequest struct {
	Address string `json:"address"`
}

func (s *Server) handleBluetoothPair(w http.ResponseWriter, r *http.Request) {
	s.bluetoothDeviceAction(w, r, "bluetooth.pair", s.opts.Agent.BluetoothPair)
}

func (s *Server) handleBluetoothConnect(w http.ResponseWriter, r *http.Request) {
	s.bluetoothDeviceAction(w, r, "bluetooth.connect", s.opts.Agent.BluetoothConnect)
}

func (s *Server) handleBluetoothDisconnect(w http.ResponseWriter, r *http.Request) {
	s.bluetoothDeviceAction(w, r, "bluetooth.disconnect", s.opts.Agent.BluetoothDisconnect)
}

func (s *Server) handleBluetoothRemove(w http.ResponseWriter, r *http.Request) {
	s.bluetoothDeviceAction(w, r, "bluetooth.remove", s.opts.Agent.BluetoothRemove)
}

func (s *Server) bluetoothDeviceAction(w http.ResponseWriter, r *http.Request, action string,
	call func(context.Context, string) ([]domain.BluetoothDevice, error),
) {
	var req bluetoothDeviceRequest
	if !s.decode(w, r, &req) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), btActionTimeout)
	defer cancel()

	devices, err := call(ctx, req.Address)
	if err != nil {
		s.writeProblem(w, r, err)
		return
	}
	s.audit(r, action, "address", req.Address)
	writeJSON(w, http.StatusOK, rpc.BluetoothDevicesResult{Devices: devices})
}
