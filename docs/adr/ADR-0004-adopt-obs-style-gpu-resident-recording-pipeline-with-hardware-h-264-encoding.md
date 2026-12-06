# ADR-0004: Adopt OBS-style GPU-resident recording pipeline with hardware H.264 encoding

**Summary.** In the context of 4K screen recording on Windows, facing a ~1.7 GB
RAM spike and CPU saturation caused by CPU readback plus Media Foundation's
software H.264 encoder, we decided for an OBS-style GPU-resident recording
pipeline — preferring hardware async D3D11 Media Foundation H.264 encoders
(NVENC / Intel QSV / AMD AMF) with GPU color conversion (`ID3D11VideoProcessor`)
and automatic fallback to the synchronous software MFT — to cut 4K recording
RAM and CPU overhead dramatically while keeping all media work in process with
no FFmpeg ([ADR-0002](ADR-0002-keep-all-media-work-in-process-with-no-ffmpeg.md)).

- **Status**: accepted
- **Date**: 2026-12-04
- **Deciders**: QinYangWang (owner)
- **Owner**: QinYangWang
- **Applies to**: `internal/media/**`, `internal/capture/**`, `internal/native/app.go`
- **Related**: [ADR-0002](ADR-0002-keep-all-media-work-in-process-with-no-ffmpeg.md), [recording.md](../recording.md), [research.md#recording-pipeline-next](../research.md#recording-pipeline-next)

## Context

Observed on Windows 11 with a 4K display on 2026-12-04:
- Starting a 12-second recording pushed `studio.exe` from ~253 MB idle to
  **1,730.9 MB** (~1.73 GB).
- Two structural bottlenecks caused this:
  1. `internal/media/encode_windows.c` explicitly skipped every
     `MF_SA_D3D11_AWARE` hardware encoder and forced Microsoft's synchronous
     software H.264 MFT (`msmpeg2venc.dll`), which allocates a large internal
     4K reference/lookahead pool (~600–900 MB) and saturates CPU.
  2. `internal/capture/recorder.go` opened a second WGC stream for live
     preview alongside the recording stream, doubling 4K staging + Go BGRA
     ring allocations (~150–200 MB).

OBS Studio records 4K 60 FPS at ~150–250 MB RAM and <3% CPU by keeping frames
GPU-resident: WGC `ID3D11Texture2D` → GPU color-space conversion (BGRA→NV12) →
hardware encoder (NVENC / QSV / AMF) → compressed bitstream to the MP4 muxer,
sharing the same GPU capture stream with preview.

**Requirements addressed**

- Keep all media capture, encoding and muxing in process with no FFmpeg
  ([ADR-0002](ADR-0002-keep-all-media-work-in-process-with-no-ffmpeg.md)).
- Prefer hardware D3D11 H.264 encoding (NVENC / QSV / AMF) on Windows with
  low-latency settings so 4K recording runs in bounded memory and low CPU.
- Fall back automatically to the synchronous software H.264 MFT on VMs,
  CI runners, or machines whose GPU driver lacks or rejects hardware H.264.
- Never open a second WGC capture stream for preview while recording; share
  the single capture stream.

## Decision drivers

- Eliminate the ~600–900 MB software H.264 4K frame pool and CPU bottleneck.
- Keep zero external media dependencies (pure Windows D3D11 + Media Foundation).
- Preserve deterministic CI and headless VM compatibility via automatic
  software fallback.
- Lay the clean D3D11 foundation (`ID3D11Device` + `IMFDXGIDeviceManager` +
  `ID3D11VideoProcessor`) so WGC zero-copy texture handoff and `mygo`
  DirectComposition `EmbedView` zero-copy preview plug in incrementally.

## Considered options

| Option | Pros | Cons | Verdict |
| --- | --- | --- | --- |
| OBS-style D3D11 GPU pipeline (hardware async H.264 MFT + `ID3D11VideoProcessor` BGRA→NV12, auto-fallback to software MFT) | Uses NVENC/QSV/AMF on real GPUs; slashes 4K RAM & CPU; zero FFmpeg; safe fallback on CI/VMs | Requires async MFT event loop (`IMFMediaEventGenerator`) and `IMFDXGIDeviceManager` in `encode_windows.c` | chosen |
| Keep software-only MFT and downscale 4K to 1080p | Small diff | Degrades recording quality; still burns CPU and software encoder memory | rejected |
| Direct vendor SDKs (NVENC / AMF / QSV separately) | Maximum per-vendor tuning | Three separate SDKs/headers/ABIs to maintain | rejected: Media Foundation hardware MFT wraps all three uniformly |
| Bundle FFmpeg with hardware encoders | Ready-made wrappers | Violates [ADR-0002](ADR-0002-keep-all-media-work-in-process-with-no-ffmpeg.md) | rejected |

## Decision

Ottr's Windows recording pipeline follows OBS Studio's GPU-resident architecture
using native Windows D3D11 and Media Foundation APIs:

1. **Single capture stream**: recording opens one WGC stream and feeds both
   the encoder and the live preview from it (no duplicate capture session).
2. **Hardware-first async H.264 MFT**: `internal/media/encode_windows.c`
   creates a multithreaded D3D11 device (`D3D11_CREATE_DEVICE_VIDEO_SUPPORT`)
   and `IMFDXGIDeviceManager`, enumerates hardware H.264 encoders first
   (`MFT_ENUM_FLAG_HARDWARE | MFT_ENUM_FLAG_SORTANDFILTER`), unlocks async
   operation (`MF_TRANSFORM_ASYNC_UNLOCK`), binds `MFT_MESSAGE_SET_D3D_MANAGER`,
   sets low-latency mode (`CODECAPI_AVLowLatencyMode`), and drives the encoder
   through `IMFMediaEventGenerator` (`METransformNeedInput` /
   `METransformHaveOutput`).
3. **GPU color conversion**: when hardware encoding is active, BGRA→NV12
   conversion runs on the GPU via `ID3D11VideoDevice` / `ID3D11VideoProcessor`
   into a small ring of D3D11 NV12 textures wrapped as `IMFMediaBuffer` via
   `MFCreateDXGISurfaceBuffer`.
4. **Automatic software fallback**: if hardware MFT enumeration, D3D11 device
   creation, type negotiation, or `ID3D11VideoProcessor` setup fails (for
   example on GitHub Actions Windows runners without a hardware GPU), the
   encoder transparently falls back to the synchronous software H.264 MFT.
5. **Incremental zero-copy path**: once the hardware encoder and `mygo`
   DirectComposition `EmbedView` (`patches/mygo-windows-embedview.patch`) are
   active, WGC `ID3D11Texture2D` frames can be passed straight to both the
   video processor and preview SwapChain with zero CPU readback.

## Consequences

**Positive**

- 4K recording uses hardware NVENC / QSV / AMF instead of CPU software encoding,
  drastically lowering both peak RAM and CPU usage.
- Single WGC stream removes ~150–200 MB of duplicate capture buffers.
- CI runners and GPU-less VMs keep working with zero configuration via
  automatic software fallback.

**Negative — accepted on purpose**

- Hardware MFTs vary slightly across NVIDIA, Intel and AMD drivers (e.g.,
  `METransformStreamChange` handling, `AVLowLatencyMode` support), so every
  hardware setup step must fail cleanly into software fallback.
- `encode_windows.c` grows to support both async D3D11 MFTs and synchronous
  software MFTs.

## Implementation and enforcement

- [`internal/media/encode_windows.c`](../../internal/media/encode_windows.c) — D3D11 device manager, `ID3D11VideoProcessor` BGRA→NV12, hardware async H.264 MFT + software fallback.
- [`internal/capture/recorder.go`](../../internal/capture/recorder.go) — single WGC stream shared by encoder and preview.
- [`docs/recording.md`](../recording.md) — updated pipeline description.
- Check: `docs/REVIEW.md` — hardware encoder falls back cleanly to software MFT when no D3D11 hardware encoder is available.
