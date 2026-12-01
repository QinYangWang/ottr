# Translation

Online subtitle translation. Local/offline models are deliberately out of scope
for now (see ROADMAP).

## Translators

One `Translator` interface:

```go
type Translator interface {
	Translate(ctx context.Context, texts []string, sourceLang, targetLang string) ([]string, error)
}
```

| Translator | ID (`trans_provider`) | Endpoint | Auth | Prompt |
|---|---|---|---|---|
| Index-Translate (default) | `index` | `https://index-translate.bilibili.com/v1` chat completions, model `Index-Translate-35B-A3B` | none | none of the user's: Ottr's own instruction (`DefaultPrompt`) |
| Google, free | `google` | `https://translate.googleapis.com/translate_a/single?client=gtx` (undocumented) | none | none |
| Google, with a key | `google` | `https://translation.googleapis.com/language/translate/v2` (Cloud Translation) | `key=` | none |
| Bing | `bing` | `https://api.cognitive.microsofttranslator.com/translate?api-version=3.0` (Microsoft Translator) | `Ocp-Apim-Subscription-Key`, `-Region` | none |
| an AI provider | its ID | its OpenAI-compatible `chat/completions` under `providers.Endpoint` | Bearer key, when one is set | `trans_prompt` |

**Google and Bing are not offered for now** (`translate.KeyedTranslators` is false):
`Offered` holds for Index-Translate alone among the first three, `UseProvider` refuses
the other two, and a choice of either saved before translates with Index-Translate. Their
translators, keys and tests stay — the tests turn the switch on (`offerKeyed`) — for
when they come back.

`Service.InUse` is what translates: `trans_provider` when it is offered or an AI
provider there is, else Index-Translate (an AI provider since removed, or Google or
Bing). `UseProvider` chooses one and refuses Bing without a key (`ErrBingKey`); `SetKeys`
saves the Google key and the Microsoft key and region, and takes a choice of Bing back
to Index-Translate when its key is cleared; `SetPrompt` saves the prompt. Each change
is read, made and written under one lock. MyMemory, offered before, is gone: a saved
`mymemory` reads as Index-Translate.

### AI providers

`internal/providers` keeps the AI providers — name, address, key and model, an
OpenAI-compatible endpoint each — as one JSON list under `ai_providers`. Translation
and summaries share them: `translate.Service.AI()` and `summary.Service.AI()` are
stores over the same rows, which keep nothing in memory, and one process-wide lock
makes their changes one at a time. `Save` needs the address and the model
(`ErrIncomplete`), names a nameless one for its host, and gives a new one an ID;
`Remove` takes one off the list, and translation and summaries then stop using it.
`providers.Catalog` is the providers the Translate page offers a card each — OpenAI,
Google Gemini, DeepSeek, OpenRouter, OpenCode Go (`opencode.ai/inference/go/openai/v1`),
Kimi and Kimi (China), Zhipu GLM, Qwen and Qwen (China), Xiaomi MiMo (its pay-as-you-go
`api.xiaomimimo.com/v1`), SiliconFlow, xAI, Mistral, Groq, and the local Ollama and LM
Studio (no key) —
each with its OpenAI-compatible base and the page its keys are got from. The entries
follow magpie's provider presets (github.com/yetone/magpie,
`internal/provider/presets.go`, MIT), cut to vendors whose chat models translate.
`PresetOf` is the entry a saved provider's address is.

`providers.Endpoint` is the base every request goes under — chat completions, for
translation and summaries, and `GET …/models` (`ListModels`): the address as typed
when its path names a version (`/v1`, Zhipu's `/v4`, Gemini's `/v1beta/openai`),
else with `/v1` after it, as a bare host or an older custom address always was. Before,
any address not ending in `/v1` was given one, so Zhipu's and Gemini's could not work.

Before the list, translation kept one custom endpoint (`trans_base_url`,
`trans_api_key`, `trans_model`) and summaries another (`llm_base_url`, `llm_api_key`,
`llm_model`). The first time the list is read and `ai_providers` has never been
written, they become its providers: the translation endpoint as `custom` (what
choosing it was saved as), the summaries' as `llm` unless it is the same endpoint,
each named for its host. Once the list is saved the old keys are not read again.

### Settings ▸ Translate

The page opens with **Summaries** and **AI prompts**, then **Translation** and **AI
providers**, and has no Save. **Translation** lists Index-Translate and the AI providers,
with In use or Use, and a settings button on each AI provider; there are no key fields.
**AI providers** is a card for each catalog entry, three to a row (two on a mid window,
one on a narrow one) — its Simple Icons mark or initial and its name on the left, with
what it is under it, and **+** on the right — then a card for each provider added by its
address, and **Custom provider** to add one that way. A connected card shows its model, and
Configure and Remove instead of +. + opens the provider's dialog: **Connect with
{name}**, a link to get its API key (a local server needs none), the **API key**,
**Fetch models**, which asks `GET {endpoint}/models` with the key, and the **Model**
dropdown of what came back (the first filled in); a list that cannot be fetched says
why and leaves a field to type the model in. A custom provider's dialog also asks for a
name and the address. **Connect** waits for the key (unless local or custom) and a
model, saying so. Configure opens the same dialog and fetches the list at once.
**Summaries** chooses the AI provider summaries use ([Summary](summary.md#configuration)).
**AI prompts** holds the translation and summary prompts, which only AI providers take.
A prompt is saved once its box is left, on Reset to default, and when the page or
Settings is left with one changed; choosing, connecting, editing and removing are saved
at once.
The transcript's **Translation** dropdown lists the same translators in its **Model**
submenu, then **Add AI provider…**, which opens the cards. Live captions and Live
Subtitles translate with the same choice.

The prompt (`trans_prompt`) is the instruction an AI provider starts from; `{source}`
and `{target}` are filled in and the numbered lines are appended to it.
`translate.DefaultPrompt` is what **Reset to default** restores, and what
Index-Translate is always sent.

### Google and Bing behavior

Without a key, Google is asked one request per non-empty line, three at a time, and
the sentences of its nested-array answer are joined; blank lines stay blank. That
endpoint is undocumented and turns away clients it takes for bots (429 and a "Sorry…"
page): the error then says to add a Cloud Translation key (`ErrGoogleRefused`). With a
key, and always for Bing, lines go a hundred per request. Language codes are mapped
(`zh→zh-CN` for Google, `zh→zh-Hans` for Bing); an unknown source is detected (`auto`
for Google, no `from` for Bing). The keyless token endpoint Microsoft Edge used
(`edge.microsoft.com/translate/auth`) answers 404 since August 2026, so Bing takes a
key. A service's error message is the error's.

### AI behavior

All segments go into one prompt: the instruction with `{source}` and `{target}`
filled in, then the numbered lines, with `temperature: 0.2`. The reply is parsed by
`parseNumberedTranslations`, which tolerates extra prose. Unparsed slots fall back to
the original text so the result never contains holes. Index-Translate is asked the
same way.

## Alignment and storage

Original and translated subtitles are stored **separately** and linked:

```
transcript(media_id) → segment(id, idx, start_ms, end_ms, text)
translation(media_id, target_lang) → translation_segment(segment_id, idx, start_ms, end_ms, original_text, translated_text)
```

`translation_segment` denormalizes `start_ms`/`end_ms`/`original_text` so a
translation row is self-contained for export, while `segment_id` preserves the
link to the source segment.

`UNIQUE(media_id, target_lang)` means one translation per target language;
re-translating replaces the previous one inside a transaction.

Supported target languages in the UI: `en`, `zh`, `ja`. The source language is
taken from the transcript row, which `asr.DetectLanguage` guessed from the text
and the user can overrule in the Transcript tab. When it is `und` (nothing to
judge by), the translation asks for `auto`: Google detects it, Bing is sent no
`from`, and the AI prompt says "from the source language".

## As a job

`StartTranslate` records a `jobs.KindTranslate` job and returns its ID; the
window shows its spinner and **Cancel** until it ends, then reads the stored
translation with `Get`. Cancelling drops the batch without writing a row.
`Translate(ctx, ...)` remains the synchronous entry point for the same work.

## Export formats

| Format ID | Output |
|---|---|
| `srt` | translated text only |
| `bilingual_srt` | translated line, then original line, per cue |
| `vtt` | translated text, `WEBVTT` header |
| `txt` | translated text, one line per cue |

## Preconditions

`Translate` requires that transcription has already produced segments and
returns `no transcript found for this media; please transcribe first`
otherwise. The UI mirrors this: the Translate tab shows a "Go to Transcript"
button when the transcript is missing.

## Testing

- `TestFormatSRT / TestFormatBilingualSRT / TestFormatVTT` — timestamp and
  line-ordering assertions.
- `TestSettingsPersist` — the choice, the keys and the prompt round-trip through
  SQLite.
- `TestDefaultProviderIsIndexTranslate` — a fresh install asks Index-Translate's
  chat completions for its model, with no key (a fake server).
- `TestOnlyAIProvidersTakeThePrompt` — an AI provider is asked with its key, model
  and the prompt; Index-Translate gets Ottr's instruction; a removed provider leaves
  Index-Translate (fake servers).
- `TestGoogleFree`, `TestGoogleCloudWithKey`, `TestBingNeedsAKey`,
  `TestMachineTranslationErrors`, `TestGoogleFreeRefusedSaysAddAKey` — each service's
  request and answer, batches of a hundred, Bing refused without a key (fake servers).
- `TestLegacyChoices` — MyMemory reads as Index-Translate; the old custom endpoint is
  the AI provider in use.
- `internal/providers`: `TestSaveListRemove`, `TestConcurrentSavesKeepEvery`,
  `TestLegacyEndpointsBecomeProviders`, `TestLegacySummaryEndpointIsItsOwnProvider`.
- `TestTranslateSettingsKeysAndPrompts`, `TestTranslateSettingsAIProviders`
  (`internal/native`) — the page saves the keys and prompts, lets Bing be used once it
  has a key, adds, uses, edits and removes an AI provider, and the Model menu lists it.
- `TestRealOnlineTranslation` — **live network call** translating `你好世界`
  through the default translator, asserting a non-empty translation is both
  returned and readable back from the database. Skips only if the endpoint is
  unreachable.

## Known limitations

- Google without a key uses an undocumented endpoint that may refuse or change; from
  some networks and clients it refuses outright, and a Cloud Translation key is the
  way through. Bing has no keyless path.
- Free Google sends one request per segment, so latency scales with subtitle count.
- Source language detection is not implemented.
