# MyGo audiocapture vs Ottr's audio DSP

Ottr's own DSP (`internal/capture`, `internal/asr`) and MyGo's
[audiocapture plugin](https://mygo.run/zh/docs/plugins/audiocapture) run the
same workloads, 10 ms packets as WASAPI delivers them, under the same
benchmark names. This is its own module because the plugin ships only with
MyGo 1.0 (`v1.0.0-beta.13`), while Ottr is on MyGo 0.11.1.

```sh
go test -run '^$' -bench Audio -count 10 ./internal/capture ./internal/asr > ottr.txt
(cd bench/audiocapture && go test -run '^$' -bench Audio -count 10 . > ../../plugin.txt)
benchstat -ignore pkg ottr=ottr.txt plugin=plugin.txt
```

Results (Linux amd64, Intel Xeon, 4 vCPU, Go 1.27.5):

| Workload (per 10 ms packet) | Ottr | Plugin | Allocs Ottr → plugin | Quality Ottr → plugin |
|---|---|---|---|---|
| Level (RMS), 48 kHz stereo | 1.09 µs | 1.45 µs (+34%, also peak/dB) | 0 → 0 | same |
| Resample 44.1 → 48 kHz stereo (mixer) | 5.6 µs | 47.0 µs (8.4×) | 0 → 0 | 15 kHz image −11.5 → −87.4 dBc |
| Resample 48 kHz stereo → 16 kHz mono (ASR) | 2.3 µs | 36.7 µs (16×) | 8 → 0 | 10 kHz alias −0.0 → −71.3 dBc |
| WAV write, 16-bit 48 kHz stereo | 8.0 µs | 5.5 µs (−31%) | 1 → 0 | same |

Every plugin path costs under 0.5% of one core in real time (47 µs per 10 ms).
Its gain is quality, not speed: Ottr's linear resamplers have no anti-alias
filter, so anything above 8 kHz folds into the speech band the recognizer
hears at full level, and 44.1 kHz devices leave audible images in the mix.
