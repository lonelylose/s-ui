package util

import (
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/alireza0/s-ui/logger"
	"github.com/alireza0/s-ui/util/common"

	"golang.org/x/sync/singleflight"
)

const (
	// externalWait is how long serving a subscription waits for all of its
	// external subscriptions together. They used to be fetched one after the
	// other with externalClient's full timeout each, so two or three
	// unreachable servers took longer than the client app was willing to wait
	// and it got nothing at all, not even the nodes that work.
	externalWait = 4 * time.Second

	// externalStaleFor is how long the last good answer of a source stands in
	// for it while it cannot be reached.
	externalStaleFor = 24 * time.Hour
)

type externalAnswer struct {
	data string
	at   time.Time
}

// externalFetcher fetches external subscriptions for the subscription server.
type externalFetcher struct {
	wait     time.Duration
	staleFor time.Duration
	// flights keeps one fetch per URL running, however many subscribers ask.
	// A fetch outlives the request that gave up on it, so a source that is
	// slow rather than dead still fills lastGood for the next request.
	flights singleflight.Group

	mu       sync.Mutex
	lastGood map[string]externalAnswer
}

var subFetcher = &externalFetcher{
	wait:     externalWait,
	staleFor: externalStaleFor,
	lastGood: map[string]externalAnswer{},
}

// GetExternalLinks fetches all urls at the same time and returns the decoded
// body of each. It returns within externalWait. A source that failed or did not
// answer by then is represented by its last good answer, or is missing from the
// result if there is none.
func GetExternalLinks(urls []string) map[string]string {
	return subFetcher.get(urls)
}

func (f *externalFetcher) get(urls []string) map[string]string {
	flights := make(map[string]<-chan singleflight.Result, len(urls))
	for _, url := range urls {
		if _, started := flights[url]; !started && url != "" {
			flights[url] = f.flights.DoChan(url, func() (interface{}, error) { return f.fetch(url) })
		}
	}

	result := make(map[string]string, len(flights))
	deadline := time.Now().Add(f.wait)
	for url, flight := range flights {
		// A timer per source, not one for all: once the deadline has passed,
		// the sources that did answer still have to be collected.
		timer := time.NewTimer(max(time.Until(deadline), time.Millisecond))
		var err error
		select {
		case answer := <-flight:
			if err = answer.Err; err == nil {
				result[url] = answer.Val.(string)
			}
		case <-timer.C:
			err = common.NewErrorf("no answer within %v", f.wait)
		}
		timer.Stop()
		if err == nil {
			continue
		}
		if stale, ok := f.stale(url); ok {
			logger.Warningf("sub: external subscription %s failed, using its answer from %s: %v",
				url, stale.at.Format(time.DateTime), err)
			result[url] = stale.data
		} else {
			logger.Warningf("sub: external subscription %s failed, leaving it out: %v", url, err)
		}
	}
	return result
}

// fetch returns an error only when the source could not be asked. A 4xx is an
// answer -- s-ui itself sends 400 for a client that is disabled or deleted -- so
// it empties the source instead of keeping withdrawn nodes alive.
func (f *externalFetcher) fetch(url string) (string, error) {
	response, err := externalClient.Get(url)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()

	if response.StatusCode >= 400 && response.StatusCode < 500 {
		logger.Warningf("sub: external subscription %s answered %s", url, response.Status)
		f.forget(url)
		return "", nil
	}
	if response.StatusCode != http.StatusOK {
		return "", common.NewErrorf("answered %s", response.Status)
	}

	body, err := io.ReadAll(io.LimitReader(response.Body, maxExternalBody))
	if err != nil {
		return "", err
	}
	if len(body) == maxExternalBody {
		return "", common.NewErrorf("exceeded %d bytes", maxExternalBody)
	}

	data := StrOrBase64Encoded(string(body))
	f.remember(url, data)
	return data, nil
}

func (f *externalFetcher) stale(url string) (externalAnswer, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	answer, ok := f.lastGood[url]
	return answer, ok && time.Since(answer.at) < f.staleFor
}

func (f *externalFetcher) forget(url string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.lastGood, url)
}

func (f *externalFetcher) remember(url, data string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	// URLs removed from every client are never asked for again; drop them here.
	for old, answer := range f.lastGood {
		if time.Since(answer.at) >= f.staleFor {
			delete(f.lastGood, old)
		}
	}
	f.lastGood[url] = externalAnswer{data: data, at: time.Now()}
}
