package networkprobe

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	networkprotocol "github.com/akive/xallet/backend/protocol/network"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) Do(request *http.Request) (*http.Response, error) { return f(request) }

func TestObserveReturnsNormalizedHTTPResult(t *testing.T) {
	probe := New(Config{
		Client: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			if request.URL.String() != "http://localhost:9876/healthz" {
				t.Fatalf("unexpected URL %s", request.URL)
			}
			return &http.Response{StatusCode: http.StatusNoContent, Body: io.NopCloser(strings.NewReader("private body"))}, nil
		}),
		Now: func() time.Time { return time.Unix(10, 0) },
	})
	value, err := probe.Observe(context.Background(), networkprotocol.NewRequest("network-1", "http://localhost:9876/healthz"))
	if err != nil || !value.Healthy || value.StatusCode != http.StatusNoContent || value.LatencyMillis != 0 {
		t.Fatalf("value=%+v err=%v", value, err)
	}
}

func TestObserveRejectsNonHTTPURL(t *testing.T) {
	_, err := New(Config{}).Observe(context.Background(), networkprotocol.NewRequest("network-1", "file:///tmp/private"))
	if err == nil {
		t.Fatal("expected non-HTTP URL to be rejected")
	}
}
