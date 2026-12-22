package video

import (
	"bytes"
	"encoding/binary"
	"errors"
	"sync"
	"unsafe"

	"github.com/0xdsqr/gesso/objc"
)

var (
	errDropped = errors.New("video: the encoder dropped a frame")
	errNoKey   = errors.New("video: no frame to start from yet")
	errConfig  = errors.New("video: malformed parameter sets")
)

// decoder turns packets back into pictures with the media engine.
type decoder struct {
	a       *api
	mu      sync.Mutex
	config  []byte
	format  objc.ID
	session objc.ID
	cb      objc.Func
}

// newDecoder returns a decoder that calls out with each picture, a
// CVPixelBuffer valid during the call, on a thread of the system's.
func newDecoder(out func(buffer objc.ID, time int64, err error)) *decoder {
	return &decoder{a: load1(), cb: objc.NewFunc(func(m *objc.Msg) {
		m.Uintptr()
		m.Uintptr()
		code, _, buffer := status(m.Int32()), m.Uint32(), m.ID()
		t := objc.Arg[cmTime](m).nanoseconds()
		if code == 0 && buffer == 0 {
			code = -1
		}
		out(buffer, t, code.err("decompress"))
	})}
}

func (d *decoder) decode(p Packet) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.cb == 0 {
		return errClosed
	}
	if len(p.Data) == 0 {
		return nil
	}
	if p.Key() && !bytes.Equal(p.Config, d.config) {
		var err error
		pool(func() { err = d.open(p.Config) })
		if err != nil {
			return err
		}
	}
	if d.session == 0 {
		return errNoKey
	}
	a, n := d.a, uint(len(p.Data))
	var data, sample objc.ID
	const assureMemoryNow = uint32(1)
	if code := objc.Call[int32](a.blockCreate, uintptr(0), uintptr(0), n, uintptr(0), uintptr(0), uint(0), n, assureMemoryNow, objc.ToC(unsafe.Pointer(&data))); code != 0 {
		return status(code).err("make room for a frame")
	}
	defer a.release.Call(data)
	if code := objc.Call[int32](a.blockReplace, objc.ToC(unsafe.Pointer(&p.Data[0])), data, uint(0), n); code != 0 {
		return status(code).err("copy a frame")
	}
	timing := [3]cmTime{{}, at(p.Time), {}} // duration, when to show it, when to decode it
	if code := objc.Call[int32](a.sampleReady, uintptr(0), data, d.format, 1, 1, objc.ToC(unsafe.Pointer(&timing)), 1, objc.ToC(unsafe.Pointer(&n)), objc.ToC(unsafe.Pointer(&sample))); code != 0 {
		return status(code).err("describe a frame")
	}
	defer a.release.Call(sample)
	const asynchronous, realTime = 1 << 0, 1 << 2
	return status(objc.Call[int32](a.decompressionDecode, d.session, sample, uint32(asynchronous|realTime), uintptr(0), uintptr(0))).err("decompress")
}

func (d *decoder) open(config []byte) error {
	d.end()
	a := d.a
	sets, err := splitConfig(config)
	if err != nil {
		return err
	}
	// The sets have to stay put while C reads the array of pointers to them.
	all := objc.Class("NSData").Send(objc.Sel("dataWithBytes:length:"), objc.ToC(unsafe.Pointer(&config[0])), uint(len(config)))
	base := uintptr(all.Send(objc.Sel("bytes")))
	ptrs, sizes := make([]uintptr, len(sets)), make([]uint, len(sets))
	for i, s := range sets {
		ptrs[i], sizes[i] = base+uintptr(s[0]), uint(s[1])
	}
	var format, session objc.ID
	if code := objc.Call[int32](a.hevcFormat, uintptr(0), uint(len(sets)), objc.ToC(unsafe.Pointer(&ptrs[0])), objc.ToC(unsafe.Pointer(&sizes[0])),
		int32(4), uintptr(0), objc.ToC(unsafe.Pointer(&format))); code != 0 {
		return status(code).err("read the parameter sets")
	}
	d.format = format
	spec := dict(a.vt.constant("kVTVideoDecoderSpecification_RequireHardwareAcceleratedVideoDecoder"), a.yes)
	// Left as the decoder makes them, pictures take half as long, and the
	// window server draws them just as well.
	want := dict(
		a.cv.constant("kCVPixelBufferPixelFormatTypeKey"), number(int(fourCC("420v"))),
		a.cv.constant("kCVPixelBufferIOSurfacePropertiesKey"), dict(),
	)
	record := [2]uintptr{uintptr(d.cb), 0}
	if code := objc.Call[int32](a.decompressionCreate, uintptr(0), format, spec, want, objc.ToC(unsafe.Pointer(&record)), objc.ToC(unsafe.Pointer(&session))); code != 0 {
		return status(code).err("start the decoder")
	}
	d.session = session
	_ = objc.Call[int32](a.setProperty, session, a.vt.constant("kVTDecompressionPropertyKey_RealTime"), a.yes)
	d.config = bytes.Clone(config)
	return nil
}

// splitConfig returns where each parameter set begins and its length.
func splitConfig(b []byte) ([][2]int, error) {
	var out [][2]int
	for i := 0; i < len(b); {
		if len(b)-i < 4 {
			return nil, errConfig
		}
		n := int(binary.BigEndian.Uint32(b[i:]))
		if i += 4; n == 0 || n > len(b)-i {
			return nil, errConfig
		}
		out = append(out, [2]int{i, n})
		i += n
	}
	if len(out) == 0 {
		return nil, errConfig
	}
	return out, nil
}

// end finishes what is being decoded and lets the session go.
func (d *decoder) end() {
	if d.session != 0 {
		d.a.decompressionWait.Call(d.session)
		d.a.decompressionInvalidate.Call(d.session)
		d.a.release.Call(d.session)
	}
	if d.format != 0 {
		d.a.release.Call(d.format)
	}
	d.session, d.format, d.config = 0, 0, nil
}

func (d *decoder) close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.end()
	if d.cb != 0 {
		d.cb.Free()
		d.cb = 0
	}
}
