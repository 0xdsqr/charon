package video

import (
	"testing"
	"time"
)

func TestWindow(t *testing.T) {
	w := window{size: 3, sent: map[int64]time.Time{}}
	for range 200 {
		w.took(30 * time.Millisecond)
	}
	if w.size != 3 {
		t.Errorf("the window became %d with nothing waiting", w.size)
	}
	for range 200 {
		w.short = true
		w.took(30 * time.Millisecond)
	}
	if w.size != maxWindow {
		t.Errorf("the window is %d on a clear network, want %d", w.size, maxWindow)
	}
	for range 200 {
		w.took(200 * time.Millisecond)
	}
	if w.size != minWindow {
		t.Errorf("the window is %d on a full network, want %d", w.size, minWindow)
	}
	for i := range int64(minWindow) {
		if !w.room() {
			t.Fatal("no room for frame", i)
		}
		w.add(i)
	}
	if w.room() {
		t.Error("there is room past the window")
	}
	w.ack(99) // never sent
	if w.room() {
		t.Error("acknowledging a frame never sent made room")
	}
	if w.ack(0); !w.room() {
		t.Error("no room after a frame arrived")
	}
}
