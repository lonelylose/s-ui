package sub

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

// Unreachable external subscriptions must not cost the client the rest of the
// subscription, in any of the formats.
func TestDeadExternalSubsLeaveTheRestIntact(t *testing.T) {
	done := make(chan struct{})
	dead := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-done }))
	defer dead.Close()
	defer close(done)

	const own = "trojan://p@own.example:443?security=tls#own"
	const remote = "trojan://p@remote.example:443?security=tls#remote"
	good := externalSubTestServer(t, remote)
	links := []Link{
		{Type: "external", Uri: own},
		{Type: "sub", Uri: dead.URL + "/1"},
		{Type: "sub", Uri: dead.URL + "/2"},
		{Type: "sub", Uri: dead.URL + "/3"},
		{Type: "sub", Uri: good.URL},
	}
	encoded, err := json.Marshal(links)
	if err != nil {
		t.Fatal(err)
	}
	raw := json.RawMessage(encoded)
	service := &LinkService{}

	start := time.Now()
	if got := service.GetLinks(&raw, "all", ""); !slices.Equal(got, []string{own, remote}) {
		t.Errorf("links: got %q", got)
	}
	if _, tags := service.GetExternalOutbounds(&raw); !slices.Equal(tags, []string{"own", "remote"}) {
		t.Errorf("json: got %q", tags)
	}
	if _, tags := service.GetExternalOutboundsForClash(&raw); !slices.Equal(tags, []string{"own", "remote"}) {
		t.Errorf("clash: got %q", tags)
	}
	// Three formats at 4 s each; one after the other it was 30 s per format.
	if took := time.Since(start); took > 16*time.Second {
		t.Errorf("took %v", took)
	}
}
