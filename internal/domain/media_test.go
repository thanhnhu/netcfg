package domain

import "testing"

func TestNormalizeMediaURLAccepts(t *testing.T) {
	cases := map[string]string{
		"https://www.youtube.com/watch?v=abc123":  "https://www.youtube.com/watch?v=abc123",
		"https://youtu.be/abc123":                 "https://youtu.be/abc123",
		"  https://music.youtube.com/watch?v=x  ": "https://music.youtube.com/watch?v=x",
		// Pasted without a scheme, which is what a browser's address bar shows.
		"youtu.be/abc123": "https://youtu.be/abc123",
		// The fragment is the player's own UI state and means nothing to yt-dlp.
		"https://www.youtube.com/watch?v=abc#t=30": "https://www.youtube.com/watch?v=abc",
	}
	for in, want := range cases {
		got, err := NormalizeMediaURL(in)
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		if got != want {
			t.Fatalf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestNormalizeMediaURLRejects(t *testing.T) {
	// The link is handed to a downloader running as root on the device, so the
	// allowlist is a security boundary, not a convenience.
	for _, in := range []string{
		"",
		"   ",
		"file:///etc/shadow",
		"http://127.0.0.1:8090/api/v1/state",
		"https://evil.example/video",
		// Host-shaped suffix games must not pass for the real thing.
		"https://youtube.com.evil.example/watch?v=x",
		"https://user:pass@www.youtube.com/watch?v=x",
	} {
		if got, err := NormalizeMediaURL(in); err == nil {
			t.Fatalf("%q was accepted as %q", in, got)
		}
	}
}
