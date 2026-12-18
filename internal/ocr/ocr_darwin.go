//go:build darwin

package ocr

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

var (
	loadOnce sync.Once
	loadErr  error
)

func loadVision() error {
	loadOnce.Do(func() {
		for _, path := range []string{
			"/System/Library/Frameworks/Foundation.framework/Foundation",
			"/System/Library/Frameworks/Vision.framework/Vision",
		} {
			if _, err := purego.Dlopen(path, purego.RTLD_GLOBAL|purego.RTLD_NOW); err != nil {
				loadErr = fmt.Errorf("ocr: load %s: %w", path, err)
				return
			}
		}
		if objc.GetClass("VNRecognizeTextRequest") == 0 || objc.GetClass("VNImageRequestHandler") == 0 {
			loadErr = errors.New("ocr: Vision framework is unavailable")
		}
	})
	return loadErr
}

var selCache sync.Map

func sel(name string) objc.SEL {
	if v, ok := selCache.Load(name); ok {
		return v.(objc.SEL)
	}
	s := objc.RegisterName(name)
	selCache.Store(name, s)
	return s
}

func class(name string) objc.ID { return objc.ID(objc.GetClass(name)) }

func nsString(s string) objc.ID {
	b := append([]byte(s), 0)
	id := objc.Send[objc.ID](class("NSString"), sel("stringWithUTF8String:"), unsafe.Pointer(&b[0]))
	runtime.KeepAlive(b)
	return id
}

func cptr(a uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&a)) }

func goString(id objc.ID) string {
	if id == 0 {
		return ""
	}
	p := uintptr(objc.Send[uintptr](id, sel("UTF8String")))
	if p == 0 {
		return ""
	}
	n := 0
	for *(*byte)(unsafe.Add(cptr(p), n)) != 0 {
		n++
		if n > 1<<20 {
			return ""
		}
	}
	return string(unsafe.Slice((*byte)(cptr(p)), n))
}

func recognize(img image.Image, languages []string) (text string, err error) {
	if img == nil || img.Bounds().Empty() {
		return "", nil
	}
	if err := loadVision(); err != nil {
		return "", err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := objc.Send[objc.ID](objc.Send[objc.ID](class("NSAutoreleasePool"), sel("alloc")), sel("init"))
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("ocr: %v", r)
		}
		if pool != 0 {
			objc.Send[objc.ID](pool, sel("drain"))
		}
	}()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		return "", err
	}
	var data objc.ID
	if len(buf.Bytes()) > 0 {
		data = objc.Send[objc.ID](class("NSData"), sel("dataWithBytes:length:"), unsafe.Pointer(&buf.Bytes()[0]), uintptr(buf.Len()))
	}
	if data == 0 {
		return "", errors.New("ocr: image could not be encoded")
	}
	req := objc.Send[objc.ID](objc.Send[objc.ID](class("VNRecognizeTextRequest"), sel("alloc")), sel("init"))
	if req == 0 {
		return "", errors.New("ocr: cannot create VNRecognizeTextRequest")
	}
	objc.Send[objc.ID](req, sel("setRecognitionLevel:"), int(0)) // accurate
	objc.Send[objc.ID](req, sel("setUsesLanguageCorrection:"), true)
	if len(languages) > 0 {
		langs := objc.Send[objc.ID](class("NSMutableArray"), sel("array"))
		for _, lang := range languages {
			if lang == "" {
				continue
			}
			objc.Send[objc.ID](langs, sel("addObject:"), nsString(lang))
		}
		if langs != 0 {
			objc.Send[objc.ID](req, sel("setRecognitionLanguages:"), langs)
		}
	}
	handler := objc.Send[objc.ID](objc.Send[objc.ID](class("VNImageRequestHandler"), sel("alloc")),
		sel("initWithData:options:"), data, objc.Send[objc.ID](class("NSDictionary"), sel("dictionary")))
	if handler == 0 {
		return "", errors.New("ocr: cannot create VNImageRequestHandler")
	}
	reqs := objc.Send[objc.ID](class("NSArray"), sel("arrayWithObject:"), req)
	if !objc.Send[bool](handler, sel("performRequests:error:"), reqs, uintptr(0)) {
		return "", errors.New("ocr: Vision recognized no text")
	}
	results := objc.Send[objc.ID](req, sel("results"))
	if results == 0 {
		return "", nil
	}
	count := int(objc.Send[uintptr](results, sel("count")))
	var out bytes.Buffer
	for i := 0; i < count; i++ {
		obs := objc.Send[objc.ID](results, sel("objectAtIndex:"), uintptr(i))
		if obs == 0 {
			continue
		}
		cands := objc.Send[objc.ID](obs, sel("topCandidates:"), uintptr(1))
		if cands == 0 || objc.Send[uintptr](cands, sel("count")) == 0 {
			continue
		}
		best := objc.Send[objc.ID](cands, sel("firstObject"))
		line := goString(objc.Send[objc.ID](best, sel("string")))
		if line == "" {
			continue
		}
		if out.Len() > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(line)
	}
	return out.String(), nil
}
