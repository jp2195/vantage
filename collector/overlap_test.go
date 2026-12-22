package collector

import (
	"fmt"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/jp2195/vantage/bmp"
	vantagev1 "github.com/jp2195/vantage/schema/vantage/v1"
)

// TestASecondSessionFromOneAddressIsCounted: only the newest session of a
// router address is served, so a second one while the first is open is said
// aloud; one after it is not.
func TestASecondSessionFromOneAddressIsCounted(t *testing.T) {
	pub := &capturePub{}
	srv, ln := serveCfg(t, Config{}, pub)
	count := func() float64 { return plainCounterValue(t, "vantage_collector_overlapping_sessions_total") }
	opened := func(n int) bool {
		srv.openMu.Lock()
		defer srv.openMu.Unlock()
		total := 0
		for _, c := range srv.open {
			total += c
		}
		return total == n
	}
	wait := func(n int) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); !opened(n); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("never saw %d sessions open", n)
			}
		}
	}
	before := count()
	first := dial(t, ln)
	wait(1)
	second := dial(t, ln)
	wait(2)
	first.Close()
	second.Close()
	wait(0)
	if got := count() - before; got != 1 {
		t.Errorf("two at once moved the counter by %v, want 1", got)
	}
	third := dial(t, ln)
	defer third.Close()
	wait(1)
	if got := count() - before; got != 1 {
		t.Errorf("a session after the others closed moved the counter to %v, want 1", got)
	}
}

// tooLargePub refuses what NATS would: a message over max_payload.
type tooLargePub struct {
	capturePub
	limit int
}

func (p *tooLargePub) Publish(ev Event) error {
	if n := len(ev.Env.GetRaw().GetBmpMsg()); n > p.limit {
		return fmt.Errorf("publish: %w", nats.ErrMaxPayload)
	}
	return p.capturePub.Publish(ev)
}

// TestARawMessageTooLargeForNATSDoesNotEndTheSession: the router would send it
// again on the next session, which would end the same way, forever.
func TestARawMessageTooLargeForNATSDoesNotEndTheSession(t *testing.T) {
	pub := &tooLargePub{limit: 1000}
	_, ln := serveCfg(t, Config{}, pub)
	before := plainCounterValue(t, "vantage_collector_raw_too_large_total")
	aborted := plainCounterValue(t, "vantage_collector_sessions_aborted_total")
	conn := dial(t, ln)
	defer conn.Close()
	mirror := func(n int) []byte {
		return append(bmp.AppendHeader(nil, bmp.TypeRouteMirroring, n), make([]byte, n)...)
	}
	for _, n := range []int{2000, 100} {
		if _, err := conn.Write(mirror(n)); err != nil {
			t.Fatal(err)
		}
	}
	for end := time.Now().Add(5 * time.Second); len(pub.get()) == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the message after the oversized one was never published")
		}
	}
	if got := plainCounterValue(t, "vantage_collector_raw_too_large_total") - before; got != 1 {
		t.Errorf("counted %v, want 1", got)
	}
	if got := plainCounterValue(t, "vantage_collector_sessions_aborted_total") - aborted; got != 0 {
		t.Errorf("%v sessions aborted, want 0", got)
	}
}

// TestProcessStart: a process whose clock is behind its predecessor's still
// starts after every session the predecessor can have opened.
func TestProcessStart(t *testing.T) {
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	beat := func(started, sent time.Time) *vantagev1.Envelope {
		return &vantagev1.Envelope{TsCollector: timestamppb.New(sent),
			Payload: &vantagev1.Envelope_Beat{Beat: &vantagev1.CollectorBeat{StartedAt: timestamppb.New(started)}}}
	}
	for _, tc := range []struct {
		name string
		now  time.Time
		last *vantagev1.Envelope
		want time.Time
	}{
		{"no beat yet", at, nil, at},
		{"an ordinary restart", at, beat(at.Add(-time.Hour), at.Add(-time.Second)), at},
		{"the clock went back", at, beat(at.Add(time.Hour), at.Add(2*time.Hour)), at.Add(2*time.Hour + BeatInterval)},
		// The second restart with the clock still behind: the last beat was
		// sent by that clock, but announced a start ahead of it.
		{"and is still behind", at.Add(time.Minute), beat(at.Add(3*time.Hour), at), at.Add(3*time.Hour + time.Second)},
	} {
		if got := ProcessStart(tc.now, tc.last); !got.Equal(tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	srv := NewServer(Config{CollectorID: "c1"}, &capturePub{}, func() time.Time { return at })
	srv.StartSessionsAt(at.Add(time.Hour))
	first, second := srv.nextSessionID(), srv.nextSessionID()
	if want := uint64(at.Add(time.Hour).UnixNano()); first != want || second != want+1 {
		t.Errorf("sessions %d, %d; want %d and the next", first, second, want)
	}
}
