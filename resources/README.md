# Resources shipped with the app

Files here are copied into the app by `mygo build` and `mygo dev`: into
`Contents/Resources` inside a macOS `.app`, and next to the executable on
Windows and Linux. At run time `mygo.App.Path(mygo.PathResources)` is that
directory.

## The ASR runtime

Transcription invokes the pinned `crispasr` binary as a zero-cgo sidecar with
`firered-vad.gguf` for voice activity detection: `internal/asr` looks in
`resources/bin` first and falls back to the user's bin folder for a manual
install.

Put the files in the directory of each platform the app is built for
(`mygo build -platform ...`), laid out like this:

```
resources/
├── windows-amd64/bin/
│   ├── crispasr.exe
│   └── firered-vad.gguf
├── darwin-arm64/bin/
│   ├── crispasr
│   └── firered-vad.gguf
├── darwin-amd64/bin/            (same files, Intel builds)
├── linux-amd64/bin/
│   ├── crispasr
│   └── firered-vad.gguf
└── linux-arm64/bin/             (same files, ARM64 builds)
```

Run `go run ./cmd/setup -engine crispasr` to download and SHA-256 verify both
the pinned `crispasr` release binary and `firered-vad.gguf`.

The build signs these files along with the app, so an installed Ottr needs no
separate ASR install and no `PATH` change. A platform directory with no files
in it is ignored; building for a platform whose directory is missing produces
an app that runs without ASR and says so.

## Models are not here

Model weights are the user's, and large: they stay in `<userData>/models`,
chosen in Settings. Nothing in this directory replaces that.
