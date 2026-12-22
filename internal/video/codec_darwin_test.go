package video

import (
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/0xdsqr/gesso/objc"
)

// page returns a picture that looks like a page of text scrolled by some
// lines: small dark marks on white.
func page(t testing.TB, w, h, scroll int) objc.ID {
	a := load1()
	var b objc.ID
	pool(func() {
		attrs := dict(a.cv.constant("kCVPixelBufferIOSurfacePropertiesKey"), dict())
		if code := objc.Call[int32](a.cv.fn("CVPixelBufferCreate"), uintptr(0), uint(w), uint(h), fourCC("420v"), attrs, objc.ToC(unsafe.Pointer(&b))); code != 0 {
			t.Fatal("no pixel buffer:", code)
		}
	})
	a.cv.fn("CVPixelBufferLockBaseAddress").Call(b, uint64(0))
	defer a.cv.fn("CVPixelBufferUnlockBaseAddress").Call(b, uint64(0))
	for plane := range 2 {
		base := a.cv.fn("CVPixelBufferGetBaseAddressOfPlane").Call(b, uint(plane))
		stride := int(a.cv.fn("CVPixelBufferGetBytesPerRowOfPlane").Call(b, uint(plane)))
		rows := h
		if plane == 1 {
			rows = h / 2
		}
		px := bytesAt(base, stride*rows)
		for y := range rows {
			row := px[y*stride:][:w]
			for x := range row {
				v := byte(235)
				if plane == 1 {
					v = 128
				} else if yy := y + scroll; yy%32 < 20 && (x/3*7919+yy/3*104729+yy/32*31)%5 < 2 && x/14%7 != 0 {
					v = 30
				}
				row[x] = v
			}
		}
	}
	t.Cleanup(func() { a.release.Call(b) })
	return b
}

func TestRoundTrip(t *testing.T) {
	const w, h, frames = 1280, 720, 10
	a := load1()
	type pic struct {
		w, h int
		time int64
	}
	pics := make(chan pic, frames)
	d := newDecoder(func(b objc.ID, at int64, err error) {
		if err != nil {
			t.Error(err)
			return
		}
		pics <- pic{int(a.bufferWidth.Call(b)), int(a.bufferHeight.Call(b)), at}
	})
	defer d.close()
	keys := 0
	e, err := newEncoder(encoderOptions{Width: w, Height: h, Rate: 60, Bits: 20e6}, func(p Packet, err error) {
		if err != nil {
			t.Error(err)
			return
		}
		if p.Key() {
			keys++
		}
		if err := d.decode(p); err != nil {
			t.Error(err)
		}
	})
	if err != nil {
		t.Skip("no hardware encoder, as in a virtual machine:", err)
	}
	defer e.close()
	for i := range frames {
		if err := e.encode(page(t, w, h, i*4), int64(i+1)*16_666_667, i == 5); err != nil {
			t.Fatal(err)
		}
		select {
		case p := <-pics:
			if want := (pic{w, h, int64(i+1) * 16_666_667}); p != want {
				t.Errorf("frame %d came back as %+v, want %+v", i, p, want)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("frame %d never came back", i)
		}
	}
	if keys != 2 {
		t.Errorf("%d frames stand alone, want the first and the one asked for", keys)
	}
}

func TestSplitConfig(t *testing.T) {
	for _, bad := range [][]byte{nil, {0}, {0, 0, 0, 0}, {0, 0, 0, 2, 1}, {0xff, 0xff, 0xff, 0xff, 1}} {
		if _, err := splitConfig(bad); err == nil {
			t.Errorf("%v was accepted", bad)
		}
	}
}

// BenchmarkDelay scrolls a page of text and reports how long frames spend in
// the encoder and decoder.
func BenchmarkDelay(b *testing.B) {
	for _, s := range []struct{ w, h, rate int }{{1920, 1080, 60}, {3024, 1968, 60}, {3024, 1968, 120}, {3840, 2160, 60}, {5120, 2880, 60}} {
		b.Run(fmt.Sprintf("%dx%d@%d", s.w, s.h, s.rate), func(b *testing.B) {
			pages := make([]objc.ID, 8)
			for i := range pages {
				pages[i] = page(b, s.w, s.h, i*6)
			}
			var mu sync.Mutex
			sent, coded := map[int64]time.Time{}, map[int64]time.Time{}
			var enc, dec, all []time.Duration
			size, dropped := 0, 0
			d := newDecoder(func(_ objc.ID, at int64, err error) {
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					b.Error(err)
				}
				dec, all = append(dec, time.Since(coded[at])), append(all, time.Since(sent[at]))
			})
			defer d.close()
			e, err := newEncoder(encoderOptions{Width: s.w, Height: s.h, Rate: s.rate, Bits: 40e6}, func(p Packet, err error) {
				mu.Lock()
				if err != nil {
					dropped++
					mu.Unlock()
					return
				}
				enc, size = append(enc, time.Since(sent[p.Time])), size+len(p.Data)
				coded[p.Time] = time.Now()
				mu.Unlock()
				if err := d.decode(p); err != nil {
					b.Error(err)
				}
			})
			if err != nil {
				b.Fatal(err)
			}
			defer e.close()
			tick := time.NewTicker(time.Second / time.Duration(s.rate))
			defer tick.Stop()
			const n = 180
			b.ResetTimer()
			for i := range n {
				<-tick.C
				at := int64(i+1) * nanoscale / int64(s.rate)
				mu.Lock()
				sent[at] = time.Now()
				mu.Unlock()
				if err := e.encode(pages[i%len(pages)], at, false); err != nil {
					b.Fatal(err)
				}
			}
			time.Sleep(200 * time.Millisecond)
			b.StopTimer()
			mu.Lock()
			defer mu.Unlock()
			ms := func(d []time.Duration, q float64) float64 {
				if len(d) == 0 {
					return -1
				}
				slices.Sort(d)
				return d[int(q*float64(len(d)-1))].Seconds() * 1000
			}
			b.ReportMetric(0, "ns/op")
			b.ReportMetric(ms(enc, .5), "enc-ms")
			b.ReportMetric(ms(dec, .5), "dec-ms")
			b.ReportMetric(ms(all, .5), "all-p50-ms")
			b.ReportMetric(ms(all, .95), "all-p95-ms")
			b.ReportMetric(float64(dropped), "dropped")
			b.ReportMetric(float64(size)*8*float64(s.rate)/n/1e6, "Mbit/s")
		})
	}
}
