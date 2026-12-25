#define INITGUID
#define COBJMACROS
#define WIDL_using_Windows_Foundation
#define WIDL_using_Windows_Graphics
#define WIDL_using_Windows_Graphics_DirectX
#define WIDL_using_Windows_Graphics_DirectX_Direct3D11
#define WIDL_using_Windows_Graphics_Capture
#include "wgc.h"

#include <windows.h>
#include <d3d11.h>
#include <dwmapi.h>
#include <dxgi.h>
#include <dxgi1_2.h>
#include <roapi.h>
#include <winstring.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "windows.graphics.capture.h"
#include "windows.graphics.capture.interop.h"
#include "windows.graphics.directx.h"
#include "windows.graphics.directx.direct3d11.h"

HRESULT WINAPI CreateDirect3D11DeviceFromDXGIDevice(IDXGIDevice *d, IInspectable **g);

static const GUID IID_DxgiAccess = {
	0xA9B3D012, 0x3DF2, 0x4EE3, {0xB8, 0xD1, 0x86, 0x95, 0xF4, 0x57, 0xD3, 0xC1}};

/* IClosable::Close is slot 6: three IUnknown and three IInspectable methods. */
typedef struct {
	void *query_interface, *add_ref, *release;
	void *get_iids, *get_class_name, *get_trust_level;
	HRESULT(STDMETHODCALLTYPE *close_method)(void *);
} ClosableVtbl;

/* IDirect3DDxgiInterfaceAccess::GetInterface is slot 3. */
typedef struct {
	void *query_interface, *add_ref, *release;
	HRESULT(STDMETHODCALLTYPE *get_interface)(void *, const GUID *, void **);
} AccessVtbl;

typedef struct Stream Stream;

typedef struct Handler {
	void *vtbl;
	LONG refs;
	Stream *stream;
} Handler;

struct Stream {
	CRITICAL_SECTION lock;
	int closing;

	__x_ABI_CWindows_CGraphics_CCapture_CIGraphicsCaptureItem *item;
	__x_ABI_CWindows_CGraphics_CCapture_CIDirect3D11CaptureFramePool *pool;
	__x_ABI_CWindows_CGraphics_CCapture_CIGraphicsCaptureSession *session;
	EventRegistrationToken token;
	Handler *handler;
	IInspectable *wrt_device;
	ID3D11Device *device;
	ID3D11DeviceContext *context;
	ID3D11Texture2D *staging;
	/* Shared texture for GPU preview presentation (native.Texture.PresentDXGI):
	 * a BGRA8 NT-handle texture with a keyed mutex on key 0, the frame copied
	 * into it on the same device. Retired handles stay open until close so a
	 * renderer still opening an earlier size is never handed a closed one. */
	ID3D11Texture2D *share_tex;
	HANDLE share_handle;
	int share_w, share_h;
	HANDLE *retired_handles;
	int retired_count;

	ottr_frame_cb fcb;
	ottr_tex_cb tcb;
	uintptr_t ctx;
	int width, height;
	int64_t min_frame_ns;
	int64_t last_frame_pts;
	int64_t last_preview_pts;
};

static void handler_free(Handler *h);

static HRESULT STDMETHODCALLTYPE h_qi(void *t, REFIID riid, void **ppv) {
	Handler *h = (Handler *)t;
	if (IsEqualIID(riid, &IID_IUnknown) || IsEqualIID(riid, &IID_IInspectable) ||
		IsEqualIID(riid, &IID_IAgileObject)) {
		*ppv = h;
		InterlockedIncrement(&h->refs);
		return S_OK;
	}
	*ppv = NULL;
	return E_NOINTERFACE;
}

static ULONG STDMETHODCALLTYPE h_addref(void *t) {
	return (ULONG)InterlockedIncrement(&((Handler *)t)->refs);
}

static ULONG STDMETHODCALLTYPE h_release(void *t) {
	Handler *h = (Handler *)t;
	ULONG left = (ULONG)InterlockedDecrement(&h->refs);
	if (left == 0) handler_free(h);
	return left;
}

static HRESULT STDMETHODCALLTYPE h_invoke(void *t,
	__x_ABI_CWindows_CGraphics_CCapture_CIDirect3D11CaptureFramePool *sender, IInspectable *args);

static __FITypedEventHandler_2_Windows__CGraphics__CCapture__CDirect3D11CaptureFramePool_IInspectableVtbl
	handler_vtbl = {(void *)h_qi, (void *)h_addref, (void *)h_release, (void *)h_invoke};

static void handler_free(Handler *h) { free(h); }

/* ---- helpers ---- */

static void set_err(char *err, int errlen, const char *what, HRESULT hr) {
	if (!err || errlen <= 0) return;
	snprintf(err, (size_t)errlen, "%s failed (0x%08lx)", what, (unsigned long)hr);
}

static void ensure_ro(void) {
	HRESULT hr = RoInitialize(RO_INIT_MULTITHREADED);
	(void)hr; /* S_FALSE or RPC_E_CHANGED_MODE: already in a partition */
}

static IInspectable *activation(const wchar_t *name) {
	HSTRING hs;
	IInspectable *f = NULL;
	if (FAILED(WindowsCreateString(name, (UINT32)wcslen(name), &hs))) return NULL;
	if (FAILED(RoGetActivationFactory(hs, &IID_IInspectable, (void **)&f))) f = NULL;
	WindowsDeleteString(hs);
	return f;
}

static void release(void *p) {
	if (p) ((IUnknown *)p)->lpVtbl->Release((IUnknown *)p);
}

static void close_object(void *p) {
	if (!p) return;
	((ClosableVtbl *)((IUnknown *)p)->lpVtbl)->close_method(p);
	release(p);
}

/* readback copies into a staging texture and hands Go the rows; the Go callback
 * copies them, so the map is released before it returns. */
static void readback(Stream *s, __x_ABI_CWindows_CGraphics_CCapture_CIDirect3D11CaptureFrame *frame,
	int w, int h, int64_t pts) {
	__x_ABI_CWindows_CGraphics_CDirectX_CDirect3D11_CIDirect3DSurface *surf = NULL;
	if (FAILED(IDirect3D11CaptureFrame_get_Surface(frame, &surf)) || !surf) return;

	void *access = NULL;
	if (FAILED(IUnknown_QueryInterface((IUnknown *)surf, &IID_DxgiAccess, &access)) || !access) {
		release(surf);
		return;
	}
	ID3D11Texture2D *tex = NULL;
	HRESULT hr = ((AccessVtbl *)((IUnknown *)access)->lpVtbl)->get_interface(access, &IID_ID3D11Texture2D,
		(void **)&tex);
	release(access);
	release(surf);
	if (FAILED(hr) || !tex) return;

	if (s->tcb) {
		/* Zero-copy GPU path: hand the ID3D11Texture2D directly to the
		 * hardware encoder on the shared D3D11 device (no CPU readback). */
		s->tcb(s->ctx, (void *)tex, w, h, pts);
		/* Only perform CPU staging readback at preview rate (<= 5 FPS) so the
		 * live preview thumbnail stays updated while encoding stays zero-copy. */
		if (!s->fcb || (s->last_preview_pts != 0 && (pts - s->last_preview_pts) < 200000000LL)) {
			release(tex);
			return;
		}
		s->last_preview_pts = pts;
	}

	if (!s->staging) {
		D3D11_TEXTURE2D_DESC sd = {0};
		sd.Width = (UINT)w;
		sd.Height = (UINT)h;
		sd.MipLevels = 1;
		sd.ArraySize = 1;
		sd.Format = DXGI_FORMAT_B8G8R8A8_UNORM;
		sd.SampleDesc.Count = 1;
		sd.Usage = D3D11_USAGE_STAGING;
		sd.CPUAccessFlags = D3D11_CPU_ACCESS_READ;
		if (FAILED(ID3D11Device_CreateTexture2D(s->device, &sd, NULL, &s->staging))) {
			release(tex);
			return;
		}
	}

	ID3D11Resource *dst = (ID3D11Resource *)s->staging;
	ID3D11DeviceContext_CopyResource(s->context, dst, (ID3D11Resource *)tex);
	release(tex);

	D3D11_MAPPED_SUBRESOURCE map;
	if (FAILED(ID3D11DeviceContext_Map(s->context, dst, 0, D3D11_MAP_READ, 0, &map))) return;
	s->fcb(s->ctx, (const uint8_t *)map.pData, w, h, (int)map.RowPitch, pts);
	ID3D11DeviceContext_Unmap(s->context, dst, 0);
}

static HRESULT STDMETHODCALLTYPE h_invoke(void *t,
	__x_ABI_CWindows_CGraphics_CCapture_CIDirect3D11CaptureFramePool *sender, IInspectable *args) {
	(void)args;
	Stream *s = ((Handler *)t)->stream;
	if (!s) return S_OK;

	/* The lock is what Close waits on: no callback touches the device once
	 * closing is set. */
	EnterCriticalSection(&s->lock);
	if (s->closing) goto done;

	__x_ABI_CWindows_CGraphics_CCapture_CIDirect3D11CaptureFrame *frame = NULL;
	if (SUCCEEDED(IDirect3D11CaptureFramePool_TryGetNextFrame(sender, &frame)) && frame) {
		__x_ABI_CWindows_CGraphics_CSizeInt32 size = {0};
		IDirect3D11CaptureFrame_get_ContentSize(frame, &size);
		__x_ABI_CWindows_CFoundation_CTimeSpan span = {0};
		IDirect3D11CaptureFrame_get_SystemRelativeTime(frame, &span);
		int64_t pts = span.Duration * 100; /* TimeSpan ticks are 100 ns */

		if (size.Width != s->width || size.Height != s->height) {
			/* A resized source invalidates the pool's buffers: rebuild, and
			 * deliver nothing until a frame of the new size arrives. */
			IDirect3D11CaptureFramePool_Recreate(s->pool,
				(__x_ABI_CWindows_CGraphics_CDirectX_CDirect3D11_CIDirect3DDevice *)s->wrt_device,
				DirectXPixelFormat_B8G8R8A8UIntNormalized, 2, size);
			release(s->staging);
			s->staging = NULL;
			s->width = size.Width;
			s->height = size.Height;
		} else if (s->min_frame_ns <= 0 || s->last_frame_pts == 0 ||
			(pts - s->last_frame_pts) >= s->min_frame_ns) {
			s->last_frame_pts = pts;
			readback(s, frame, size.Width, size.Height, pts);
		}
		IDirect3D11CaptureFrame_Release(frame);
	}
done:
	LeaveCriticalSection(&s->lock);
	return S_OK;
}

/* ---- sources ---- */

typedef struct MonitorList {
	HMONITOR *items;
	int count;
} MonitorList;

static BOOL CALLBACK collect_monitor(HMONITOR mon, HDC dc, LPRECT r, LPARAM lp) {
	(void)dc;
	(void)r;
	MonitorList *m = (MonitorList *)lp;
	HMONITOR *grown = (HMONITOR *)realloc(m->items, sizeof(HMONITOR) * (size_t)(m->count + 1));
	if (!grown) return FALSE;
	m->items = grown;
	m->items[m->count++] = mon;
	return TRUE;
}

typedef struct WindowCtx {
	ottr_source_cb cb;
	uintptr_t ctx;
} WindowCtx;

static char *utf8_of(const wchar_t *wide) {
	int need = WideCharToMultiByte(CP_UTF8, 0, wide, -1, NULL, 0, NULL, NULL);
	if (need <= 0) return NULL;
	char *out = (char *)malloc((size_t)need);
	if (out) WideCharToMultiByte(CP_UTF8, 0, wide, -1, out, need, NULL, NULL);
	return out;
}

static int contains_ci(const char *haystack, const char *needle) {
	if (!haystack || !needle || !needle[0]) return 0;
	size_t nlen = strlen(needle);
	for (const char *p = haystack; *p; p++) {
		if (_strnicmp(p, needle, nlen) == 0) return 1;
	}
	return 0;
}

static const char *known_app_name_for_pid(DWORD pid) {
	HANDLE proc = OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, FALSE, pid);
	if (!proc) return NULL;
	wchar_t path[MAX_PATH];
	DWORD size = MAX_PATH;
	BOOL ok = QueryFullProcessImageNameW(proc, 0, path, &size);
	CloseHandle(proc);
	if (!ok || size == 0) return NULL;
	const wchar_t *base = wcsrchr(path, L'\\');
	base = base ? base + 1 : path;
	if (_wcsicmp(base, L"ms-teams.exe") == 0 || _wcsicmp(base, L"teams.exe") == 0) return "Microsoft Teams";
	if (_wcsicmp(base, L"zoom.exe") == 0) return "Zoom";
	if (_wcsicmp(base, L"slack.exe") == 0) return "Slack";
	if (_wcsicmp(base, L"discord.exe") == 0) return "Discord";
	if (_wcsicmp(base, L"feishu.exe") == 0) return "Feishu";
	if (_wcsicmp(base, L"lark.exe") == 0) return "Lark";
	if (_wcsicmp(base, L"wecom.exe") == 0 || _wcsicmp(base, L"wxwork.exe") == 0) return "WeCom";
	if (_wcsicmp(base, L"dingtalk.exe") == 0) return "DingTalk";
	return NULL;
}

static BOOL CALLBACK collect_window(HWND hwnd, LPARAM lp) {
	WindowCtx *wc = (WindowCtx *)lp;
	DWORD pid = 0;
	if (!IsWindowVisible(hwnd)) return TRUE;
	/* Minimized windows cannot be captured usefully (WGC delivers nothing and
	 * PrintWindow returns a stale or black bitmap). */
	if (IsIconic(hwnd)) return TRUE;
	GetWindowThreadProcessId(hwnd, &pid);
	if (pid == GetCurrentProcessId()) return TRUE;

	/* Protected windows (WDA_MONITOR or WDA_EXCLUDEFROMCAPTURE, e.g. DRM players
	 * and password prompts) are guaranteed to capture as solid black. */
	DWORD affinity = WDA_NONE;
	if (GetWindowDisplayAffinity(hwnd, &affinity) && affinity != WDA_NONE) {
		return TRUE;
	}

	LONG_PTR exStyle = GetWindowLongPtrW(hwnd, GWL_EXSTYLE);
	if ((exStyle & WS_EX_TOOLWINDOW) && !(exStyle & WS_EX_APPWINDOW)) {
		return TRUE;
	}

	wchar_t cls[64] = {0};
	if (GetClassNameW(hwnd, cls, 64) > 0) {
		if (_wcsicmp(cls, L"Progman") == 0 || _wcsicmp(cls, L"WorkerW") == 0) {
			return TRUE;
		}
	}

	/* Cloaked windows are closed UWP shells and windows of another virtual
	 * desktop: invisible in fact, though IsWindowVisible says otherwise. */
	DWORD cloaked = 0;
	if (SUCCEEDED(DwmGetWindowAttribute(hwnd, DWMWA_CLOAKED, &cloaked, sizeof(cloaked))) && cloaked) {
		return TRUE;
	}

	int len = GetWindowTextLengthW(hwnd);
	if (len <= 0) return TRUE;
	wchar_t *title = (wchar_t *)calloc((size_t)len + 1, sizeof(wchar_t));
	if (!title) return TRUE;
	GetWindowTextW(hwnd, title, len + 1);
	char *name = utf8_of(title);
	free(title);
	if (!name || name[0] == 0) {
		free(name);
		return TRUE;
	}

	RECT r = {0};
	int w = 0, h = 0;
	if (SUCCEEDED(DwmGetWindowAttribute(hwnd, DWMWA_EXTENDED_FRAME_BOUNDS, &r, sizeof(r))) ||
		GetWindowRect(hwnd, &r)) {
		w = (int)(r.right - r.left);
		h = (int)(r.bottom - r.top);
		if (w <= 0 || h <= 0) {
			free(name);
			return TRUE;
		}
	}
	if (w < 64 || h < 64) {
		free(name);
		return TRUE;
	}

	const char *app = known_app_name_for_pid(pid);
	char *label = name;
	char *combined = NULL;
	if (app && !contains_ci(name, app)) {
		size_t need = strlen(app) + strlen(" — ") + strlen(name) + 1;
		combined = (char *)malloc(need);
		if (combined) {
			snprintf(combined, need, "%s — %s", app, name);
			label = combined;
		}
	}

	char id[32];
	snprintf(id, sizeof(id), "window:%llx", (unsigned long long)(uintptr_t)hwnd);
	wc->cb(wc->ctx, id, "window", label, w, h);
	free(combined);
	free(name);
	return TRUE;
}

int ottr_wgc_list(ottr_source_cb cb, uintptr_t ctx, char *err, int errlen) {
	ensure_ro();

	MonitorList monitors = {0};
	EnumDisplayMonitors(NULL, NULL, collect_monitor, (LPARAM)&monitors);
	if (monitors.count == 0) {
		if (err && errlen > 0) snprintf(err, (size_t)errlen, "no display is attached");
		return -1;
	}

	RECT box = {0, 0, 0, 0};
	for (int i = 0; i < monitors.count; i++) {
		MONITORINFO mi = {0};
		mi.cbSize = sizeof(mi);
		if (!GetMonitorInfo(monitors.items[i], &mi)) continue;
		if (i == 0 || mi.rcMonitor.left < box.left) box.left = mi.rcMonitor.left;
		if (i == 0 || mi.rcMonitor.top < box.top) box.top = mi.rcMonitor.top;
		if (i == 0 || mi.rcMonitor.right > box.right) box.right = mi.rcMonitor.right;
		if (i == 0 || mi.rcMonitor.bottom > box.bottom) box.bottom = mi.rcMonitor.bottom;
	}
	cb(ctx, "screen", "screen", "Full screen", (int)(box.right - box.left),
		(int)(box.bottom - box.top));

	for (int i = 0; i < monitors.count; i++) {
		MONITORINFO mi = {0};
		mi.cbSize = sizeof(mi);
		if (!GetMonitorInfo(monitors.items[i], &mi)) continue;
		char id[32], name[32];
		snprintf(id, sizeof(id), "display:%llx", (unsigned long long)(uintptr_t)monitors.items[i]);
		snprintf(name, sizeof(name), "Display %d", i + 1);
		cb(ctx, id, "display", name, (int)(mi.rcMonitor.right - mi.rcMonitor.left),
			(int)(mi.rcMonitor.bottom - mi.rcMonitor.top));
	}
	free(monitors.items);

	WindowCtx wc = {cb, ctx};
	EnumWindows(collect_window, (LPARAM)&wc);
	return 0;
}

/* ---- streams ---- */

static int parse_id(const char *id, HWND *hwnd, HMONITOR *monitor) {
	unsigned long long v = 0;
	*hwnd = NULL;
	*monitor = NULL;
	if (strcmp(id, "screen") == 0) {
		POINT pt = {0, 0};
		*monitor = MonitorFromPoint(pt, MONITOR_DEFAULTTOPRIMARY);
		return *monitor ? 0 : -1;
	}
	if (sscanf(id, "display:%llx", &v) == 1) {
		*monitor = (HMONITOR)(uintptr_t)v;
		return 0;
	}
	if (sscanf(id, "window:%llx", &v) == 1) {
		*hwnd = (HWND)(uintptr_t)v;
		return IsWindow(*hwnd) ? 0 : -1; /* closed since it was listed */
	}
	return -1;
}

void ottr_wgc_close(void *p);

void *ottr_wgc_open(const char *id, int cursor, int max_fps, ottr_frame_cb fcb, uintptr_t ctx,
	int *width, int *height, int *code, char *err, int errlen) {
	return ottr_wgc_open_shared(id, cursor, max_fps, 0, NULL, fcb, ctx,
		width, height, code, err, errlen);
}

void *ottr_wgc_open_shared(const char *id, int cursor, int max_fps,
	uintptr_t shared_d3d_device, ottr_tex_cb tcb, ottr_frame_cb fcb, uintptr_t ctx,
	int *width, int *height, int *code, char *err, int errlen) {
	ensure_ro();

	HWND hwnd = NULL;
	HMONITOR monitor = NULL;
	*code = OTTR_ERR_SOURCE;
	if (parse_id(id, &hwnd, &monitor) != 0) {
		if (err && errlen > 0) snprintf(err, (size_t)errlen, "%s is not capturable any more", id);
		return NULL;
	}
	if (hwnd) {
		DWORD affinity = WDA_NONE;
		if (IsIconic(hwnd) || (GetWindowDisplayAffinity(hwnd, &affinity) && affinity != WDA_NONE)) {
			if (err && errlen > 0) snprintf(err, (size_t)errlen, "window is minimized or protected");
			return NULL;
		}
	}

	Stream *s = (Stream *)calloc(1, sizeof(Stream));
	if (!s) return NULL;
	InitializeCriticalSection(&s->lock);
	s->fcb = fcb;
	s->tcb = tcb;
	s->ctx = ctx;
	if (max_fps > 0) {
		s->min_frame_ns = 1000000000LL / (int64_t)max_fps;
	}

	HRESULT hr = S_OK;
	if (shared_d3d_device) {
		s->device = (ID3D11Device *)shared_d3d_device;
		((IUnknown *)s->device)->lpVtbl->AddRef((IUnknown *)s->device);
		ID3D11Device_GetImmediateContext(s->device, &s->context);
	} else {
		hr = D3D11CreateDevice(NULL, D3D_DRIVER_TYPE_HARDWARE, NULL, D3D11_CREATE_DEVICE_BGRA_SUPPORT,
			NULL, 0, D3D11_SDK_VERSION, &s->device, NULL, &s->context);
	}
	if (FAILED(hr) || !s->device || !s->context) {
		set_err(err, errlen, "D3D11CreateDevice", hr);
		goto fail;
	}
	IDXGIDevice *dxgi = NULL;
	if (FAILED(hr = ID3D11Device_QueryInterface(s->device, &IID_IDXGIDevice, (void **)&dxgi))) {
		set_err(err, errlen, "IDXGIDevice", hr);
		goto fail;
	}
	hr = CreateDirect3D11DeviceFromDXGIDevice(dxgi, &s->wrt_device);
	release(dxgi);
	if (FAILED(hr)) {
		set_err(err, errlen, "CreateDirect3D11DeviceFromDXGIDevice", hr);
		goto fail;
	}

	IInspectable *factory = activation(L"Windows.Graphics.Capture.GraphicsCaptureItem");
	IGraphicsCaptureItemInterop *interop = NULL;
	if (factory) {
		IUnknown_QueryInterface(factory, &IID_IGraphicsCaptureItemInterop, (void **)&interop);
		release(factory);
	}
	if (!interop) {
		if (err && errlen > 0) {
			snprintf(err, (size_t)errlen, "Windows Graphics Capture is not available");
		}
		goto fail;
	}
	if (hwnd) {
		hr = IGraphicsCaptureItemInterop_CreateForWindow(interop, hwnd,
			&IID___x_ABI_CWindows_CGraphics_CCapture_CIGraphicsCaptureItem, (void **)&s->item);
	} else {
		hr = IGraphicsCaptureItemInterop_CreateForMonitor(interop, monitor,
			&IID___x_ABI_CWindows_CGraphics_CCapture_CIGraphicsCaptureItem, (void **)&s->item);
	}
	release(interop);
	if (FAILED(hr) || !s->item) {
		set_err(err, errlen, "the capture item", hr);
		goto fail;
	}

	__x_ABI_CWindows_CGraphics_CSizeInt32 size = {0};
	IGraphicsCaptureItem_get_Size(s->item, &size);
	if (size.Width <= 0 || size.Height <= 0) {
		if (err && errlen > 0) snprintf(err, (size_t)errlen, "the source has no visible area");
		goto fail;
	}
	s->width = size.Width;
	s->height = size.Height;

	IInspectable *statics = activation(L"Windows.Graphics.Capture.Direct3D11CaptureFramePool");
	if (!statics) {
		if (err && errlen > 0) snprintf(err, (size_t)errlen, "the frame pool is not available");
		goto fail;
	}
	/* A free-threaded pool delivers frames without a dispatcher queue, which
	 * Go does not have; older Windows cannot do that. */
	__x_ABI_CWindows_CGraphics_CCapture_CIDirect3D11CaptureFramePoolStatics2 *statics2 = NULL;
	if (FAILED(IUnknown_QueryInterface(statics,
			&IID___x_ABI_CWindows_CGraphics_CCapture_CIDirect3D11CaptureFramePoolStatics2,
			(void **)&statics2)) ||
		!statics2) {
		release(statics);
		*code = OTTR_ERR_PERMISSION;
		if (err && errlen > 0) {
			snprintf(err, (size_t)errlen, "Windows Graphics Capture is too old to record here");
		}
		goto fail;
	}
	hr = IDirect3D11CaptureFramePoolStatics2_CreateFreeThreaded(statics2,
		(__x_ABI_CWindows_CGraphics_CDirectX_CDirect3D11_CIDirect3DDevice *)s->wrt_device,
		DirectXPixelFormat_B8G8R8A8UIntNormalized, 2, size, &s->pool);
	release(statics2);
	release(statics);
	if (FAILED(hr) || !s->pool) {
		set_err(err, errlen, "the frame pool", hr);
		goto fail;
	}

	Handler *h = (Handler *)calloc(1, sizeof(Handler));
	if (!h) goto fail;
	h->vtbl = &handler_vtbl;
	h->refs = 1;
	h->stream = s;
	s->handler = h;
	hr = IDirect3D11CaptureFramePool_add_FrameArrived(s->pool, (void *)h, &s->token);
	if (FAILED(hr)) {
		set_err(err, errlen, "add_FrameArrived", hr);
		goto fail;
	}

	hr = IDirect3D11CaptureFramePool_CreateCaptureSession(s->pool, s->item, &s->session);
	if (FAILED(hr) || !s->session) {
		set_err(err, errlen, "CreateCaptureSession", hr);
		goto fail;
	}

	__x_ABI_CWindows_CGraphics_CCapture_CIGraphicsCaptureSession2 *s2 = NULL;
	if (SUCCEEDED(IUnknown_QueryInterface(s->session,
			&IID___x_ABI_CWindows_CGraphics_CCapture_CIGraphicsCaptureSession2, (void **)&s2)) &&
		s2) {
		IGraphicsCaptureSession2_put_IsCursorCaptureEnabled(s2, (unsigned char)(cursor ? 1 : 0));
		release(s2);
	}
	/* The capture border is a yellow frame around what is recorded; ask for
	 * none where Windows lets it go. */
	__x_ABI_CWindows_CGraphics_CCapture_CIGraphicsCaptureSession3 *s3 = NULL;
	if (SUCCEEDED(IUnknown_QueryInterface(s->session,
			&IID___x_ABI_CWindows_CGraphics_CCapture_CIGraphicsCaptureSession3, (void **)&s3)) &&
		s3) {
		IGraphicsCaptureSession3_put_IsBorderRequired(s3, 0);
		release(s3);
	}

	hr = IGraphicsCaptureSession_StartCapture(s->session);
	if (FAILED(hr)) {
		set_err(err, errlen, "StartCapture", hr);
		goto fail;
	}

	*width = s->width;
	*height = s->height;
	return s;

fail:
	ottr_wgc_close(s);
	return NULL;
}

int ottr_wgc_alive(const char *id) {
	HWND hwnd = NULL;
	HMONITOR monitor = NULL;
	if (parse_id(id, &hwnd, &monitor) != 0) return 0;
	if (!hwnd) {
		MONITORINFO mi = {0};
		mi.cbSize = sizeof(mi);
		return GetMonitorInfo(monitor, &mi) ? 1 : 0;
	}
	/* A window whose title went empty is a shell left behind by its app. */
	if (IsIconic(hwnd)) return 1;
	return IsWindowVisible(hwnd) && GetWindowTextLengthW(hwnd) > 0;
}

int ottr_wgc_share_preview(void *p, void *frame_tex, int width, int height,
	uintptr_t *handle, int *out_w, int *out_h) {
	Stream *s = (Stream *)p;
	if (!s || !frame_tex || width <= 0 || height <= 0 || !handle || !out_w || !out_h) return -1;
	if (!s->share_tex || s->share_w != width || s->share_h != height) {
		if (s->share_handle) {
			HANDLE *grown = (HANDLE *)realloc(s->retired_handles,
				sizeof(HANDLE) * (size_t)(s->retired_count + 1));
			if (grown) {
				s->retired_handles = grown;
				s->retired_handles[s->retired_count++] = s->share_handle;
			} else {
				CloseHandle(s->share_handle);
			}
			s->share_handle = NULL;
		}
		if (s->share_tex) {
			ID3D11Texture2D_Release(s->share_tex);
			s->share_tex = NULL;
		}
		D3D11_TEXTURE2D_DESC d;
		memset(&d, 0, sizeof(d));
		d.Width = (UINT)width;
		d.Height = (UINT)height;
		d.MipLevels = 1;
		d.ArraySize = 1;
		d.Format = DXGI_FORMAT_B8G8R8A8_UNORM;
		d.SampleDesc.Count = 1;
		d.Usage = D3D11_USAGE_DEFAULT;
		d.BindFlags = D3D11_BIND_SHADER_RESOURCE;
		d.MiscFlags = D3D11_RESOURCE_MISC_SHARED_NTHANDLE | D3D11_RESOURCE_MISC_SHARED_KEYEDMUTEX;
		if (FAILED(ID3D11Device_CreateTexture2D(s->device, &d, NULL, &s->share_tex)) || !s->share_tex) {
			s->share_tex = NULL;
			return -1;
		}
		IDXGIResource1 *res = NULL;
		if (FAILED(ID3D11Texture2D_QueryInterface(s->share_tex, &IID_IDXGIResource1, (void **)&res)) || !res) {
			return -1;
		}
		HRESULT hr = IDXGIResource1_CreateSharedHandle(res, NULL,
			DXGI_SHARED_RESOURCE_READ | DXGI_SHARED_RESOURCE_WRITE, NULL, &s->share_handle);
		IDXGIResource1_Release(res);
		if (FAILED(hr) || !s->share_handle) {
			return -1;
		}
		s->share_w = width;
		s->share_h = height;
	}
	IDXGIKeyedMutex *mutex = NULL;
	if (FAILED(ID3D11Texture2D_QueryInterface(s->share_tex, &IID_IDXGIKeyedMutex, (void **)&mutex)) || !mutex) {
		return -1;
	}
	if (FAILED(IDXGIKeyedMutex_AcquireSync(mutex, 0, INFINITE))) {
		IDXGIKeyedMutex_Release(mutex);
		return -1;
	}
	ID3D11DeviceContext_CopyResource(s->context, (ID3D11Resource *)s->share_tex, (ID3D11Resource *)frame_tex);
	IDXGIKeyedMutex_ReleaseSync(mutex, 0);
	IDXGIKeyedMutex_Release(mutex);
	*handle = (uintptr_t)s->share_handle;
	*out_w = width;
	*out_h = height;
	return 0;
}

void ottr_wgc_close(void *p) {
	Stream *s = (Stream *)p;
	if (!s) return;

	/* Set the flag, then take the lock once: an in-flight callback is done
	 * when this returns, and no later one does any work. */
	EnterCriticalSection(&s->lock);
	s->closing = 1;
	LeaveCriticalSection(&s->lock);
	EnterCriticalSection(&s->lock);
	LeaveCriticalSection(&s->lock);

	if (s->pool && s->handler) IDirect3D11CaptureFramePool_remove_FrameArrived(s->pool, s->token);
	if (s->session) close_object(s->session);
	release(s->pool);
	release(s->item);
	release(s->staging);
	if (s->share_tex) {
		ID3D11Texture2D_Release(s->share_tex);
		s->share_tex = NULL;
	}
	if (s->share_handle) {
		CloseHandle(s->share_handle);
		s->share_handle = NULL;
	}
	for (int i = 0; i < s->retired_count; i++) {
		CloseHandle(s->retired_handles[i]);
	}
	free(s->retired_handles);
	s->retired_handles = NULL;
	s->retired_count = 0;
	release(s->context);
	release(s->device);
	release(s->wrt_device);
	if (s->handler) h_release(s->handler);
	DeleteCriticalSection(&s->lock);
	free(s);
}

int ottr_wgc_init(void) {
	ensure_ro();
	return 0;
}

/* dib_is_blank rejects bitmaps that are nearly all pure black (<= RGB(4,4,4)).
 * Dark-themed apps (#1e1e1e) pass comfortably; failed PrintWindow calls on
 * DirectComposition/Electron windows fail this check and trigger fallback. */
static int dib_is_blank(const uint8_t *bits, int w, int h) {
	if (!bits || w <= 0 || h <= 0) return 1;
	size_t total = 0, black = 0;
	for (int y = 0; y < h; y++) {
		const uint8_t *row = bits + (size_t)y * (size_t)w * 4;
		for (int x = 0; x < w; x++, row += 4) {
			total++;
			if (row[0] <= 4 && row[1] <= 4 && row[2] <= 4) black++;
		}
	}
	return total == 0 || black * 1000 >= total * 995;
}

int ottr_wgc_snapshot(const char *id, int max_w,
	uint8_t **out_rgba, int *out_w, int *out_h) {
	if (!id || !out_rgba || !out_w || !out_h) return -1;
	*out_rgba = NULL;
	*out_w = 0;
	*out_h = 0;
	if (max_w <= 0) max_w = 320;

	HWND hwnd = NULL;
	HMONITOR monitor = NULL;
	if (parse_id(id, &hwnd, &monitor) != 0) return -1;

	int sw = 0, sh = 0;
	int sx = 0, sy = 0, bw = 0, bh = 0;
	if (hwnd) {
		if (IsIconic(hwnd)) return -1;
		DWORD affinity = WDA_NONE;
		if (GetWindowDisplayAffinity(hwnd, &affinity) && affinity != WDA_NONE) return -1;
		RECT wr = {0};
		if (!GetWindowRect(hwnd, &wr)) return -1;
		sw = wr.right - wr.left;
		sh = wr.bottom - wr.top;
		RECT er = wr;
		DwmGetWindowAttribute(hwnd, DWMWA_EXTENDED_FRAME_BOUNDS, &er, sizeof(er));
		if (er.right > er.left && er.bottom > er.top) {
			sx = er.left;
			sy = er.top;
			bw = er.right - er.left;
			bh = er.bottom - er.top;
		} else {
			sx = wr.left;
			sy = wr.top;
			bw = sw;
			bh = sh;
		}
	} else {
		MONITORINFO mi = {0};
		mi.cbSize = sizeof(mi);
		if (!GetMonitorInfo(monitor, &mi)) return -1;
		sx = mi.rcMonitor.left;
		sy = mi.rcMonitor.top;
		sw = mi.rcMonitor.right - mi.rcMonitor.left;
		sh = mi.rcMonitor.bottom - mi.rcMonitor.top;
	}
	if (sw < 4 || sh < 4) return -1;

	int dw = sw, dh = sh;
	if (dw > max_w) {
		dw = max_w;
		dh = (sh * max_w) / sw;
		if (dh < 1) dh = 1;
	}

	HDC screenDC = GetDC(NULL);
	if (!screenDC) return -1;

	HDC dstDC = CreateCompatibleDC(screenDC);
	if (!dstDC) {
		ReleaseDC(NULL, screenDC);
		return -1;
	}

	BITMAPINFO bmi;
	memset(&bmi, 0, sizeof(bmi));
	bmi.bmiHeader.biSize = sizeof(BITMAPINFOHEADER);
	bmi.bmiHeader.biWidth = dw;
	bmi.bmiHeader.biHeight = -dh; /* top-down */
	bmi.bmiHeader.biPlanes = 1;
	bmi.bmiHeader.biBitCount = 32;
	bmi.bmiHeader.biCompression = BI_RGB;

	uint8_t *bits = NULL;
	HBITMAP dstBmp = CreateDIBSection(dstDC, &bmi, DIB_RGB_COLORS, (void **)&bits, NULL, 0);
	if (!dstBmp || !bits) {
		if (dstBmp) DeleteObject(dstBmp);
		DeleteDC(dstDC);
		ReleaseDC(NULL, screenDC);
		return -1;
	}
	HGDIOBJ oldDst = SelectObject(dstDC, dstBmp);
	SetStretchBltMode(dstDC, HALFTONE);
	SetBrushOrgEx(dstDC, 0, 0, NULL);

	int ok = 0;
	if (hwnd) {
		HDC srcDC = CreateCompatibleDC(screenDC);
		HBITMAP srcBmp = srcDC ? CreateCompatibleBitmap(screenDC, sw, sh) : NULL;
		if (srcDC && srcBmp) {
			HGDIOBJ oldSrc = SelectObject(srcDC, srcBmp);
			/* 1. PW_RENDERFULLCONTENT (2) captures DWM/DirectComposition
			 * windows; 2. classic PrintWindow (0) for legacy windows; 3. screen
			 * BitBlt at the visible frame bounds when PrintWindow painted black
			 * (common for hardware-accelerated / Electron windows). */
			if (PrintWindow(hwnd, srcDC, 2) &&
				StretchBlt(dstDC, 0, 0, dw, dh, srcDC, 0, 0, sw, sh, SRCCOPY) &&
				!dib_is_blank(bits, dw, dh)) {
				ok = 1;
			} else if (PrintWindow(hwnd, srcDC, 0) &&
				StretchBlt(dstDC, 0, 0, dw, dh, srcDC, 0, 0, sw, sh, SRCCOPY) &&
				!dib_is_blank(bits, dw, dh)) {
				ok = 1;
			} else if (!IsIconic(hwnd) &&
				StretchBlt(dstDC, 0, 0, dw, dh, screenDC, sx, sy, bw, bh, SRCCOPY | CAPTUREBLT) &&
				!dib_is_blank(bits, dw, dh)) {
				ok = 1;
			}
			SelectObject(srcDC, oldSrc);
		}
		if (srcBmp) DeleteObject(srcBmp);
		if (srcDC) DeleteDC(srcDC);
	} else {
		ok = StretchBlt(dstDC, 0, 0, dw, dh, screenDC, sx, sy, sw, sh, SRCCOPY) ? 1 : 0;
	}

	int rc = -1;
	if (ok) {
		size_t n = (size_t)dw * (size_t)dh * 4;
		uint8_t *rgba = (uint8_t *)malloc(n);
		if (rgba) {
			for (size_t i = 0; i < n; i += 4) {
				rgba[i + 0] = bits[i + 2];
				rgba[i + 1] = bits[i + 1];
				rgba[i + 2] = bits[i + 0];
				rgba[i + 3] = 255;
			}
			*out_rgba = rgba;
			*out_w = dw;
			*out_h = dh;
			rc = 0;
		}
	}

	SelectObject(dstDC, oldDst);
	DeleteObject(dstBmp);
	DeleteDC(dstDC);
	ReleaseDC(NULL, screenDC);
	return rc;
}
