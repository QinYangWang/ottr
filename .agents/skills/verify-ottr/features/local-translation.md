# Local translation

## Sub-features

- Translate numbered lines in order into the selected target language.
- Preserve valid names and numeric content.
- Retry obvious source echoes or wrong-script responses once, then fail rather
  than presenting the source as a translation.
- Apply optional source correction and OCR context only where supported.

## How to get to it (user POV)

Choose an installed local model and target language in Settings or Live
Subtitles, then translate a transcript or listen to translated live captions.

## Driving it with fake servers and real models

Use `internal/translate` fake OpenAI-compatible servers for request prompts,
batching, retries, parsing, proofreading and failure behavior. For model
changes, also run the selected installed GGUF through `llama-server` with a
small versioned language matrix and retain model ID, source/target, input and
output. Review translation samples; automatic script checks cover language
mismatch, not semantic quality.

## Gotchas

A fake server cannot establish a real model's accuracy or latency. Do not claim
that a retry heuristic fixes model quality without a real-model run. Avoid
publishing private transcript/model evaluation content.
