# Live ASR replay

Use short, authorized local clips and checked original-language transcripts.
Place each MP4 (AAC-LC), WAV, MP3, M4A or FLAC next to a UTF-8 SRT with
the same stem in a separate folder outside the checkout. Keep one spoken
transcript per cue. Remove translation lines, speaker labels, non-speech
tags and duplicate rolling captions. Match the recording and reference
boundaries. A subtitle burned into video needs a checked text export first.
No media is downloaded by the test.

For candidate listening material see [Taiwan night market](https://www.youtube.com/watch?v=HyxXItSF3Co),
[Sendai interviews](https://www.youtube.com/watch?v=qzzweIQoIOU) and
[London interviews](https://www.youtube.com/watch?v=DDjWTWHHkpk).
Check rights, noise, subtitle fidelity and availability separately.
These are single-language controls. Use actual bilingual speech for
code-switching, including switches inside a sentence.

## Windows PowerShell

From the repository root with the Windows runtime and Cohere Nano Q8 installed,
substitute the real model and fixture paths.

```powershell
$bin = Join-Path $PWD 'resources/windows-amd64/bin'
$env:OTTR_REPLAY_BIN = Join-Path $bin 'crispasr.exe'
$env:OTTR_REPLAY_VAD = Join-Path $bin 'firered-vad.gguf'
$env:OTTR_REPLAY_NANO = 'D:\models\cohere-transcribe-2-nano-q8_0.gguf'
$env:OTTR_REPLAY_DIR = 'D:\speech-fixtures'
$env:OTTR_REPLAY_REPEAT = '3'
go test ./internal/asr -run '^TestLiveReplay$' -v -timeout 2h -count=1
```

On macOS export the same variables with absolute local paths and use
the matching darwin-arm64 or darwin-amd64 runtime and crispasr without .exe.
The test runs at 1× speed. Allow time for all clips and repetitions.

## Compare

1. Keep model and preset fixed. Compare OTTR_LIVE_THREADS=2 and
   OTTR_LIVE_STEP_MS=800 against 4 and 1200. Only change one at a time
   to isolate effects. The replay uses Auto and the mixed speech preset.
2. Leave OTTR_REPLAY_SNR_DB unset for the original. Then run with 15, 10
   and 5 for seeded white noise relative to full-clip RMS before clipping.
   This isolates noise sensitivity but cannot imitate competing speakers.
3. Repeat a one-minute clip 30 times to compare the first and last five runs
   in one process. Each round includes a three-second silence. Final events
   are assigned by their audio start time. If input drops, the timeline is
   unreliable and the test fails.
4. CER is character edit distance divided by reference characters after
   case folding and removal of punctuation and spaces. It includes English
   characters, not word errors. Traditional and simplified spellings differ.
   Set OTTR_REPLAY_MAX_CER to a baseline percentage for a regression gate.
   Missing final text and dropped packets fail even without a threshold.
5. final_p95_ms measures final arrival relative to ASR speech end including
   silence and startup. Kana and Latin counts show output/reference totals.
   They flag possible script loss, not language correctness. Listen and
   inspect any suspected switches. This exercises the streaming sink and
   real model, excluding device capture, UI, translation and the mixer.
