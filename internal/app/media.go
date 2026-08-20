package app

import (
	"context"

	"netcfg/internal/domain"
)

// MediaStatus reports what the device is playing, if anything.
func (a *Agent) MediaStatus(ctx context.Context) (domain.MediaStatus, error) {
	if a.media == nil {
		return domain.MediaStatus{Detail: domain.Msg("Audio playback is not configured")}, nil
	}
	return a.media.Status(ctx)
}

// MediaPlay starts playing a link on the device's speakers, replacing whatever
// was playing before.
func (a *Agent) MediaPlay(ctx context.Context, raw string) (domain.MediaStatus, error) {
	if a.media == nil {
		return domain.MediaStatus{}, domain.Unavailable("Audio playback is not configured")
	}
	url, err := domain.NormalizeMediaURL(raw)
	if err != nil {
		return domain.MediaStatus{}, err
	}

	status, err := a.media.Play(ctx, url)
	if err != nil {
		return status, err
	}
	a.log.Info("playback started", "url", url, "title", status.Title)
	a.pub.Publish(domain.NewEvent(domain.EventMedia, "", domain.Msg("Playback started"), status))
	return status, nil
}

// MediaStop silences the device.
func (a *Agent) MediaStop(ctx context.Context) (domain.MediaStatus, error) {
	if a.media == nil {
		return domain.MediaStatus{}, domain.Unavailable("Audio playback is not configured")
	}
	status, err := a.media.Stop(ctx)
	if err != nil {
		return status, err
	}
	a.pub.Publish(domain.NewEvent(domain.EventMedia, "", domain.Msg("Playback stopped"), status))
	return status, nil
}

// MediaVolume sets the output level, in percent.
func (a *Agent) MediaVolume(ctx context.Context, percent int) (domain.MediaStatus, error) {
	if a.media == nil {
		return domain.MediaStatus{}, domain.Unavailable("Audio playback is not configured")
	}
	status, err := a.media.SetVolume(ctx, domain.ClampVolume(percent))
	if err != nil {
		return status, err
	}
	a.pub.Publish(domain.NewEvent(domain.EventMedia, "", domain.Message{}, status))
	return status, nil
}

// MediaMute silences the output without stopping what is playing.
func (a *Agent) MediaMute(ctx context.Context, muted bool) (domain.MediaStatus, error) {
	if a.media == nil {
		return domain.MediaStatus{}, domain.Unavailable("Audio playback is not configured")
	}
	status, err := a.media.SetMuted(ctx, muted)
	if err != nil {
		return status, err
	}
	a.pub.Publish(domain.NewEvent(domain.EventMedia, "", domain.Message{}, status))
	return status, nil
}
