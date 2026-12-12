package capture

import "testing"

// The kicked browser detects a takeover by comparing /api/status stream_cid
// against its own id, so the id must always belong to the latest consumer.
func TestStreamClientIDFollowsLatestConsumer(t *testing.T) {
	i := &Instance{}
	if id := i.StreamClientID(); id != "" {
		t.Fatalf("idle instance StreamClientID = %q, want empty", id)
	}

	first, tookOver := i.beginVideoConsumer("client-a")
	if tookOver {
		t.Fatal("first consumer reported a takeover")
	}
	if id := i.StreamClientID(); id != "client-a" {
		t.Fatalf("StreamClientID = %q, want client-a", id)
	}

	// Simulate the kicked stream exiting so the takeover does not wait.
	close(first.done)
	second, tookOver := i.beginVideoConsumer("client-b")
	if !tookOver {
		t.Fatal("second consumer did not report a takeover")
	}
	if id := i.StreamClientID(); id != "client-b" {
		t.Fatalf("StreamClientID = %q, want client-b", id)
	}

	i.endVideoConsumer(second)
	if id := i.StreamClientID(); id != "" {
		t.Fatalf("StreamClientID after last consumer exits = %q, want empty", id)
	}
}
