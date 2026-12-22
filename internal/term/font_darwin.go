package term

import (
	"runtime"
	"unsafe"

	"github.com/0xdsqr/gesso/objc"
	"github.com/0xdsqr/gesso/text"
)

// Faces are what terminals draw with.
type Faces struct{ Regular, Bold, Italic, BoldItalic *text.Face }

// LoadFaces returns an installed font family, or the system's monospaced font
// if it is not there.
func LoadFaces(family string, size float32) Faces {
	var first string
	load := func(style string) *text.Font {
		if family == "" {
			return nil
		}
		path := fontPath(family, style)
		if path == "" || path == first { // of a file with several, only the first can be had
			return nil
		}
		if first == "" {
			first = path
		}
		f, err := text.Load(path)
		if err != nil {
			return nil
		}
		return f
	}
	regular := load("Regular")
	if regular == nil {
		m := text.SystemMono()
		return Faces{m.Face(size), m.Bold(size), m.Face(size), m.Bold(size)}
	}
	f := Faces{Regular: regular.Face(size), Bold: regular.Bold(size)}
	if b := load("Bold"); b != nil {
		f.Bold = b.Face(size)
	}
	f.Italic, f.BoldItalic = f.Regular, f.Bold
	if i := load("Italic"); i != nil {
		f.Italic = i.Face(size)
	}
	if i := load("Bold Italic"); i != nil {
		f.BoldItalic = i.Face(size)
	}
	return f
}

// fontPath is the file of a family's font in a style, or "".
func fontPath(family, style string) string {
	lib, err := objc.Load("/System/Library/Frameworks/CoreText.framework/CoreText")
	if err != nil {
		return ""
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := objc.Class("NSAutoreleasePool").Send(objc.Sel("new"))
	defer pool.Send(objc.Sel("drain"))
	str := func(s string) objc.ID {
		b := append([]byte(s), 0)
		return objc.Class("NSString").Send(objc.Sel("stringWithUTF8String:"), objc.ToC(unsafe.Pointer(&b[0])))
	}
	familyKey, err1 := lib.Constant("kCTFontFamilyNameAttribute")
	styleKey, err2 := lib.Constant("kCTFontStyleNameAttribute")
	urlKey, err3 := lib.Constant("kCTFontURLAttribute")
	create, err4 := lib.Symbol("CTFontDescriptorCreateWithAttributes")
	match, err5 := lib.Symbol("CTFontDescriptorCreateMatchingFontDescriptor")
	attribute, err6 := lib.Symbol("CTFontDescriptorCopyAttribute")
	for _, err := range []error{err1, err2, err3, err4, err5, err6} {
		if err != nil {
			return ""
		}
	}
	attrs := objc.Class("NSMutableDictionary").Send(objc.Sel("dictionary"))
	attrs.Send(objc.Sel("setObject:forKey:"), str(family), familyKey)
	attrs.Send(objc.Sel("setObject:forKey:"), str(style), styleKey)
	// Without this the nearest font of any family would do.
	must := objc.Class("NSMutableSet").Send(objc.Sel("setWithObject:"), familyKey)
	must.Send(objc.Sel("addObject:"), styleKey)
	want := objc.ID(create.Call(attrs))
	if want == 0 {
		return ""
	}
	defer want.Send(objc.Sel("release"))
	found := objc.ID(match.Call(want, must))
	if found == 0 {
		return ""
	}
	defer found.Send(objc.Sel("release"))
	// It settles for another style of the family.
	got := objc.ID(attribute.Call(found, styleKey))
	if got == 0 {
		return ""
	}
	defer got.Send(objc.Sel("release"))
	if !got.Bool(objc.Sel("isEqualToString:"), str(style)) {
		return ""
	}
	url := objc.ID(attribute.Call(found, urlKey))
	if url == 0 {
		return ""
	}
	defer url.Send(objc.Sel("release"))
	return objc.GoString(uintptr(url.Send(objc.Sel("path")).Send(objc.Sel("UTF8String"))))
}
