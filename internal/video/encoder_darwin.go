package video

import (
	"encoding/binary"
	"sync"
	"unsafe"

	"github.com/0xdsqr/gesso/objc"
)

// encoderOptions are the size of the pictures and how to compress them.
type encoderOptions struct {
	// Width and Height should be multiples of [block]. The encoder pads other
	// sizes itself, which makes it several times slower.
	Width, Height int
	// Rate is how many frames a second to expect at most.
	Rate int
	// Bits is how many bits a second to use when everything moves.
	Bits int
}

// block is the size of the squares the encoder works in.
const block = 8

// padded rounds a length up to whole blocks.
func padded(n int) int { return (n + block - 1) / block * block }

// encoder compresses pictures with the media engine.
type encoder struct {
	a       *api
	out     func(Packet, error)
	mu      sync.Mutex // held while the session is used, so that close waits
	session objc.ID
	cb      objc.Func
}

// newEncoder returns an encoder that calls out with each frame, in order, on
// a thread of the system's.
func newEncoder(o encoderOptions, out func(Packet, error)) (*encoder, error) {
	a := load1()
	e := &encoder{a: a, out: out}
	e.cb = objc.NewFunc(func(m *objc.Msg) {
		m.Uintptr()
		at := int64(m.Uintptr()) // when the frame was captured, given with it
		code, flags, sample := status(m.Int32()), m.Uint32(), m.ID()
		const dropped = 1 << 1
		switch {
		case code != 0:
			out(Packet{Time: at}, code.err("compress"))
		case flags&dropped != 0 || sample == 0:
			out(Packet{Time: at}, errDropped)
		default:
			out(a.packet(sample))
		}
	})
	var err error
	pool(func() { err = e.open(o) })
	if err != nil {
		e.close()
		return nil, err
	}
	return e, nil
}

func (e *encoder) open(o encoderOptions) error {
	a, vt := e.a, e.a.vt
	// The encoder also has a low latency mode, but it is made for video calls:
	// on an M1 Pro it took 16 ms for a frame that takes 9.5 without it, and it
	// kept to a third of the bits it was given.
	spec := dict(vt.constant("kVTVideoEncoderSpecification_RequireHardwareAcceleratedVideoEncoder"), a.yes)
	var session objc.ID
	code := objc.Call[int32](a.compressionCreate, uintptr(0), int32(o.Width), int32(o.Height), fourCC("hvc1"),
		spec, uintptr(0), uintptr(0), e.cb, uintptr(0), objc.ToC(unsafe.Pointer(&session)))
	if code != 0 {
		return status(code).err("start the encoder")
	}
	e.session = session
	set := func(name string, v objc.ID) error {
		return status(objc.Call[int32](a.setProperty, session, vt.constant("kVTCompressionPropertyKey_"+name), v)).err("set " + name)
	}
	for _, p := range []struct {
		name string
		v    objc.ID
	}{
		{"RealTime", a.yes},
		{"AllowFrameReordering", a.no},
		{"ProfileLevel", vt.constant("kVTProfileLevel_HEVC_Main_AutoLevel")},
		{"ExpectedFrameRate", number(o.Rate)},
		{"AverageBitRate", number(o.Bits)},
		// A frame that stands alone is many times the size of the others, so
		// send one only when asked.
		{"MaxKeyFrameInterval", number(1 << 30)},
		{"ColorPrimaries", a.cv.constant("kCVImageBufferColorPrimaries_ITU_R_709_2")},
		{"TransferFunction", a.cv.constant("kCVImageBufferTransferFunction_sRGB")},
		{"YCbCrMatrix", a.cv.constant("kCVImageBufferYCbCrMatrix_ITU_R_709_2")},
	} {
		if err := set(p.name, p.v); err != nil {
			return err
		}
	}
	// Newer encoders can be told that speed matters more. Not all take it.
	_ = set("PrioritizeEncodingSpeedOverQuality", a.yes)
	return status(objc.Call[int32](a.compressionPrepare, session)).err("prepare the encoder")
}

// encode compresses a CVPixelBuffer captured at the given time. key asks for
// a frame that stands alone.
func (e *encoder) encode(buffer objc.ID, time int64, key bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.session == 0 {
		return errClosed
	}
	var code int32
	pool(func() {
		var props objc.ID
		if key {
			props = dict(e.a.vt.constant("kVTEncodeFrameOptionKey_ForceKeyFrame"), e.a.yes)
		}
		code = objc.Call[int32](e.a.compressionEncode, e.session, buffer, at(time), cmTime{}, props, uintptr(time), uintptr(0))
	})
	return status(code).err("compress")
}

func (e *encoder) close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.session != 0 {
		// Waits for calls under way, so the callback can go.
		e.a.compressionInvalidate.Call(e.session)
		e.a.release.Call(e.session)
		e.session = 0
	}
	if e.cb != 0 {
		e.cb.Free()
		e.cb = 0
	}
}

// packet copies a compressed CMSampleBuffer.
func (a *api) packet(sample objc.ID) (Packet, error) {
	p := Packet{Time: objc.Call[cmTime](a.sampleTime, sample).nanoseconds()}
	data := objc.ID(a.sampleData.Call(sample))
	if n := int(a.blockLength.Call(data)); n > 0 {
		p.Data = make([]byte, n)
		if code := objc.Call[int32](a.blockCopy, data, uint(0), uint(n), objc.ToC(unsafe.Pointer(&p.Data[0]))); code != 0 {
			return p, status(code).err("read a compressed frame")
		}
	}
	key := true
	if at := objc.ID(a.sampleAttachments.Call(sample, false)); at.Int(objc.Sel("count")) > 0 {
		key = !at.Send(objc.Sel("objectAtIndex:"), uint(0)).Send(objc.Sel("objectForKey:"), a.notSync).Bool(objc.Sel("boolValue"))
	}
	if !key {
		return p, nil
	}
	format := objc.ID(a.sampleFormat.Call(sample))
	for i, n := uint(0), uint(1); i < n; i++ {
		var ptr uintptr
		var size uint
		if code := objc.Call[int32](a.hevcParameterSet, format, i, objc.ToC(unsafe.Pointer(&ptr)), objc.ToC(unsafe.Pointer(&size)),
			objc.ToC(unsafe.Pointer(&n)), uintptr(0)); code != 0 {
			return p, status(code).err("read the parameter sets")
		}
		p.Config = binary.BigEndian.AppendUint32(p.Config, uint32(size))
		p.Config = append(p.Config, bytesAt(ptr, int(size))...)
	}
	return p, nil
}

// bytesAt returns the n bytes of C memory at p.
func bytesAt(p uintptr, n int) []byte {
	return unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&p))), n)
}
