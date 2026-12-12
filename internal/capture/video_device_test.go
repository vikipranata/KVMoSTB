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
	if id := i.StreamClientID(); id != "client-a#1" {
		t.Fatalf("StreamClientID = %q, want client-a#1", id)
	}

	// Simulate the kicked stream exiting so the takeover does not wait.
	close(first.done)
	second, tookOver := i.beginVideoConsumer("client-b")
	if !tookOver {
		t.Fatal("second consumer did not report a takeover")
	}
	if id := i.StreamClientID(); id != "client-b#2" {
		t.Fatalf("StreamClientID = %q, want client-b#2", id)
	}

	i.endVideoConsumer(second)
	if id := i.StreamClientID(); id != "" {
		t.Fatalf("StreamClientID after last consumer exits = %q, want empty", id)
	}
}

// Duplicate or empty cids must not collide: every connection gets a unique
// injective token so a kicked browser can tell its own id from a stranger's.
func TestStreamCIDInjectiveForDuplicateCids(t *testing.T) {
	i := &Instance{}
	first, _ := i.beginVideoConsumer("dup")
	close(first.done)
	second, _ := i.beginVideoConsumer("dup")
	if id := i.StreamClientID(); id != "dup#2" {
		t.Fatalf("StreamClientID = %q, want dup#2", id)
	}
	if first.token == second.token {
		t.Fatal("duplicate cid produced an identical token")
	}
	i.endVideoConsumer(second)
}

// The screenshot must not steal frames from a live stream: it serves the
// frame cached by the last stream write instead of draining the buffer.
func TestScreenshotServesCachedFrame(t *testing.T) {
	i := &Instance{Capturing: true, frames_buff: make(chan []byte, 1)}
	i.lastFrame.Store(&endOfStreamJPG)
	got, err := i.CaptureScreenshot()
	if err != nil {
		t.Fatal(err)
	}
	if !isJPEG(got) {
		t.Fatalf("screenshot is not a JPEG (%d bytes)", len(got))
	}
}

// StopVideoCapture and the streamer write the frame clock concurrently; the
// fields must be atomic or -race catches the overlap (audit epoch finding).
func TestFrameClockRaceFree(t *testing.T) {
	i := &Instance{}
	frame := endOfStreamJPG
	done := make(chan struct{})
	go func() {
		defer close(done)
		for n := 0; n < 2000; n++ {
			i.lastFrameAt.Store(int64(n))
			i.bitrateBps.Store(int64(n))
		}
	}()
	for n := 0; n < 2000; n++ {
		i.lastFrameAt.Store(0)
		i.bitrateBps.Store(0)
		i.lastFrame.Store(&frame)
		_ = i.GetBitrateBps()
	}
	<-done
}
