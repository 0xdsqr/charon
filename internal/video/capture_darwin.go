package video

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/0xdsqr/gesso/objc"
)

var (
	// ErrNotAllowed means macOS has not been told to let Charon see the screen.
	ErrNotAllowed = errors.New("macOS has not given Charon permission to record this Mac's screen")
	// ErrNoScreen means there is no desktop to show.
	ErrNoScreen = errors.New("no one is logged in to that Mac's desktop")
	errStopped  = errors.New("video: the screen stopped being captured")
)

// Size is a screen as it is sent. The pictures may be a little larger than
// what they show, which is in their top left corner.
type Size struct {
	Width         int `json:"width"` // of what is shown
	Height        int `json:"height"`
	PictureWidth  int `json:"pictureWidth"`
	PictureHeight int `json:"pictureHeight"`
}

// Valid reports whether s could be a screen.
func (s Size) Valid() bool {
	const most = 16384
	return s.Width > 0 && s.Height > 0 && s.Width <= s.PictureWidth && s.Height <= s.PictureHeight && s.PictureWidth <= most && s.PictureHeight <= most
}

// captureAPI is what capturing needs beyond [api]. It is loaded only on the
// Mac being shown.
type captureAPI struct {
	sc, cg framework
	status objc.ID
	queue  uintptr
}

var loadCapture = sync.OnceValue(func() *captureAPI {
	c := &captureAPI{sc: load("ScreenCaptureKit"), cg: load("CoreGraphics")}
	c.status = c.sc.constant("SCStreamFrameInfoStatus")
	sys, err := objc.Load("/usr/lib/libSystem.B.dylib")
	if err != nil {
		panic(err)
	}
	label := []byte("dev.dsqr.charon.capture\x00")
	f := framework{sys}
	// Ahead of everything but what the person at the Mac is touching.
	const userInteractive = uint32(0x21)
	attr := f.fn("dispatch_queue_attr_make_with_qos_class").Call(uintptr(0), userInteractive, int32(0))
	c.queue = f.fn("dispatch_queue_create").Call(objc.ToC(unsafe.Pointer(&label[0])), attr)
	return c
})

// Allowed reports whether macOS lets this program see the screen.
func Allowed() bool { return objc.Call[bool](loadCapture().cg.fn("CGPreflightScreenCaptureAccess")) }

// AskAllowed has macOS ask the person at this Mac to let the program see the
// screen, if it has not asked before.
func AskAllowed() { objc.Call[bool](loadCapture().cg.fn("CGRequestScreenCaptureAccess")) }

// AskControl has macOS ask the person at this Mac to let the program use the
// mouse and keyboard, if it may not already.
func AskControl() {
	cg := loadCapture().cg
	if !objc.Call[bool](cg.fn("CGPreflightPostEventAccess")) {
		objc.Call[bool](cg.fn("CGRequestPostEventAccess"))
	}
}

// InSession reports whether this program runs in a desktop session, rather
// than from boot or a remote login.
func InSession() bool {
	d := loadCapture().cg.fn("CGSessionCopyCurrentDictionary").Call()
	if d != 0 {
		load1().release.Call(d)
	}
	return d != 0
}

// capture is a screen being watched.
type capture struct {
	size   Size
	rate   int
	stream objc.ID
	output objc.ID
}

// outputs are the captures under way, by the object that receives their
// frames. A class can only be made once, so its methods look here.
var outputs struct {
	sync.RWMutex
	m map[objc.ID]*receiver
}

type receiver struct {
	frame   func(buffer objc.ID, time int64)
	stopped func(error)
	dead    atomic.Bool
}

func receiverFor(id objc.ID) *receiver {
	outputs.RLock()
	defer outputs.RUnlock()
	return outputs.m[id]
}

var outputClass = sync.OnceValue(func() objc.ID {
	a, c := load1(), loadCapture()
	cls, err := objc.NewClass("CharonCapture", objc.Class("NSObject"), []string{"SCStreamOutput", "SCStreamDelegate"}, []objc.Method{
		{Name: "stream:didOutputSampleBuffer:ofType:", Sig: "v@:@@q", Fn: func(self objc.ID, m *objc.Msg) {
			m.ID()
			sample := m.ID()
			r := receiverFor(self)
			if r == nil || r.dead.Load() {
				return
			}
			// Most of the time nothing has changed, and there is no picture.
			const complete, started = 0, 4
			info := objc.ID(a.sampleAttachments.Call(sample, false)).Send(objc.Sel("firstObject"))
			if s := info.Send(objc.Sel("objectForKey:"), c.status); s != 0 {
				if v := s.Int(objc.Sel("integerValue")); v != complete && v != started {
					return
				}
			}
			if buffer := objc.ID(a.sampleImage.Call(sample)); buffer != 0 {
				r.frame(buffer, objc.Call[cmTime](a.sampleTime, sample).nanoseconds())
			}
		}},
		{Name: "stream:didStopWithError:", Sig: "v@:@@", Fn: func(self objc.ID, m *objc.Msg) {
			m.ID()
			err := nsError(m.ID())
			if r := receiverFor(self); r != nil && !r.dead.Load() {
				r.stopped(err)
			}
		}},
	})
	if err != nil {
		panic(err)
	}
	return cls
})

func nsError(e objc.ID) error {
	if e == 0 {
		return errStopped
	}
	const declined = -3801
	if e.Int(objc.Sel("code")) == declined {
		return ErrNotAllowed
	}
	return fmt.Errorf("video: %s", objc.GoString(uintptr(e.Send(objc.Sel("localizedDescription")).Send(objc.Sel("UTF8String")))))
}

// startCapture watches the main screen. It calls frame with each new
// picture, a CVPixelBuffer valid during the call, when it was taken, and
// stopped at most once, if the system ends it. Charon's own windows are left
// out when hide is set: a window showing the screen it is on would show
// itself for ever.
func startCapture(ctx context.Context, hide bool, frame func(buffer objc.ID, time int64), stopped func(error)) (*capture, error) {
	if !Allowed() {
		return nil, ErrNotAllowed
	}
	content, err := shareable(ctx)
	if err != nil {
		return nil, err
	}
	defer load1().release.Call(content)
	c := &capture{}
	pool(func() { err = c.open(content, hide, &receiver{frame: frame, stopped: stopped}) })
	if err != nil {
		c.stop()
		return nil, err
	}
	started := make(chan error, 1)
	done := objc.NewBlock(func(m *objc.Msg) {
		if e := m.ID(); e != 0 {
			started <- nsError(e)
			return
		}
		started <- nil
	})
	c.stream.Send(objc.Sel("startCaptureWithCompletionHandler:"), done)
	select {
	case err = <-started:
		done.Free()
	case <-ctx.Done():
		err = ctx.Err() // the block is still wanted, so let it leak
	}
	if err != nil {
		c.stop()
		return nil, err
	}
	return c, nil
}

// shareable asks the system what there is to capture. The caller releases it.
func shareable(ctx context.Context) (objc.ID, error) {
	loadCapture()
	type answer struct {
		content objc.ID
		err     error
	}
	got := make(chan answer, 1)
	block := objc.NewBlock(func(m *objc.Msg) {
		content, e := m.ID(), m.ID()
		if content == 0 {
			got <- answer{err: nsError(e)}
			return
		}
		got <- answer{content: content.Send(objc.Sel("retain"))}
	})
	objc.Class("SCShareableContent").Send(objc.Sel("getShareableContentExcludingDesktopWindows:onScreenWindowsOnly:completionHandler:"), false, false, block)
	select {
	case a := <-got:
		block.Free()
		return a.content, a.err
	case <-ctx.Done():
		return 0, ctx.Err()
	}
}

func (c *capture) open(content objc.ID, hide bool, r *receiver) error {
	k := loadCapture()
	main := objc.Call[uint32](k.cg.fn("CGMainDisplayID"))
	displays := content.Send(objc.Sel("displays"))
	var display objc.ID
	for i := range displays.Uint(objc.Sel("count")) {
		d := displays.Send(objc.Sel("objectAtIndex:"), i)
		if display == 0 || objc.Send[uint32](d, objc.Sel("displayID")) == main {
			display = d
		}
	}
	if display == 0 {
		return ErrNoScreen
	}
	hidden := objc.Class("NSMutableArray").Send(objc.Sel("array"))
	if hide {
		apps := content.Send(objc.Sel("applications"))
		for i := range apps.Uint(objc.Sel("count")) {
			if app := apps.Send(objc.Sel("objectAtIndex:"), i); objc.Send[int32](app, objc.Sel("processID")) == int32(os.Getpid()) {
				hidden.Send(objc.Sel("addObject:"), app)
			}
		}
	}
	c.size, c.rate = displaySize(k, objc.Send[uint32](display, objc.Sel("displayID")))
	if !c.size.Valid() {
		return ErrNoScreen
	}

	filter := objc.Class("SCContentFilter").Send(objc.Sel("alloc")).Send(objc.Sel("initWithDisplay:excludingApplications:exceptingWindows:"),
		display, hidden, objc.Class("NSArray").Send(objc.Sel("array")))
	defer filter.Send(objc.Sel("release"))
	conf := objc.Class("SCStreamConfiguration").Send(objc.Sel("alloc")).Send(objc.Sel("init"))
	defer conf.Send(objc.Sel("release"))
	conf.Send(objc.Sel("setWidth:"), uint(c.size.PictureWidth))
	conf.Send(objc.Sel("setHeight:"), uint(c.size.PictureHeight))
	conf.Send(objc.Sel("setDestinationRect:"), objc.Rect{W: float64(c.size.Width), H: float64(c.size.Height)})
	conf.Send(objc.Sel("setMinimumFrameInterval:"), cmTime{Value: 1, Timescale: int32(c.rate), Flags: 1})
	conf.Send(objc.Sel("setPixelFormat:"), fourCC("420v")) // what the encoder takes, so that nothing converts it
	conf.Send(objc.Sel("setColorMatrix:"), k.cg.constant("kCGDisplayStreamYCbCrMatrix_ITU_R_709_2"))
	conf.Send(objc.Sel("setColorSpaceName:"), k.cg.constant("kCGColorSpaceSRGB"))
	// One on its way to the encoder, one waiting, one kept to sharpen later,
	// and room for the system to draw the next.
	conf.Send(objc.Sel("setQueueDepth:"), 6)
	conf.Send(objc.Sel("setShowsCursor:"), true)

	c.output = outputClass().Send(objc.Sel("alloc")).Send(objc.Sel("init"))
	outputs.Lock()
	if outputs.m == nil {
		outputs.m = map[objc.ID]*receiver{}
	}
	outputs.m[c.output] = r
	outputs.Unlock()
	c.stream = objc.Class("SCStream").Send(objc.Sel("alloc")).Send(objc.Sel("initWithFilter:configuration:delegate:"), filter, conf, c.output)
	var e objc.ID
	const screen = 0
	if !c.stream.Bool(objc.Sel("addStreamOutput:type:sampleHandlerQueue:error:"), c.output, screen, k.queue, objc.ToC(unsafe.Pointer(&e))) {
		return nsError(e)
	}
	return nil
}

// displaySize returns a display's size in real pixels, and how many times a
// second it is drawn.
func displaySize(k *captureAPI, id uint32) (Size, int) {
	mode := k.cg.fn("CGDisplayCopyDisplayMode").Call(id)
	if mode == 0 {
		return Size{}, 0
	}
	defer k.cg.fn("CGDisplayModeRelease").Call(mode)
	w, h := int(k.cg.fn("CGDisplayModeGetPixelWidth").Call(mode)), int(k.cg.fn("CGDisplayModeGetPixelHeight").Call(mode))
	rate := int(objc.Call[float64](k.cg.fn("CGDisplayModeGetRefreshRate"), mode) + .5)
	if rate < 24 {
		rate = 60 // some displays do not say
	}
	return Size{Width: w, Height: h, PictureWidth: padded(w), PictureHeight: padded(h)}, min(rate, 120)
}

func (c *capture) stop() {
	if c.output != 0 {
		outputs.Lock()
		if r := outputs.m[c.output]; r != nil {
			r.dead.Store(true)
		}
		delete(outputs.m, c.output)
		outputs.Unlock()
	}
	if c.stream != 0 {
		stopped := make(chan struct{})
		done := objc.NewBlock(func(*objc.Msg) { close(stopped) })
		c.stream.Send(objc.Sel("stopCaptureWithCompletionHandler:"), done)
		select {
		case <-stopped:
			done.Free()
		case <-time.After(2 * time.Second): // the block is still wanted, so let it leak
		}
		c.stream.Send(objc.Sel("release"))
	}
	if c.output != 0 {
		c.output.Send(objc.Sel("release"))
	}
	c.stream, c.output = 0, 0
}
