package service

import (
	"os"
	"runtime"
	"testing"
)

// Fork P1b: the release repository is set at link time, and both the update
// check and the download follow it.
func TestReleaseRepoDrivesURLs(t *testing.T) {
	old := releaseRepo
	t.Cleanup(func() { releaseRepo = old })
	releaseRepo = "example/fork"
	if got, want := latestReleaseURL(), "https://api.github.com/repos/example/fork/releases/latest"; got != want {
		t.Errorf("latestReleaseURL() = %q, want %q", got, want)
	}
	if got, want := releaseDownloadURL(), "https://github.com/example/fork/releases/download/"; got != want {
		t.Errorf("releaseDownloadURL() = %q, want %q", got, want)
	}
}

// Fork P1: an unprivileged service never offers the in-panel upgrade.
func TestUpdateMethodUnprivileged(t *testing.T) {
	if runtime.GOOS != "linux" || os.Geteuid() == 0 {
		t.Skip("needs a non-root Linux process")
	}
	if got := updateMethod(); got != UpdateManual {
		t.Errorf("updateMethod() = %q, want %q", got, UpdateManual)
	}
}
