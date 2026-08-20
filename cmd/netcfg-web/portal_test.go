package main

import (
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"
)

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func freePort(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("cannot reserve a port: %v", err)
	}
	addr := listener.Addr().String()
	_ = listener.Close()
	return addr
}

func listening(addr string) bool {
	conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func waitFor(t *testing.T, addr string, want bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if listening(addr) == want {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s: still listening=%v, want %v", addr, !want, want)
}

// TestPortalBindsOnlyWhileTheAPIsUp is the guard on the thing that matters:
// the portal usually sits on port 80, and a device running netcfg must leave
// that port to any other web server on it whenever the fallback AP is down.
func TestPortalBindsOnlyWhileTheAPIsUp(t *testing.T) {
	addr := freePort(t)
	p := &portal{addr: addr, redirect: "http://192.168.4.1/", inner: http.NotFoundHandler(), log: quietLogger()}

	if listening(addr) {
		t.Fatalf("%s was already busy before the test started", addr)
	}

	p.set(true)
	waitFor(t, addr, true)

	p.set(false)
	waitFor(t, addr, false)
}

func TestPortalSetIsIdempotent(t *testing.T) {
	addr := freePort(t)
	p := &portal{addr: addr, redirect: "http://192.168.4.1/", inner: http.NotFoundHandler(), log: quietLogger()}

	p.set(false) // down while already down
	if listening(addr) {
		t.Fatal("stopping an idle portal must not start it")
	}

	p.set(true)
	p.set(true) // a second start must not bind a second listener
	waitFor(t, addr, true)

	p.set(false)
	p.set(false)
	waitFor(t, addr, false)
}

// TestPortalRedirectsProbeURLs covers what the portal is for: the connectivity
// check each OS runs after joining Wi-Fi must be answered with a redirect, or
// no sign-in page pops up.
func TestPortalRedirectsProbeURLs(t *testing.T) {
	addr := freePort(t)
	const redirect = "http://192.168.4.1/"
	p := &portal{addr: addr, redirect: redirect, inner: http.NotFoundHandler(), log: quietLogger()}

	p.set(true)
	defer p.set(false)
	waitFor(t, addr, true)

	client := &http.Client{
		Timeout:       2 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Get("http://" + addr + "/generate_204")
	if err != nil {
		t.Fatalf("probe request failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusFound {
		t.Fatalf("got status %d, want %d", resp.StatusCode, http.StatusFound)
	}
	if got := resp.Header.Get("Location"); got != redirect {
		t.Fatalf("got Location %q, want %q", got, redirect)
	}
}
