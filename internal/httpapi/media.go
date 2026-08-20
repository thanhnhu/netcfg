package httpapi

import (
	"context"
	"net/http"
	"time"

	"netcfg/internal/rpc"
)

// playTimeout covers resolving the link's title, which is a round trip to the
// site. Playback itself is detached and does not hold the request open.
const playTimeout = 45 * time.Second

func (s *Server) handleMediaStatus(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	status, err := s.opts.Agent.MediaStatus(ctx)
	if err != nil {
		s.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rpc.MediaResult{Status: status})
}

type mediaPlayRequest struct {
	URL string `json:"url"`
}

func (s *Server) handleMediaPlay(w http.ResponseWriter, r *http.Request) {
	var req mediaPlayRequest
	if !s.decode(w, r, &req) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), playTimeout)
	defer cancel()

	status, err := s.opts.Agent.MediaPlay(ctx, req.URL)
	if err != nil {
		s.writeProblem(w, r, err)
		return
	}
	s.audit(r, "media.play", "url", status.URL)
	writeJSON(w, http.StatusOK, rpc.MediaResult{Status: status})
}

func (s *Server) handleMediaStop(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	status, err := s.opts.Agent.MediaStop(ctx)
	if err != nil {
		s.writeProblem(w, r, err)
		return
	}
	s.audit(r, "media.stop")
	writeJSON(w, http.StatusOK, rpc.MediaResult{Status: status})
}

type mediaVolumeRequest struct {
	Percent int `json:"percent"`
}

func (s *Server) handleMediaVolume(w http.ResponseWriter, r *http.Request) {
	var req mediaVolumeRequest
	if !s.decode(w, r, &req) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	status, err := s.opts.Agent.MediaVolume(ctx, req.Percent)
	if err != nil {
		s.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rpc.MediaResult{Status: status})
}

type mediaMuteRequest struct {
	Muted bool `json:"muted"`
}

func (s *Server) handleMediaMute(w http.ResponseWriter, r *http.Request) {
	var req mediaMuteRequest
	if !s.decode(w, r, &req) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	status, err := s.opts.Agent.MediaMute(ctx, req.Muted)
	if err != nil {
		s.writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rpc.MediaResult{Status: status})
}

func (s *Server) handleReboot(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	if err := s.opts.Agent.Reboot(ctx); err != nil {
		s.writeProblem(w, r, err)
		return
	}
	s.audit(r, "system.reboot")
	writeJSON(w, http.StatusOK, rpc.OKResult{OK: true})
}
