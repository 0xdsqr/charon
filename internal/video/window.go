package video

import "time"

const minWindow, maxWindow = 2, 12

// window decides how many frames may be on their way at once. More keep a
// distant viewer supplied, but once the network is full, more only wait in
// line, and what is seen falls behind. So it grows while frames arrive about
// as fast as they ever have, and shrinks when they start to take longer.
type window struct {
	size int
	sent map[int64]time.Time // by capture time
	best time.Duration       // the quickest a frame has been acknowledged lately
	acks int                 // since the size last changed
	seen int
	// short is set when a picture had to wait for room. Growing would do
	// nothing for it otherwise but let more pile up later.
	short bool
}

func (w *window) room() bool { return len(w.sent) < w.size }

func (w *window) add(t int64) { w.sent[t] = time.Now() }

func (w *window) ack(t int64) {
	at, ok := w.sent[t]
	if !ok {
		return
	}
	delete(w.sent, t)
	w.took(time.Since(at))
}

func (w *window) took(d time.Duration) {
	// Forget the best now and then, in case the route has changed.
	if w.seen++; w.best == 0 || d < w.best || w.seen > 600 {
		w.best, w.seen = d, 0
	}
	if w.acks++; w.acks < w.size {
		return // wait for the last change to show
	}
	w.acks = 0
	switch {
	case d > w.best+w.best/2+8*time.Millisecond:
		w.size = max(w.size-1, minWindow)
	case w.short && d < w.best+w.best/4+4*time.Millisecond:
		w.size = min(w.size+1, maxWindow)
		w.short = false
	}
}
