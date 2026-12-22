// Package video captures a Mac's screen, compresses it, and shows it on
// another, using the media hardware every Mac has.
//
// Pictures stay in IOSurfaces, memory shared between the window server, the
// media engine and the GPU, from capture to compression and from
// decompression to the display. Go only ever touches the compressed stream.
//
// Everything is tuned for delay rather than size: frames are never reordered
// or held back, and each comes out of the encoder before the next goes in.
package video

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/0xdsqr/gesso/objc"
)

// Packet is one compressed frame.
type Packet struct {
	// Time is when the frame was captured, in nanoseconds on the capturing
	// Mac's clock.
	Time int64
	// Config is what a decoder needs to start: the HEVC parameter sets, each
	// after its length as four bytes. Only frames that stand alone have it.
	Config []byte
	// Data is the frame, as HEVC units each after its length as four bytes.
	Data []byte
}

// Key reports whether the frame can be decoded without those before it.
func (p Packet) Key() bool { return len(p.Config) > 0 }

// cmTime is CMTime.
type cmTime struct {
	Value     int64
	Timescale int32
	Flags     uint32
	Epoch     int64
}

const nanoscale = 1_000_000_000

func at(ns int64) cmTime { return cmTime{Value: ns, Timescale: nanoscale, Flags: 1} }

func (t cmTime) nanoseconds() int64 {
	if t.Flags&1 == 0 || t.Timescale == 0 {
		return 0
	}
	if t.Timescale == nanoscale {
		return t.Value
	}
	return int64(float64(t.Value) / float64(t.Timescale) * nanoscale)
}

func fourCC(s string) uint32 {
	return uint32(s[0])<<24 | uint32(s[1])<<16 | uint32(s[2])<<8 | uint32(s[3])
}

// framework is a loaded framework. Its methods panic when something is
// missing, which would be a mistake here and not a state to handle: all of
// it has been in macOS since before the oldest version Charon runs on.
type framework struct{ lib objc.Lib }

func load(name string) framework {
	lib, err := objc.Load("/System/Library/Frameworks/" + name + ".framework/" + name)
	if err != nil {
		panic(err)
	}
	return framework{lib}
}

func (f framework) fn(name string) objc.Func {
	s, err := f.lib.Symbol(name)
	if err != nil {
		panic(err)
	}
	return s
}

func (f framework) constant(name string) objc.ID {
	id, err := f.lib.Constant(name)
	if err != nil {
		panic(err)
	}
	return id
}

// api is what we use of the frameworks.
type api struct {
	cf, cm, cv, vt framework

	retain, release objc.Func

	compressionCreate, compressionPrepare, compressionEncode, compressionInvalidate,
	decompressionCreate, decompressionDecode, decompressionInvalidate, decompressionWait,
	setProperty objc.Func

	hevcParameterSet, hevcFormat, sampleFormat, sampleData, sampleTime, sampleImage,
	sampleReady, sampleAttachments, blockCreate, blockReplace, blockCopy, blockLength objc.Func

	bufferWidth, bufferHeight, bufferSurface objc.Func

	notSync, yes, no objc.ID
}

var load1 = sync.OnceValue(func() *api {
	a := &api{cf: load("CoreFoundation"), cm: load("CoreMedia"), cv: load("CoreVideo"), vt: load("VideoToolbox")}
	a.retain, a.release = a.cf.fn("CFRetain"), a.cf.fn("CFRelease")
	a.compressionCreate = a.vt.fn("VTCompressionSessionCreate")
	a.compressionPrepare = a.vt.fn("VTCompressionSessionPrepareToEncodeFrames")
	a.compressionEncode = a.vt.fn("VTCompressionSessionEncodeFrame")
	a.compressionInvalidate = a.vt.fn("VTCompressionSessionInvalidate")
	a.decompressionCreate = a.vt.fn("VTDecompressionSessionCreate")
	a.decompressionDecode = a.vt.fn("VTDecompressionSessionDecodeFrame")
	a.decompressionInvalidate = a.vt.fn("VTDecompressionSessionInvalidate")
	a.decompressionWait = a.vt.fn("VTDecompressionSessionWaitForAsynchronousFrames")
	a.setProperty = a.vt.fn("VTSessionSetProperty")
	a.hevcParameterSet = a.cm.fn("CMVideoFormatDescriptionGetHEVCParameterSetAtIndex")
	a.hevcFormat = a.cm.fn("CMVideoFormatDescriptionCreateFromHEVCParameterSets")
	a.sampleFormat = a.cm.fn("CMSampleBufferGetFormatDescription")
	a.sampleData = a.cm.fn("CMSampleBufferGetDataBuffer")
	a.sampleTime = a.cm.fn("CMSampleBufferGetPresentationTimeStamp")
	a.sampleImage = a.cm.fn("CMSampleBufferGetImageBuffer")
	a.sampleReady = a.cm.fn("CMSampleBufferCreateReady")
	a.sampleAttachments = a.cm.fn("CMSampleBufferGetSampleAttachmentsArray")
	a.blockCreate = a.cm.fn("CMBlockBufferCreateWithMemoryBlock")
	a.blockReplace = a.cm.fn("CMBlockBufferReplaceDataBytes")
	a.blockCopy = a.cm.fn("CMBlockBufferCopyDataBytes")
	a.blockLength = a.cm.fn("CMBlockBufferGetDataLength")
	a.bufferWidth = a.cv.fn("CVPixelBufferGetWidth")
	a.bufferHeight = a.cv.fn("CVPixelBufferGetHeight")
	a.bufferSurface = a.cv.fn("CVPixelBufferGetIOSurface")
	a.notSync = a.cm.constant("kCMSampleAttachmentKey_NotSync")
	a.yes, a.no = a.cf.constant("kCFBooleanTrue"), a.cf.constant("kCFBooleanFalse")
	return a
})

// pool runs fn with somewhere for the objects it is lent to go.
func pool(fn func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	p := objc.Class("NSAutoreleasePool").Send(objc.Sel("alloc")).Send(objc.Sel("init"))
	defer p.Send(objc.Sel("drain"))
	fn()
}

func nsString(s string) objc.ID {
	b := append([]byte(s), 0)
	return objc.Class("NSString").Send(objc.Sel("stringWithUTF8String:"), objc.ToC(unsafe.Pointer(&b[0])))
}

func number(v int) objc.ID {
	return objc.Class("NSNumber").Send(objc.Sel("numberWithInteger:"), v)
}

// dict returns a dictionary of keys, each followed by its value.
func dict(kv ...objc.ID) objc.ID {
	d := objc.Class("NSMutableDictionary").Send(objc.Sel("dictionary"))
	for i := 0; i < len(kv); i += 2 {
		d.Send(objc.Sel("setObject:forKey:"), kv[i+1], kv[i])
	}
	return d
}

// status is an OSStatus, 0 when all went well.
type status int32

func (s status) err(what string) error {
	if s == 0 {
		return nil
	}
	return fmt.Errorf("video: %s: error %d", what, int32(s))
}

var errClosed = errors.New("video: closed")

// now is the time on the clock captures are stamped with.
var now = sync.OnceValue(func() func() int64 {
	a := load1()
	clock := a.cm.fn("CMClockGetHostTimeClock").Call()
	get := a.cm.fn("CMClockGetTime")
	return func() int64 { return objc.Call[cmTime](get, clock).nanoseconds() }
})

// Now returns the time on the clock that [Packet.Time] is from.
func Now() time.Duration { return time.Duration(now()()) }
