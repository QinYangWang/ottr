//go:build windows && (amd64 || arm64)

package ocr

import (
	"errors"
	"fmt"
	"image"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// Windows.Media.Ocr through the WinRT ABI. The interface GUIDs and vtable
// slots come from the Windows SDK metadata (windows-rs bindings); all calls
// are local loopback-free COM calls, so images never leave the machine.

type guid struct {
	data1 uint32
	data2 uint16
	data3 uint16
	data4 [8]byte
}

func makeGUID(d1 uint32, d2, d3 uint16, d4 [8]byte) guid { return guid{d1, d2, d3, d4} }

var (
	iidOcrEngineStatics      = makeGUID(0x5bffa85a, 0x3384, 0x3540, [8]byte{0x99, 0x40, 0x69, 0x91, 0x20, 0xd4, 0x28, 0xa8})
	iidSoftwareBitmapStatics = makeGUID(0xdf0385db, 0x672f, 0x4a9d, [8]byte{0x80, 0x6e, 0xc2, 0x44, 0x2f, 0x34, 0x3e, 0x86})
	iidCryptoBufferStatics   = makeGUID(0x320b7e22, 0x3cb0, 0x4cdf, [8]byte{0x86, 0x63, 0x1d, 0x28, 0x91, 0x00, 0x65, 0xeb})
	iidAsyncInfo             = makeGUID(0x00000036, 0x0000, 0x0000, [8]byte{0xc0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46})
)

var (
	combase = syscall.NewLazyDLL("combase.dll")
	roInit  = combase.NewProc("RoInitialize")
	roGetAF = combase.NewProc("RoGetActivationFactory")
	winStr  = combase.NewProc("WindowsCreateString")
	winBuf  = combase.NewProc("WindowsGetStringRawBuffer")
	winFree = combase.NewProc("WindowsDeleteString")
)

var winOnce sync.Once
var winErr error

func initWin() error {
	winOnce.Do(func() {
		r, _, _ := syscall.SyscallN(roInit.Addr(), 1) // RO_INIT_MULTITHREADED
		hr := int32(uint32(r))
		if hr < 0 && hr != -2147417850 { // RPC_E_CHANGED_MODE means another mode already initialized COM
			winErr = fmt.Errorf("ocr: RoInitialize failed (HRESULT %#08x)", uint32(r))
		}
	})
	return winErr
}

func cptr(a uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&a)) }

//go:uintptrescapes
func comCall(obj uintptr, idx int, args ...uintptr) uintptr {
	if obj == 0 {
		return 0x80004003 // E_POINTER
	}
	vtbl := *(*uintptr)(cptr(obj))
	fn := *(*uintptr)(unsafe.Add(cptr(vtbl), idx*int(unsafe.Sizeof(uintptr(0)))))
	var a [16]uintptr
	a[0] = obj
	n := copy(a[1:], args)
	r, _, _ := syscall.SyscallN(fn, a[:n+1]...)
	return r
}

func failed(hr uintptr) bool { return int32(uint32(hr)) < 0 }

func release(obj uintptr) {
	if obj != 0 {
		comCall(obj, 2)
	}
}

func hstring(s string) uintptr {
	var out uintptr
	if len(s) == 0 {
		return 0
	}
	u, err := syscall.UTF16FromString(s)
	if err != nil {
		return 0
	}
	r, _, _ := syscall.SyscallN(winStr.Addr(), uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&out)))
	runtime.KeepAlive(u)
	if failed(r) {
		return 0
	}
	return out
}

func freeHstring(h uintptr) {
	if h != 0 {
		syscall.SyscallN(winFree.Addr(), h)
	}
}

func goHstring(h uintptr) string {
	if h == 0 {
		return ""
	}
	var n uint32
	p, _, _ := syscall.SyscallN(winBuf.Addr(), h, uintptr(unsafe.Pointer(&n)))
	if p == 0 || n == 0 {
		return ""
	}
	return syscall.UTF16ToString(unsafe.Slice((*uint16)(cptr(p)), int(n)))
}

func activationFactory(class string, iid *guid) (uintptr, error) {
	h := hstring(class)
	defer freeHstring(h)
	if h == 0 {
		return 0, errors.New("ocr: WindowsCreateString failed")
	}
	var out uintptr
	r, _, _ := syscall.SyscallN(roGetAF.Addr(), h, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	if failed(r) || out == 0 {
		return 0, fmt.Errorf("ocr: activate %s failed (HRESULT %#08x)", class, uint32(r))
	}
	return out, nil
}

func recognize(img image.Image, _ []string) (string, error) {
	if img == nil || img.Bounds().Empty() {
		return "", nil
	}
	if runtime.GOOS != "windows" {
		return "", ErrUnsupported
	}
	if err := initWin(); err != nil {
		return "", err
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	pix := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, bl, a := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			off := (y*w + x) * 4
			pix[off], pix[off+1], pix[off+2], pix[off+3] = byte(bl>>8), byte(g>>8), byte(r>>8), byte(a>>8)
		}
	}

	cryptoFactory, err := activationFactory("Windows.Security.Cryptography.CryptographicBuffer", &iidCryptoBufferStatics)
	if err != nil {
		return "", err
	}
	defer release(cryptoFactory)
	var buffer uintptr
	if r := comCall(cryptoFactory, 9, uintptr(len(pix)), uintptr(unsafe.Pointer(&pix[0])), uintptr(unsafe.Pointer(&buffer))); failed(r) || buffer == 0 {
		return "", fmt.Errorf("ocr: CreateFromByteArray failed (HRESULT %#08x)", uint32(r))
	}
	defer release(buffer)

	bitmapFactory, err := activationFactory("Windows.Graphics.Imaging.SoftwareBitmap", &iidSoftwareBitmapStatics)
	if err != nil {
		return "", err
	}
	defer release(bitmapFactory)
	var bitmap uintptr
	if r := comCall(bitmapFactory, 9, buffer, 87 /* Bgra8 */, uintptr(w), uintptr(h), uintptr(unsafe.Pointer(&bitmap))); failed(r) || bitmap == 0 {
		return "", fmt.Errorf("ocr: CreateCopyFromBuffer failed (HRESULT %#08x)", uint32(r))
	}
	defer release(bitmap)

	engineFactory, err := activationFactory("Windows.Media.Ocr.OcrEngine", &iidOcrEngineStatics)
	if err != nil {
		return "", err
	}
	defer release(engineFactory)
	var engine uintptr
	if r := comCall(engineFactory, 10, uintptr(unsafe.Pointer(&engine))); failed(r) || engine == 0 {
		return "", errors.New("ocr: no Windows OCR language pack is installed")
	}
	defer release(engine)

	var async uintptr
	if r := comCall(engine, 6, bitmap, uintptr(unsafe.Pointer(&async))); failed(r) || async == 0 {
		return "", fmt.Errorf("ocr: RecognizeAsync failed (HRESULT %#08x)", uint32(r))
	}
	defer release(async)
	var info uintptr
	if r := comCall(async, 0, uintptr(unsafe.Pointer(&iidAsyncInfo)), uintptr(unsafe.Pointer(&info))); failed(r) || info == 0 {
		return "", fmt.Errorf("ocr: IAsyncOperation QueryInterface failed (HRESULT %#08x)", uint32(r))
	}
	defer release(info)
	deadline := time.Now().Add(5 * time.Second)
	for {
		var status int32
		if r := comCall(info, 7, uintptr(unsafe.Pointer(&status))); failed(r) {
			return "", fmt.Errorf("ocr: IAsyncInfo.Status failed (HRESULT %#08x)", uint32(r))
		}
		switch status {
		case 1: // Completed
		case 2:
			return "", errors.New("ocr: Windows OCR was canceled")
		case 3:
			return "", errors.New("ocr: Windows OCR failed")
		default:
			if time.Now().After(deadline) {
				return "", errors.New("ocr: Windows OCR timed out")
			}
			time.Sleep(5 * time.Millisecond)
			continue
		}
		break
	}

	var result uintptr
	if r := comCall(async, 8, uintptr(unsafe.Pointer(&result))); failed(r) || result == 0 {
		return "", fmt.Errorf("ocr: GetResults failed (HRESULT %#08x)", uint32(r))
	}
	defer release(result)
	var textH uintptr
	if r := comCall(result, 8, uintptr(unsafe.Pointer(&textH))); failed(r) {
		return "", fmt.Errorf("ocr: OcrResult.Text failed (HRESULT %#08x)", uint32(r))
	}
	defer freeHstring(textH)
	return goHstring(textH), nil
}
