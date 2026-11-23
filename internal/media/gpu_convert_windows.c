/* Ottr's GPU colour conversion. See gpu_convert.h.
 *
 * One device, one BGRA texture, one NV12 texture and two tiny shaders: the
 * luma plane is a straight per-pixel fetch, the chroma plane takes the first
 * pixel of each two-by-two block from two rows, which is exactly what the CPU
 * conversion in yuv_windows.c does. Keeping the arithmetic identical is what
 * lets the test compare the two.
 *
 * The picture never leaves the GPU on the way to the encoder; the readback here
 * exists only so that a test can check the shader against the CPU.
 */
#define COBJMACROS
#include <windows.h>
#include <d3d11.h>
#include <d3d11_3.h>
#include <d3dcompiler.h>
#include <stdio.h>
#include <string.h>
#include <stdarg.h>

#include "gpu_convert.h"

static void set_err(char *err, int errlen, const char *fmt, ...)
{
	if (!err || errlen <= 0)
		return;
	va_list ap;
	va_start(ap, fmt);
	vsnprintf(err, (size_t)errlen, fmt, ap);
	va_end(ap);
}

static int failed(HRESULT hr) { return hr < 0; }

static const char *vertex_source =
	"struct VSOut { float4 pos : SV_Position; };\n"
	"VSOut vsmain(uint id : SV_VertexID) {\n"
	"    VSOut o;\n"
	"    float2 p = float2((id << 1) & 2, id & 2);\n"
	"    o.pos = float4(p * float2(2, -2) + float2(-1, 1), 0, 1);\n"
	"    return o;\n"
	"}\n";

/* Luma: the same integer arithmetic the CPU version uses, in floating point. */
static const char *luma_source =
	"Texture2D bgra : register(t0);\n"
	"float4 psmain(float4 pos : SV_Position) : SV_Target {\n"
	"    int2 p = int2(pos.xy);\n"
	"    float4 c = bgra.Load(int3(p, 0)) * 255.0;\n"
	"    float y = floor((66.0 * c.r + 129.0 * c.g + 25.0 * c.b + 128.0) / 256.0) + 16.0;\n"
	"    return float4(y / 255.0, 0, 0, 1);\n"
	"}\n";

/* Chroma: the first pixel of the pair, top row plus bottom row, as the CPU does. */
static const char *chroma_source =
	"Texture2D bgra : register(t0);\n"
	"float4 psmain(float4 pos : SV_Position) : SV_Target {\n"
	"    int2 p = int2(pos.xy);\n"
	"    float4 top = bgra.Load(int3(p.x * 2, p.y * 2, 0)) * 255.0;\n"
	"    float4 bot = bgra.Load(int3(p.x * 2, p.y * 2 + 1, 0)) * 255.0;\n"
	"    float r = top.r + bot.r, g = top.g + bot.g, b = top.b + bot.b;\n"
	"    float u = floor((-38.0 * r - 74.0 * g + 112.0 * b + 256.0) / 512.0) + 128.0;\n"
	"    float v = floor((112.0 * r - 94.0 * g - 18.0 * b + 256.0) / 512.0) + 128.0;\n"
	"    return float4(u / 255.0, v / 255.0, 0, 1);\n"
	"}\n";

typedef struct {
	int ready, tried;
	ID3D11Device *device;
	ID3D11DeviceContext *context;
	ID3D11Texture2D *bgra;
	ID3D11ShaderResourceView *bgra_view;
	ID3D11Texture2D *nv12;
	ID3D11RenderTargetView *luma_rt, *chroma_rt;
	ID3D11VertexShader *vs;
	ID3D11PixelShader *luma_ps, *chroma_ps;
	int width, height;
} state;

static state g;

static ID3DBlob *compile(const char *source, const char *entry, const char *target,
	char *err, int errlen)
{
	ID3DBlob *code = NULL, *messages = NULL;
	HRESULT hr = D3DCompile(source, strlen(source), NULL, NULL, NULL, entry, target,
		0, 0, &code, &messages);
	if (failed(hr)) {
		set_err(err, errlen, "shader %s: %s", entry,
			messages ? (const char *)ID3D10Blob_GetBufferPointer(messages) : "no message");
		if (messages)
			ID3D10Blob_Release(messages);
		return NULL;
	}
	if (messages)
		ID3D10Blob_Release(messages);
	return code;
}

static void release_all(void)
{
	if (g.luma_rt) ID3D11RenderTargetView_Release(g.luma_rt);
	if (g.chroma_rt) ID3D11RenderTargetView_Release(g.chroma_rt);
	if (g.bgra_view) ID3D11ShaderResourceView_Release(g.bgra_view);
	if (g.bgra) ID3D11Texture2D_Release(g.bgra);
	if (g.nv12) ID3D11Texture2D_Release(g.nv12);
	if (g.luma_ps) ID3D11PixelShader_Release(g.luma_ps);
	if (g.chroma_ps) ID3D11PixelShader_Release(g.chroma_ps);
	if (g.vs) ID3D11VertexShader_Release(g.vs);
	if (g.context) ID3D11DeviceContext_Release(g.context);
	if (g.device) ID3D11Device_Release(g.device);
	memset(&g, 0, sizeof g);
}

/* setup creates the device and the shaders once, for one picture size. */
static int setup(int width, int height, char *err, int errlen)
{
	if (g.ready && g.width == width && g.height == height)
		return 1;
	g.tried = 1;
	release_all();
	g.width, g.height = width, height;

	D3D_FEATURE_LEVEL level;
	UINT flags = D3D11_CREATE_DEVICE_BGRA_SUPPORT | D3D11_CREATE_DEVICE_VIDEO_SUPPORT;
	HRESULT hr = D3D11CreateDevice(NULL, D3D_DRIVER_TYPE_HARDWARE, NULL, flags, NULL, 0,
		D3D11_SDK_VERSION, &g.device, &level, &g.context);
	if (failed(hr) || !g.device) {
		set_err(err, errlen, "gpu: no D3D11 device (0x%08lx)", (unsigned long)hr);
		return 0;
	}

	D3D11_TEXTURE2D_DESC desc;
	memset(&desc, 0, sizeof desc);
	desc.Width = width;
	desc.Height = height;
	desc.MipLevels = 1;
	desc.ArraySize = 1;
	desc.Format = DXGI_FORMAT_B8G8R8A8_UNORM;
	desc.SampleDesc.Count = 1;
	desc.Usage = D3D11_USAGE_DEFAULT;
	desc.BindFlags = D3D11_BIND_SHADER_RESOURCE;
	hr = ID3D11Device_CreateTexture2D(g.device, &desc, NULL, &g.bgra);
	if (failed(hr)) {
		set_err(err, errlen, "gpu: no BGRA texture (0x%08lx)", (unsigned long)hr);
		return 0;
	}
	hr = ID3D11Device_CreateShaderResourceView(g.device, (ID3D11Resource *)g.bgra, NULL, &g.bgra_view);
	if (failed(hr)) {
		set_err(err, errlen, "gpu: no BGRA view (0x%08lx)", (unsigned long)hr);
		return 0;
	}

	memset(&desc, 0, sizeof desc);
	desc.Width = width;
	desc.Height = height;
	desc.MipLevels = 1;
	desc.ArraySize = 1;
	desc.Format = DXGI_FORMAT_NV12;
	desc.SampleDesc.Count = 1;
	desc.Usage = D3D11_USAGE_DEFAULT;
	desc.BindFlags = D3D11_BIND_RENDER_TARGET | D3D11_BIND_SHADER_RESOURCE;
	hr = ID3D11Device_CreateTexture2D(g.device, &desc, NULL, &g.nv12);
	if (failed(hr)) {
		set_err(err, errlen, "gpu: no NV12 texture (0x%08lx)", (unsigned long)hr);
		return 0;
	}

	/* NV12 is two planes; the render target views differ only in PlaneSlice. */
	ID3D11Device3 *device3 = NULL;
	hr = ID3D11Device_QueryInterface(g.device, &IID_ID3D11Device3, (void **)&device3);
	if (failed(hr) || !device3) {
		set_err(err, errlen, "gpu: this device is not ID3D11Device3 (0x%08lx)", (unsigned long)hr);
		return 0;
	}
	for (UINT plane = 0; plane < 2; plane++) {
		D3D11_RENDER_TARGET_VIEW_DESC1 rtv;
		memset(&rtv, 0, sizeof rtv);
		/* An NV12 render target is addressed per plane, and each plane has its own
		 * format: luma is one byte, chroma two. */
		if (plane == 0)
			rtv.Format = DXGI_FORMAT_R8_UNORM;
		else
			rtv.Format = DXGI_FORMAT_R8G8_UNORM;
		rtv.ViewDimension = D3D11_RTV_DIMENSION_TEXTURE2D;
		rtv.Texture2D.PlaneSlice = plane;
		ID3D11RenderTargetView1 *view = NULL;
		hr = ID3D11Device3_CreateRenderTargetView1(device3, (ID3D11Resource *)g.nv12, &rtv, &view);
		if (failed(hr)) {
			set_err(err, errlen, "gpu: no render target for plane %u (0x%08lx)", plane,
				(unsigned long)hr);
			ID3D11Device3_Release(device3);
			return 0;
		}
		/* The view is used as the base interface; the planes differ only in
		 * which slice it addresses. */
		ID3D11RenderTargetView *base = NULL;
		ID3D11RenderTargetView1_QueryInterface(view, &IID_ID3D11RenderTargetView, (void **)&base);
		ID3D11RenderTargetView1_Release(view);
		if (!base) {
			set_err(err, errlen, "gpu: no render target interface for plane %u", plane);
			ID3D11Device3_Release(device3);
			return 0;
		}
		if (plane == 0)
			g.luma_rt = base;
		else
			g.chroma_rt = base;
	}
	ID3D11Device3_Release(device3);

	ID3DBlob *code = compile(vertex_source, "vsmain", "vs_4_0", err, errlen);
	if (!code)
		return 0;
	hr = ID3D11Device_CreateVertexShader(g.device, ID3D10Blob_GetBufferPointer(code),
		ID3D10Blob_GetBufferSize(code), NULL, &g.vs);
	ID3D10Blob_Release(code);
	if (failed(hr)) {
		set_err(err, errlen, "gpu: vertex shader (0x%08lx)", (unsigned long)hr);
		return 0;
	}
	for (int chroma = 0; chroma < 2; chroma++) {
		const char *source = chroma ? chroma_source : luma_source;
		code = compile(source, "psmain", "ps_4_0", err, errlen);
		if (!code)
			return 0;
		ID3D11PixelShader *shader = NULL;
		hr = ID3D11Device_CreatePixelShader(g.device, ID3D10Blob_GetBufferPointer(code),
			ID3D10Blob_GetBufferSize(code), NULL, &shader);
		ID3D10Blob_Release(code);
		if (failed(hr)) {
			set_err(err, errlen, "gpu: pixel shader (0x%08lx)", (unsigned long)hr);
			return 0;
		}
		if (chroma)
			g.chroma_ps = shader;
		else
			g.luma_ps = shader;
	}
	g.ready = 1;
	return 1;
}

/* convert uploads the picture and draws both planes. */
static int convert(const uint8_t *bgra, int width, int height, char *err, int errlen)
{
	if (!setup(width, height, err, errlen))
		return 0;
	ID3D11DeviceContext_UpdateSubresource(g.context, (ID3D11Resource *)g.bgra, 0, NULL,
		bgra, (UINT)width * 4, 0);

	ID3D11DeviceContext_IASetInputLayout(g.context, NULL);
	ID3D11DeviceContext_IASetPrimitiveTopology(g.context, D3D11_PRIMITIVE_TOPOLOGY_TRIANGLELIST);
	ID3D11DeviceContext_VSSetShader(g.context, g.vs, NULL, 0);
	ID3D11DeviceContext_PSSetShaderResources(g.context, 0, 1, &g.bgra_view);
	D3D11_VIEWPORT viewport;
	memset(&viewport, 0, sizeof viewport);
	viewport.MaxDepth = 1.0f;

	ID3D11RenderTargetView *targets[1];
	targets[0] = g.luma_rt;
	viewport.Width = (float)width;
	viewport.Height = (float)height;
	ID3D11DeviceContext_OMSetRenderTargets(g.context, 1, targets, NULL);
	ID3D11DeviceContext_RSSetViewports(g.context, 1, &viewport);
	ID3D11DeviceContext_PSSetShader(g.context, g.luma_ps, NULL, 0);
	ID3D11DeviceContext_Draw(g.context, 3, 0);

	/* Plane 1 holds one byte per two-by-two block, so it is drawn at half size. */
	targets[0] = g.chroma_rt;
	viewport.Width = (float)(width / 2);
	viewport.Height = (float)(height / 2);
	ID3D11DeviceContext_OMSetRenderTargets(g.context, 1, targets, NULL);
	ID3D11DeviceContext_RSSetViewports(g.context, 1, &viewport);
	ID3D11DeviceContext_PSSetShader(g.context, g.chroma_ps, NULL, 0);
	ID3D11DeviceContext_Draw(g.context, 3, 0);
	return 1;
}

int ottr_gpu_convert_ok(char *err, int errlen)
{
	if (g.ready)
		return 1;
	if (g.tried)
		return g.ready;
	return setup(1920, 1080, err, errlen);
}

int ottr_gpu_convert_into(const uint8_t *bgra, int width, int height, char *err, int errlen)
{
	return convert(bgra, width, height, err, errlen);
}

int ottr_gpu_convert_readback(uint8_t *nv12, const uint8_t *bgra, int width, int height,
	char *err, int errlen)
{
	if (!convert(bgra, width, height, err, errlen))
		return 0;
	D3D11_TEXTURE2D_DESC desc;
	memset(&desc, 0, sizeof desc);
	desc.Width = width;
	desc.Height = height;
	desc.MipLevels = 1;
	desc.ArraySize = 1;
	desc.Format = DXGI_FORMAT_NV12;
	desc.SampleDesc.Count = 1;
	desc.Usage = D3D11_USAGE_STAGING;
	desc.CPUAccessFlags = D3D11_CPU_ACCESS_READ;
	ID3D11Texture2D *staging = NULL;
	HRESULT hr = ID3D11Device_CreateTexture2D(g.device, &desc, NULL, &staging);
	if (failed(hr)) {
		set_err(err, errlen, "gpu: no staging texture (0x%08lx)", (unsigned long)hr);
		return 0;
	}
	ID3D11DeviceContext_CopyResource(g.context, (ID3D11Resource *)staging, (ID3D11Resource *)g.nv12);
	D3D11_MAPPED_SUBRESOURCE mapped;
	hr = ID3D11DeviceContext_Map(g.context, (ID3D11Resource *)staging, 0, D3D11_MAP_READ, 0, &mapped);
	if (failed(hr)) {
		ID3D11Texture2D_Release(staging);
		set_err(err, errlen, "gpu: cannot read the picture back (0x%08lx)", (unsigned long)hr);
		return 0;
	}
	for (int y = 0; y < height; y++)
		memcpy(nv12 + (size_t)y * (size_t)width,
			(uint8_t *)mapped.pData + (size_t)y * mapped.RowPitch, (size_t)width);
	uint8_t *chroma = nv12 + (size_t)width * (size_t)height;
	for (int y = 0; y < height / 2; y++)
		memcpy(chroma + (size_t)y * (size_t)width,
			(uint8_t *)mapped.pData + (size_t)(height + y) * mapped.RowPitch, (size_t)width);
	ID3D11DeviceContext_Unmap(g.context, (ID3D11Resource *)staging, 0);
	ID3D11Texture2D_Release(staging);
	return 1;
}

void *ottr_gpu_convert_texture(void) { return g.nv12; }

void ottr_gpu_convert_close(void) { release_all(); }
