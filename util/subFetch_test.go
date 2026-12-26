package util

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alireza0/s-ui/logger"

	"github.com/op/go-logging"
)

func TestMain(m *testing.M) {
	logger.InitLogger(logging.CRITICAL)
	os.Exit(m.Run())
}

func testFetcher() *externalFetcher {
	return &externalFetcher{
		wait:     300 * time.Millisecond,
		staleFor: time.Hour,
		lastGood: map[string]externalAnswer{},
	}
}

// switchable answers with body and status, or hangs until the test ends.
type switchable struct {
	*httptest.Server
	status atomic.Int32
	hang   atomic.Bool
	hits   atomic.Int32
}

func newSource(t *testing.T, body string) *switchable {
	t.Helper()
	source := &switchable{}
	source.status.Store(http.StatusOK)
	done := make(chan struct{})
	source.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		source.hits.Add(1)
		if source.hang.Load() {
			<-done
			return
		}
		w.WriteHeader(int(source.status.Load()))
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(source.Close)
	t.Cleanup(func() { close(done) })
	return source
}

func TestExternalFetchDeadSourcesShareOneWait(t *testing.T) {
	f := testFetcher()
	good := newSource(t, "trojan://p@good.example:443#good")
	urls := []string{}
	for range 5 {
		dead := newSource(t, "")
		dead.hang.Store(true)
		urls = append(urls, dead.URL)
	}
	urls = append(urls, good.URL, "")

	start := time.Now()
	got := f.get(urls)
	if took := time.Since(start); took > 3*f.wait {
		t.Fatalf("took %v with a wait of %v: the waits add up", took, f.wait)
	}
	if len(got) != 1 || got[good.URL] != "trojan://p@good.example:443#good" {
		t.Fatalf("got %v, want only the source that works", got)
	}
}

func TestExternalFetchFallsBackToLastGood(t *testing.T) {
	const body = "trojan://p@a.example:443#a"
	for name, fail := range map[string]func(*switchable){
		"timeout": func(s *switchable) { s.hang.Store(true) },
		"5xx":     func(s *switchable) { s.status.Store(http.StatusBadGateway) },
	} {
		t.Run(name, func(t *testing.T) {
			f := testFetcher()
			source := newSource(t, body)
			f.get([]string{source.URL})
			fail(source)
			if got := f.get([]string{source.URL})[source.URL]; got != body {
				t.Fatalf("got %q, want the last good answer", got)
			}
			f.staleFor = 0
			if got, ok := f.get([]string{source.URL})[source.URL]; ok {
				t.Fatalf("got %q from an expired answer", got)
			}
		})
	}
}

func TestExternalFetchRefusalDropsLastGood(t *testing.T) {
	f := testFetcher()
	source := newSource(t, "trojan://p@a.example:443#a")
	f.get([]string{source.URL})
	source.status.Store(http.StatusBadRequest)
	if got := f.get([]string{source.URL})[source.URL]; got != "" {
		t.Fatalf("got %q after the source refused", got)
	}
	source.hang.Store(true)
	if got := f.get([]string{source.URL})[source.URL]; got != "" {
		t.Fatalf("withdrawn nodes came back: %q", got)
	}
}

func TestExternalFetchSharesOneRequestPerURL(t *testing.T) {
	f := testFetcher()
	source := newSource(t, "")
	source.hang.Store(true)
	f.get([]string{source.URL, source.URL})
	f.get([]string{source.URL})
	if hits := source.hits.Load(); hits != 1 {
		t.Fatalf("%d requests in flight for one URL, want 1", hits)
	}
}
