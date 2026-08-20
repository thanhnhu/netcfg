// Package mediactl plays audio from a link on the device's own speakers. It
// drives mpv, which hands the link to yt-dlp itself and decodes the stream, so
// nothing here has to parse a site's page or shuffle bytes around.
//
// The player runs as a transient systemd unit rather than as a child of
// netcfgd, for two reasons. netcfgd is sandboxed away from /run/user, where the
// sound server's socket lives, so a child of it has nowhere to send audio. And
// mpv pulls in yt-dlp, which runs extraction code aimed at whatever site the
// link points to; that does not belong inside the process that owns the
// network configuration.
package mediactl

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"netcfg/internal/adapters/sysexec"
	"netcfg/internal/domain"
)

// unit is the transient service the player runs as. A fixed name means that a
// restart of netcfgd can still find, and still stop, a player it started.
const unit = "netcfg-player"

// runtimeDir is where the sound server's socket lives for the user the player
// runs as. A transient unit inherits no session, so it has to be told.
const runtimeDir = "/run/user/0"

// titleTimeout bounds the metadata lookup; it is a round trip to the site.
const titleTimeout = 20 * time.Second

const (
	startTimeout = 20 * time.Second
	stopTimeout  = 15 * time.Second
	queryTimeout = 8 * time.Second
)

// dummySink is the placeholder the sound server keeps when it has no real
// output. Audio sent there is decoded, accepted and silently discarded, which
// looks exactly like working playback from the outside.
const dummySink = "auto_null"

// defaultSink is wpctl's name for whatever output the sound server currently
// routes to, which is the Bluetooth speaker once one is connected.
const defaultSink = "@DEFAULT_AUDIO_SINK@"

// sinkEnv points a short-lived wpctl call at the right sound server.
var sinkEnv = []string{"XDG_RUNTIME_DIR=" + runtimeDir}

// Control implements ports.MediaControl.
type Control struct {
	// mu serialises start and stop: both act on a single named unit.
	mu sync.Mutex
	// title and url describe what was last asked for. systemd knows whether the
	// player still runs, but not what it is playing.
	title string
	url   string
}

func New() *Control { return &Control{} }

func (c *Control) available() error {
	if !sysexec.Available("mpv") {
		return domain.Unavailable("mpv is missing; install it with: apt install mpv")
	}
	if !sysexec.Available("yt-dlp") {
		return domain.Unavailable("yt-dlp is missing; mpv needs it to read YouTube links")
	}
	if !sysexec.Available("systemd-run") {
		return domain.Unavailable("systemd-run is missing; this device is not managed by systemd")
	}
	return nil
}

func (c *Control) Status(ctx context.Context) (domain.MediaStatus, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status(ctx), nil
}

// status reports the current state. The caller must hold mu.
func (c *Control) status(ctx context.Context) domain.MediaStatus {
	if err := c.available(); err != nil {
		return domain.MediaStatus{Detail: domain.MessageOf(err)}
	}

	state := c.unitState(ctx)
	status := domain.MediaStatus{
		Available: true,
		Playing:   state == "active" || state == "activating",
	}
	status.Volume, status.Muted = c.readVolume(ctx)
	if status.Playing {
		status.Title, status.URL = c.title, c.url
		return status
	}

	// A player that died on its own leaves the reason in the journal. Without
	// it a track that never starts just reads as "idle" and explains nothing.
	if state == "failed" {
		status.Detail = domain.Msg("playback stopped: %s", c.lastLogLine(ctx))
		return status
	}
	if c.sinkName(ctx) == dummySink {
		status.Detail = domain.Msg("No speaker is connected, so there is nothing to play through")
	}
	return status
}

func (c *Control) Play(ctx context.Context, url string) (domain.MediaStatus, error) {
	if err := c.available(); err != nil {
		return domain.MediaStatus{}, err
	}
	// Checked before anything is started: mpv plays into the placeholder sink
	// perfectly happily, and reporting that as playback is how an operator ends
	// up staring at a silent speaker looking for the fault somewhere else.
	if c.sinkName(ctx) == dummySink {
		return domain.MediaStatus{}, domain.Unavailable("No speaker is connected, so there is nothing to play through")
	}

	// Resolved before the lock is taken: it is a network call, and holding the
	// lock across it would block Status and Stop for its whole duration.
	title := c.resolveTitle(ctx, url)

	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.stopUnit(ctx); err != nil {
		return c.status(ctx), err
	}

	// --no-terminal is deliberately absent: it silences the reason a track
	// fails to load. --msg-level trims the once-a-second progress line instead.
	_, err := sysexec.RunTimeout(ctx, startTimeout, "systemd-run",
		"--unit="+unit,
		"--quiet",
		"--setenv=XDG_RUNTIME_DIR="+runtimeDir,
		"--setenv=HOME=/root",
		"--",
		"mpv",
		"--no-config",
		"--no-video",
		"--no-input-terminal",
		"--msg-level=all=warn",
		"--audio-display=no",
		"--idle=no",
		"--ao=pipewire",
		"--",
		url,
	)
	if err != nil {
		return c.status(ctx), domain.Unavailable("cannot start playback: %v", err)
	}

	c.title, c.url = title, url
	return c.status(ctx), nil
}

func (c *Control) Stop(ctx context.Context) (domain.MediaStatus, error) {
	if err := c.available(); err != nil {
		return domain.MediaStatus{}, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.stopUnit(ctx); err != nil {
		return c.status(ctx), err
	}
	return c.status(ctx), nil
}

// stopUnit ends any current playback and clears a previous failure, so the next
// start is not refused by a unit systemd still holds in the failed state. The
// caller must hold mu.
func (c *Control) stopUnit(ctx context.Context) error {
	if state := c.unitState(ctx); state == "active" || state == "activating" {
		if _, err := sysexec.RunTimeout(ctx, stopTimeout, "systemctl", "stop", unit); err != nil {
			return domain.Unavailable("cannot stop playback: %v", err)
		}
	}
	// Having nothing to reset is the normal case, not an error to report.
	_, _ = sysexec.RunTimeout(ctx, queryTimeout, "systemctl", "reset-failed", unit)

	c.title, c.url = "", ""
	return nil
}

// unitState is systemd's ActiveState for the player, or "inactive" when there
// is no such unit. systemctl exits non-zero for a unit that is not running,
// which is not a failure to report here: it is the answer.
func (c *Control) unitState(ctx context.Context) string {
	out, _ := sysexec.RunTimeout(ctx, queryTimeout, "systemctl", "is-active", unit)
	if state := strings.TrimSpace(out); state != "" {
		return state
	}
	return "inactive"
}

// lastLogLine returns what the player said before it gave up.
func (c *Control) lastLogLine(ctx context.Context) string {
	const fallback = "see the system log for details"

	out, err := sysexec.RunTimeout(ctx, queryTimeout, "journalctl",
		"-u", unit, "-n", "20", "--no-pager", "--output=cat")
	if err != nil {
		return fallback
	}
	lines := strings.Split(out, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" {
			return line
		}
	}
	return fallback
}

// resolveTitle asks yt-dlp what the link is called. A failure is not fatal:
// the operator pasted the link, so playing it matters more than naming it.
func (c *Control) resolveTitle(ctx context.Context, url string) string {
	out, err := sysexec.RunTimeout(ctx, titleTimeout, "yt-dlp",
		"--no-playlist", "--skip-download", "--print", "title", "--", url)
	if err != nil {
		return ""
	}
	title, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
	return strings.TrimSpace(title)
}

// sinkName is the node name of the output the sound server routes to, or an
// empty string when it cannot be read.
func (c *Control) sinkName(ctx context.Context) string {
	out, err := sysexec.RunEnv(ctx, queryTimeout, sinkEnv, "wpctl", "inspect", defaultSink)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(out, "\n") {
		_, value, found := strings.Cut(line, "node.name = ")
		if !found {
			continue
		}
		return strings.Trim(strings.TrimSpace(value), `"`)
	}
	return ""
}

func (c *Control) SetVolume(ctx context.Context, percent int) (domain.MediaStatus, error) {
	if err := c.available(); err != nil {
		return domain.MediaStatus{}, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	percent = domain.ClampVolume(percent)
	if _, err := sysexec.RunEnv(ctx, queryTimeout, sinkEnv, "wpctl",
		"set-volume", defaultSink, fmt.Sprintf("%d%%", percent)); err != nil {
		return c.status(ctx), domain.Unavailable("cannot change the volume: %v", err)
	}
	return c.status(ctx), nil
}

func (c *Control) SetMuted(ctx context.Context, muted bool) (domain.MediaStatus, error) {
	if err := c.available(); err != nil {
		return domain.MediaStatus{}, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	flag := "0"
	if muted {
		flag = "1"
	}
	if _, err := sysexec.RunEnv(ctx, queryTimeout, sinkEnv, "wpctl",
		"set-mute", defaultSink, flag); err != nil {
		return c.status(ctx), domain.Unavailable("cannot change the volume: %v", err)
	}
	return c.status(ctx), nil
}

// readVolume parses wpctl's "Volume: 0.65", or "Volume: 0.65 [MUTED]". A host// with no sound server reports zero rather than failing the whole status: the
// player's own availability is reported separately.
func (c *Control) readVolume(ctx context.Context) (percent int, muted bool) {
	out, err := sysexec.RunEnv(ctx, queryTimeout, sinkEnv, "wpctl", "get-volume", defaultSink)
	if err != nil {
		return 0, false
	}
	muted = strings.Contains(out, "[MUTED]")

	_, value, found := strings.Cut(out, "Volume:")
	if !found {
		return 0, muted
	}
	field, _, _ := strings.Cut(strings.TrimSpace(value), " ")
	level, err := strconv.ParseFloat(field, 64)
	if err != nil {
		return 0, muted
	}
	return domain.ClampVolume(int(level*100 + 0.5)), muted
}
