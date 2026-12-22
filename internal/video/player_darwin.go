package video

import (
	"sync"

	"github.com/0xdsqr/gesso/geom"
	"github.com/0xdsqr/gesso/objc"
)

// Player shows packets in a window, in a layer of its own over whatever the
// window draws. Each picture goes from the media engine straight to the
// window server, which scales it on the GPU, so showing one does not involve
// the window or the main thread at all.
type Player struct {
	a     *api
	dec   *decoder
	shown func(time int64)
	bad   func(time int64)

	layer  objc.ID // on the main thread, but for its contents
	clip   objc.ID
	parent objc.ID

	mu     sync.Mutex
	recent [3]objc.ID // kept while the window server may still be drawing them
	size   Size
	closed bool
}

// NewPlayer returns a player in the content view of the app's first window.
// It calls shown after handing over each picture, and bad for one that could
// not be decoded, both on threads of the system's. Call it on the main
// thread.
func NewPlayer(shown, bad func(time int64)) *Player {
	p := &Player{a: load1(), shown: shown, bad: bad}
	load("QuartzCore")
	tx := objc.Class("CATransaction")
	pool(func() {
		win := objc.Class("NSApplication").Send(objc.Sel("sharedApplication")).Send(objc.Sel("windows")).Send(objc.Sel("firstObject"))
		p.parent = win.Send(objc.Sel("contentView"))
		tx.Send(objc.Sel("begin"))
		tx.Send(objc.Sel("setDisableActions:"), true)
		p.clip = objc.Class("CALayer").Send(objc.Sel("layer")).Send(objc.Sel("retain"))
		p.clip.Send(objc.Sel("setMasksToBounds:"), true)
		p.clip.Send(objc.Sel("setHidden:"), true)
		p.layer = objc.Class("CALayer").Send(objc.Sel("layer")).Send(objc.Sel("retain"))
		p.layer.Send(objc.Sel("setContentsGravity:"), nsString("resize"))
		p.layer.Send(objc.Sel("setOpaque:"), true)
		p.clip.Send(objc.Sel("addSublayer:"), p.layer)
		p.parent.Send(objc.Sel("layer")).Send(objc.Sel("addSublayer:"), p.clip)
		tx.Send(objc.Sel("commit"))
	})
	p.dec = newDecoder(p.show)
	return p
}

// show runs on the decoder's thread.
func (p *Player) show(buffer objc.ID, time int64, err error) {
	if err != nil {
		p.bad(time)
		return
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.a.retain.Call(buffer)
	old := p.recent[0]
	p.recent = [3]objc.ID{p.recent[1], p.recent[2], buffer}
	surface := objc.ID(p.a.bufferSurface.Call(buffer))
	pool(func() {
		tx := objc.Class("CATransaction")
		tx.Send(objc.Sel("begin"))
		tx.Send(objc.Sel("setDisableActions:"), true)
		p.layer.Send(objc.Sel("setContents:"), surface)
		tx.Send(objc.Sel("commit"))
		// Without a run loop on this thread, nothing else would send it on.
		tx.Send(objc.Sel("flush"))
	})
	p.mu.Unlock()
	if old != 0 {
		p.a.release.Call(old)
	}
	p.shown(time)
}

// Push decodes a packet and shows it. It returns before that is done.
func (p *Player) Push(k Packet) error { return p.dec.decode(k) }

// SetSize says what the pictures to come look like.
func (p *Player) SetSize(s Size) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.size = s
}

// Place fits the pictures into r, in points from the top left of the window.
// An empty r hides them. Call it on the main thread.
func (p *Player) Place(r geom.Rect) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	pool(func() {
		tx := objc.Class("CATransaction")
		tx.Send(objc.Sel("begin"))
		tx.Send(objc.Sel("setDisableActions:"), true)
		defer tx.Send(objc.Sel("commit"))
		hide := r.W <= 0 || r.H <= 0 || !p.size.Valid()
		p.clip.Send(objc.Sel("setHidden:"), hide)
		if hide {
			return
		}
		f := fit(r, p.size)
		flipped := p.parent.Bool(objc.Sel("isFlipped"))
		y := float64(f.Y)
		if !flipped {
			y = p.parent.Rect(objc.Sel("bounds")).H - float64(f.MaxY())
		}
		p.clip.Send(objc.Sel("setFrame:"), objc.Rect{X: float64(f.X), Y: y, W: float64(f.W), H: float64(f.H)})
		// The picture may have a few rows and columns more than the screen,
		// past the right and bottom edges, for the clip to cut off.
		w := float64(f.W) * float64(p.size.PictureWidth) / float64(p.size.Width)
		h := float64(f.H) * float64(p.size.PictureHeight) / float64(p.size.Height)
		top := 0.0
		if !flipped {
			top = float64(f.H) - h
		}
		p.layer.Send(objc.Sel("setFrame:"), objc.Rect{Y: top, W: w, H: h})
	})
}

// fit returns the largest part of r with the shape of the screen, centred.
func fit(r geom.Rect, s Size) geom.Rect {
	scale := min(r.W/float32(s.Width), r.H/float32(s.Height))
	w, h := float32(s.Width)*scale, float32(s.Height)*scale
	return geom.Rect{X: r.X + (r.W-w)/2, Y: r.Y + (r.H-h)/2, W: w, H: h}
}

// Close takes the pictures out of the window. Call it on the main thread.
func (p *Player) Close() {
	p.dec.close()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	p.closed = true
	p.clip.Send(objc.Sel("removeFromSuperlayer"))
	p.layer.Send(objc.Sel("release"))
	p.clip.Send(objc.Sel("release"))
	for _, b := range p.recent {
		if b != 0 {
			p.a.release.Call(b)
		}
	}
}
