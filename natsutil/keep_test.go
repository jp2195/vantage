package natsutil

import (
	"context"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/jp2195/netkit/natsutil/natstest"
)

// TestKeepExistingLowersNothing: a collector starting with its defaults
// against streams an operator raised leaves the copies and the byte caps
// alone, still raises what its configuration raises, and applies a cap it is
// given.
func TestKeepExistingLowersNothing(t *testing.T) {
	c := natstest.RunCluster(t)
	nc, err := nats.Connect(c.Servers[0].ClientURL())
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	start := func(o StreamOpts) []string {
		t.Helper()
		o, kept, err := KeepExisting(ctx, js, o)
		if err != nil {
			t.Fatal(err)
		}
		if err := EnsureStreams(ctx, js, o); err != nil {
			t.Fatal(err)
		}
		return kept
	}
	check := func(name string, replicas int, maxBytes int64) {
		t.Helper()
		s, err := js.Stream(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		if got := s.CachedInfo().Config; got.Replicas != replicas || (maxBytes != 0 && got.MaxBytes != maxBytes) {
			t.Errorf("%s: %d replicas, %d bytes; want %d, %d", name, got.Replicas, got.MaxBytes, replicas, maxBytes)
		}
	}

	if kept := start(StreamOpts{Replicas: 1, LSReplicas: 3, RoutesMaxBytes: 64 << 20, RawMaxBytes: 32 << 20}); len(kept) != 0 {
		t.Errorf("kept %q of streams that did not exist", kept)
	}
	if err := EnsureStreams(ctx, js, StreamOpts{Replicas: 1, LSReplicas: 3, StreamReplicas: map[string]int{"ROUTES": 3},
		RoutesMaxBytes: 64 << 20, RawMaxBytes: 32 << 20}); err != nil {
		t.Fatal(err)
	}

	if kept := start(StreamOpts{Replicas: 1, LSReplicas: 1}); len(kept) != 2 {
		t.Errorf("kept %q, want ROUTES and LS", kept)
	}
	check("ROUTES", 3, 64<<20)
	check("LS", 3, 0)
	check("PEER", 1, 0)
	check("RAW", 1, 32<<20)

	start(StreamOpts{Replicas: 3, LSReplicas: 3, RoutesMaxBytes: 48 << 20})
	check("ROUTES", 3, 48<<20)
	check("PEER", 3, 0)
	check("RAW", 1, 32<<20)
}
