# Models

Ottr **discovers and validates** the model files on disk, and can fetch the
supported ones itself: Settings ▸ Speech & translation lists every model Ottr accepts,
with the archive each download comes from pinned by URL and SHA-256. A model
placed on disk by hand is found the same way, so provenance stays under the
user's control.

## Directory layout

```
<userData>/
  bin/
    sherpa-onnx-c-api.dll    the pinned native library
    onnxruntime.dll          + onnxruntime_providers_shared.dll, beside it

resources/                   what a packaged app carries (see resources/README.md)
  windows-amd64/bin/         merging into the app's own bin/ for that target
  darwin-arm64/bin/
  linux-amd64/bin/
  models/
    sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17/
      model.int8.onnx
      tokens.txt
    sherpa-onnx-funasr-nano-int8-2025-12-30/
      encoder_adaptor.int8.onnx
      llm.int8.onnx
      embedding.int8.onnx
      Qwen3-0.6B/
        tokenizer.json
    sherpa-onnx-qwen3-asr-0.6B-int8-2026-03-25/
      conv_frontend.onnx
      encoder.int8.onnx
      decoder.int8.onnx
      tokenizer/
        vocab.json  merges.txt  tokenizer_config.json
```

`models.Manager` is constructed with `(modelsDir, binDir)` and pointed at those
paths in `main.go` after `PathUserData` resolves.

## Native runtime

Transcription calls sherpa-onnx in process through its C API, so what is needed
is the **library**, not an executable:

| OS | file |
|---|---|
| Windows | `sherpa-onnx-c-api.dll` |
| macOS | `libsherpa-onnx-c-api.dylib` |
| Linux | `libsherpa-onnx-c-api.so` |

`Service.RuntimeStatus` looks in three places, in this order:

1. the app's merged resources, `resources/bin` — what a packaged install uses;
2. the current platform's resource directory, such as
   `resources/windows-amd64/bin` — what `go run` uses directly;
3. the configured bin directory, `%APPDATA%\Ottr\bin` by default — where a
   user installs it by hand.

Nothing on `PATH` is loaded: a library from there could be any build with any
dependencies. On Windows the library's own folder is searched for its
dependencies (`onnxruntime.dll`) and `PATH` is not; macOS and Linux builds
should set `@rpath` / `$ORIGIN` deliberately. The library stays loaded for the
life of the process.

**Version: 2.0.1.** `internal/asr/native/sherpa_c_api_v2.0.1.h` is a verbatim copy
of `sherpa-onnx/c-api/c-api.h` from that release, and the shim compiles
sherpa-onnx's configuration structs from it rather than declaring them by hand —
hand-copied layouts were wrong twice before it was vendored.

That header is why the version is recorded rather than looked up: the structs
are the ABI. What is pinned is not a version number but **bytes**: each release
in `internal/asr/nativeassets.go` lists its six archives with their SHA-256, and
only those can be installed. The header, the archive table and what the real
model test accepts have to agree, so a release is adopted deliberately:

1. download its archives, put their digests in `releases`, and make it `Current`;
2. drop the new `c-api.h` in as `native/sherpa_c_api_v<version>.h` and switch the
   shim's include;
3. run the real-model tests.

An older release stays installable by name (`-version v1.13.8`), and if its
header is gone from the tree the shim would have to go back with it — the structs
compiled in are those of `Current`.

1.13.8 → 2.0.1 needed no code change: every struct the shim fills —
`SherpaOnnxOnlineRecognizerConfig`, `SherpaOnnxOnlineModelConfig`,
`SherpaOnnxOnlineRecognizerResult` — is byte-identical between them, all the
entry points are exported by both, and the same audio recognizes to the same
text. The only structural change was an offline field Ottr does not use.

A missing library is an honest ASR error naming the directories searched, never
a startup failure: recording, importing and the rest of the window work without
it.

### Packaging

The library ships **with** the app: the build for each platform goes in
`resources/<goos>-<goarch>/bin/`, and `mygo build -platform ...` merges it in
and signs it, so nothing has to be installed separately. Model weights are not
shipped — they are the user's, and stay in `<userData>/models`.

`CGO_ENABLED=1` is needed for both `go tool mygo build` and `go tool mygo dev`,
because the wrapper is C. The tool defaults to `CGO_ENABLED=0`, so set it for
every command; a `CGO_ENABLED=0` build has no ASR at all. It is also what makes
cross-compiling need a C toolchain for the target, though not for each target's
libraries: those are simply files.

The app icon is `internal/native/icon.png` — one file, named by `icon` in
`mygo.json` for the built executable and embedded (`native.AppIcon`) so a
`go run` window sets it too. It is rendered from `internal/native/icon.svg`, its
source, with `OTTR_ICON=1 go test ./internal/native -run TestRenderAppIcon`: a
1024px tile of the Hairline shell's greys on a hairline, the wordmark's "o" and
its blue dot, see-through round the tile (`TestAppIconIsSeeThrough`).

### Fetching the libraries: `cmd/setup`

Nobody has to find the right release archive by hand.
`cmd/setup` downloads the pinned release for the platforms of a build, checks
every archive against its recorded SHA-256, and unpacks only the libraries into
the right platform directory:

```sh
go run ./cmd/setup                                  # this machine
go run ./cmd/setup -platform windows/amd64,darwin/arm64,linux/amd64
go run ./cmd/setup -platform all                     # every pinned platform
go run ./cmd/setup -check -platform all              # report, download nothing
```

| Flag | Meaning |
|---|---|
| `-platform` | `os/arch` separated by commas, or `all`; default this machine |
| `-out` | the resources directory (default `resources`); files land in `<out>/<os>-<arch>/bin` |
| `-cache` | where archives are cached (default the user cache directory) |
| `-check` | only say what is missing; exit 1 if anything is |
| `-force` | replace files that are already there |
| `-quiet` | print only warnings and errors |
| `-targets` | list the platforms that can be installed |

It installs the newest release this build records — `-version` (or
`OTTR_SHERPA_VERSION`) chooses another that is recorded, such as `v1.13.8`, and
a tag that is not recorded is refused rather than downloaded, because nothing
about it has been checked.

It is idempotent — a complete directory is left alone — and archives are cached
by name and checked by content, so a pipeline that builds several platforms
downloads each release once. `-check` is what a pipeline runs to fail early,
before a long build. The pinned table lives in `internal/asr/nativeassets.go`: the release, each
platform's archive, and its SHA-256. A release re-uploaded under the same name
therefore fails loudly instead of installing unchecked code.

A CI job is then two commands:

```sh
go run ./cmd/setup -platform all
CGO_ENABLED=1 go tool mygo build -platform windows/amd64,darwin/arm64,linux/amd64
```

The archives used are the smallest official builds that contain the C API and
its onnxruntime — the `-lib` variants, without TTS and without example programs.

For `v2.0.1` these are:

| Target | Archive |
|---|---|
| windows/amd64 | `sherpa-onnx-v2.0.1-win-x64-shared-MT-Release-no-tts-lib.tar.bz2` |
| windows/arm64 | `sherpa-onnx-v2.0.1-win-arm64-shared-MT-Release-no-tts-lib.tar.bz2` |
| darwin/amd64 | `sherpa-onnx-v2.0.1-osx-x64-shared-no-tts-lib.tar.bz2` |
| darwin/arm64 | `sherpa-onnx-v2.0.1-osx-arm64-shared-no-tts-lib.tar.bz2` |
| linux/amd64 | `sherpa-onnx-v2.0.1-linux-x64-shared-no-tts-lib.tar.bz2` |
| linux/arm64 | `sherpa-onnx-v2.0.1-linux-aarch64-shared-cpu-lib.tar.bz2` |

The files these install are the ones `RuntimeStatus` loads and the ones the
version's own binaries link against, so a packaged app is self-contained:
`sherpa-onnx-c-api.dll` with `onnxruntime.dll` and
`onnxruntime_providers_shared.dll` on Windows, and the `libsherpa-onnx-c-api` /
`libonnxruntime` pair elsewhere.

## Silero VAD

Live subtitles end a line where the speaker pauses, and tell where that is with
[Silero VAD](https://github.com/snakers4/silero-vad) (MIT): loudness alone hears
no pause under music, and every line then ran to the 12 s limit. The model is
one file, `silero_vad.onnx`, and it ships with the app as the libraries do:
`cmd/setup` puts it beside them in `resources/<os>-<arch>/bin`, and
`Service.VADModel` looks for it in the same folders as the library, in the same
order (a hand install goes in `%APPDATA%\Ottr\bin`). Without it live subtitles
still work, telling pauses by loudness.

| File | Source | Size | SHA-256 |
|---|---|---|---|
| `silero_vad.onnx` | sherpa-onnx `asr-models` release | 643,854 bytes | `9e2449e1087496d8d4caba907f23e0bd3f78d91fa552479bb9c23ac09cbb1fd6` |

The digest is in `vadAsset` (`internal/asr/nativeassets.go`); `go run
./cmd/setup -check` fails while the file is missing.

## Model validation

`FindASRModel` scans each candidate directory (configured models dir, then
`%APPDATA%\Ottr\models`, then `<exeDir>/models`, then `./models`) and inspects
each subdirectory with `inspectASRDir`:

- Only SenseVoice, FunASR Nano and Qwen3 ASR are accepted.
- SenseVoice needs non-empty `tokens.txt` and `model*.onnx`.
- FunASR Nano needs `encoder_adaptor*.onnx`, `llm*.onnx`, `embedding*.onnx`
  and a tokenizer directory.
- Qwen3 ASR needs `conv_frontend*.onnx`, `encoder*.onnx`, `decoder*.onnx`
  and a tokenizer directory. `.int8.onnx` is preferred where available.
- The tokenizer directory is `Qwen3-0.6B/` (FunASR Nano's archive),
  `tokenizer/` holding `vocab.json` (Qwen3 ASR's archive, which has no
  `tokenizer.json`), or the model folder itself when it holds `tokenizer.json`
  or `vocab.json`. Before `tokenizer/` was read, every Qwen3 ASR download was
  refused after it arrived ("not a supported … model").
- total size is summed for display.

A directory missing any file is skipped with the reason recorded, so the final
error explains what was wrong with the last candidate rather than just "not
found".

`ListModels` returns `[]Info{ID, Name, Kind, Path, SizeBytes, Installed, Error}`
for every subdirectory, marking `Installed` only when validation passes and
carrying the validation error otherwise.

`Available` is what the settings page shows: every pinned entry in catalog
order, each copy on disk as its own row (the chosen one first), and the size to
download for an entry that has none. A copy belongs to the entry its folder is
named for, else to the first entry of its family (one placed by hand). A folder that is not one of
the supported families is not offered.

The pinned archives (`supported` in `internal/models/download.go`), all from
sherpa-onnx's `asr-models` release:

| Model | Archive | Size | SHA-256 |
|---|---|---|---|
| SenseVoice Small (zh · en · ja · ko · yue) | `sherpa-onnx-sense-voice-zh-en-ja-ko-yue-int8-2024-07-17` | 163 MB | `7d1efa21…fd347e` |
| FunASR Nano (zh · en) | `sherpa-onnx-funasr-nano-int8-2025-12-30` | 842 MB | `eb43d7cc…c9476b` |
| Qwen3 ASR 0.6B (52 languages) | `sherpa-onnx-qwen3-asr-0.6B-int8-2026-03-25` | 879 MB | `393f8a14…78ee96` |


## Downloading a model

The supported models are listed whether or not they are on disk. A
missing one shows a `Download` button; its archive arrives in the background
while the row shows a progress bar and the bytes fetched, then `Unpacking…`
past `InstallUnpacksAt`, and the model is used
as soon as it is the only one installed.

`Manager.Download` / `Manager.Install` (`internal/models/download.go`) stream
the archive to a temporary file in the models directory, hash it, and compare
the digest with the one in `supported` before unpacking anything. The reported
fraction covers the whole install: the archive arriving is `InstallUnpacksAt`
of it and checking plus unpacking the rest, measured by how much of the
archive the decompressor has worked through — the unpack is the slow part on
the big models, so the bar does not sit at 100% while it runs. A mismatch,
a short read or an archive entry that would escape the folder aborts the
install and leaves nothing behind. The archive's own top folder is dropped, so
the files land where `inspectASRDir` looks for them, and the result is validated
again before it is renamed into `<modelsDir>/<model>`.

Only the pinned archives install: another release is a change to the table, not
a runtime choice. The same table is why a download can be trusted without
asking the user to check a checksum.

## Deleting a model and moving the models folder

Each downloaded model's row in **Settings ▸ Speech & translation** has a trash button; it
asks in the row (Delete this model? Cancel / Delete) before `Manager.Delete` removes
the folder. Only a supported model's folder directly in the models folder is
deleted; a deleted chosen model is chosen no more, so the first one left is used.

**Change…** beside the models folder picks another folder, and `Manager.MoveTo`
moves every downloaded model there with it (`internal/models/location.go`): a
rename where the folders share a volume, a copy otherwise, with the share of bytes
moved shown under the folder. If any model cannot be moved, those already moved go
back and nothing changes. Once all are there, the folder is remembered in
`settings.models_dir` (which `Open` reads over the default `SetDirs` gave), the
chosen model points at its moved copy, and copied originals are deleted. A folder
already holding a model of the same name, or one inside the current folder, is
refused; Change… is disabled while a model downloads.

## Choosing a model

The user chooses in **Settings ▸ Speech & translation**, in the main window's sidebar.
The list shows every supported model with its languages and size, `In use`,
`Use this model`, or `Download`; a running download shows its progress in the
row and `Try again` if it failed. A first launch with no model opens that
page on its own, with a callout saying what to download. `Open folder` opens the models directory and
`Re-check` looks again after a model is placed there by hand.

`Manager.Select(dir)` writes `settings.asr_model_dir` and `Open(db)` reads it
back, so the choice survives a restart. `FindASRModel` then returns that model
and nothing else: if it was deleted or broken, transcription fails naming the
directory instead of quietly using a different model. With no choice made, the
first valid directory is used, as before.

GPU selection is still absent: the recognizer is configured with
`provider = "cpu"` and two threads, and no build with CUDA providers is
shipped.


## Licensing and distribution notes

- The 14M Chinese Zipformer used during development is Apache-2.0.
- Model weights are **not** bundled with Ottr; the user supplies them.
- The `sherpa-onnx-c-api` library and `onnxruntime` are also user-supplied at
  this stage; shipping them is a packaging task (ROADMAP) and must respect
  their licenses (both Apache-2.0).

## Testing

- `TestManagerNoModels` — empty directory yields an empty list and a clear error
  from `FindASRModel`.
- `TestManagerDetectsModel` — a directory with the four required files is
  detected as installed, and the reported size equals the sum of file sizes.
- `TestSelectedModelIsUsedAndRemembered` — a chosen model is what
  `FindASRModel` returns, another `Manager` reads the same choice from the
  settings table, and a chosen model that lost a file reports that instead of
  falling back.
- `TestModelsPageChoosesAModel` — the page lists models, shows why a folder is
  unusable and that the native runtime is missing, and `Use` changes which model
  is in use.
- `TestTranscribeRealModel` — uses the genuinely installed model and library to
  run recognition.
- `TestQwen3ASRArchiveLayout`, `TestFunASRNanoArchiveLayout` — each pinned
  archive's layout is read as its family, with the tokenizer folder sherpa-onnx
  takes.
