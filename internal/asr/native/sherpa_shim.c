// sherpa_shim.c loads the sherpa-onnx C API at run time and exposes the few
// calls Ottr makes as a small C ABI of its own. Loading at run time is what
// keeps ASR optional: a missing library becomes an error Go can report instead
// of an OS error that stops the program before it can show one.
//
// Configuration structs come from the vendored copy of sherpa-onnx's own
// c-api.h at the pinned version (sherpa_c_api_v2.0.1.h), so their layout is
// never guessed. Functions reach the library only through the pointers
// resolved below, never through the import library.

#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#if defined(_WIN32)
#include <windows.h>
typedef HMODULE shim_lib;
#else
#include <dlfcn.h>
#include <unistd.h>
typedef void *shim_lib;
#endif

#define SHERPA_ONNX_BUILD_MAIN_LIB
#include "sherpa_c_api_v2.0.1.h"

typedef struct {
  float start;
  float end;
  int32_t speaker;
} OttrDiarizationSegment;

typedef struct {
  const char *(*version)(void);

  const SherpaOnnxOnlineRecognizer *(*online_create)(
      const SherpaOnnxOnlineRecognizerConfig *);
  void (*online_destroy)(const SherpaOnnxOnlineRecognizer *);
  const SherpaOnnxOnlineStream *(*online_stream_create)(
      const SherpaOnnxOnlineRecognizer *);
  void (*online_stream_destroy)(const SherpaOnnxOnlineStream *);
  void (*online_stream_accept)(const SherpaOnnxOnlineStream *, int32_t,
                               const float *, int32_t);
  int32_t (*online_stream_ready)(const SherpaOnnxOnlineRecognizer *,
                                 const SherpaOnnxOnlineStream *);
  void (*online_stream_decode)(const SherpaOnnxOnlineRecognizer *,
                               const SherpaOnnxOnlineStream *);
  const SherpaOnnxOnlineRecognizerResult *(*online_stream_result)(
      const SherpaOnnxOnlineRecognizer *, const SherpaOnnxOnlineStream *);
  void (*online_result_destroy)(const SherpaOnnxOnlineRecognizerResult *);
  int32_t (*online_stream_endpoint)(const SherpaOnnxOnlineRecognizer *,
                                    const SherpaOnnxOnlineStream *);
  void (*online_stream_reset)(const SherpaOnnxOnlineRecognizer *,
                              const SherpaOnnxOnlineStream *);
  void (*online_stream_finish)(const SherpaOnnxOnlineStream *);

  const SherpaOnnxOfflineRecognizer *(*offline_create)(
      const SherpaOnnxOfflineRecognizerConfig *);
  void (*offline_destroy)(const SherpaOnnxOfflineRecognizer *);
  const SherpaOnnxOfflineStream *(*offline_stream_create)(
      const SherpaOnnxOfflineRecognizer *);
  void (*offline_stream_destroy)(const SherpaOnnxOfflineStream *);
  void (*offline_stream_set_option)(const SherpaOnnxOfflineStream *,
                                    const char *, const char *);
  void (*offline_stream_accept)(const SherpaOnnxOfflineStream *, int32_t,
                                const float *, int32_t);
  void (*offline_stream_decode)(const SherpaOnnxOfflineRecognizer *,
                                const SherpaOnnxOfflineStream *);
  void (*offline_streams_decode)(const SherpaOnnxOfflineRecognizer *,
                                 const SherpaOnnxOfflineStream *const *,
                                 int32_t);
  const SherpaOnnxOfflineRecognizerResult *(*offline_stream_result)(
      const SherpaOnnxOfflineStream *);
  void (*offline_result_destroy)(const SherpaOnnxOfflineRecognizerResult *);

  const SherpaOnnxOfflineSpeakerDiarization *(*diarization_create)(
      const SherpaOnnxOfflineSpeakerDiarizationConfig *);
  void (*diarization_destroy)(const SherpaOnnxOfflineSpeakerDiarization *);
  const SherpaOnnxOfflineSpeakerDiarizationResult *(*diarization_process)(
      const SherpaOnnxOfflineSpeakerDiarization *, const float *, int32_t);
  int32_t (*diarization_num_speakers)(
      const SherpaOnnxOfflineSpeakerDiarizationResult *);
  int32_t (*diarization_num_segments)(
      const SherpaOnnxOfflineSpeakerDiarizationResult *);
  const SherpaOnnxOfflineSpeakerDiarizationSegment *(*diarization_sorted)(
      const SherpaOnnxOfflineSpeakerDiarizationResult *);
  void (*diarization_destroy_result)(
      const SherpaOnnxOfflineSpeakerDiarizationResult *);
  void (*diarization_destroy_segments)(
      const SherpaOnnxOfflineSpeakerDiarizationSegment *);

  const SherpaOnnxSpeakerEmbeddingExtractor *(*embedding_create)(
      const SherpaOnnxSpeakerEmbeddingExtractorConfig *);
  void (*embedding_destroy)(const SherpaOnnxSpeakerEmbeddingExtractor *);
  int32_t (*embedding_dim)(const SherpaOnnxSpeakerEmbeddingExtractor *);
  const SherpaOnnxOnlineStream *(*embedding_stream)(
      const SherpaOnnxSpeakerEmbeddingExtractor *);
  int32_t (*embedding_ready)(const SherpaOnnxSpeakerEmbeddingExtractor *,
                             const SherpaOnnxOnlineStream *);
  const float *(*embedding_compute)(const SherpaOnnxSpeakerEmbeddingExtractor *,
                                    const SherpaOnnxOnlineStream *);
  void (*embedding_free)(const float *);

  const SherpaOnnxVoiceActivityDetector *(*vad_create)(
      const SherpaOnnxVadModelConfig *, float);
  void (*vad_destroy)(const SherpaOnnxVoiceActivityDetector *);
  void (*vad_accept)(const SherpaOnnxVoiceActivityDetector *, const float *,
                     int32_t);
  int32_t (*vad_detected)(const SherpaOnnxVoiceActivityDetector *);
  void (*vad_clear)(const SherpaOnnxVoiceActivityDetector *);

} api_t;

static api_t *g_api;
static char g_error[1024];

static void set_error(const char *msg, const char *detail) {
  if (detail && detail[0]) {
    snprintf(g_error, sizeof(g_error), "%s: %s", msg, detail);
  } else {
    snprintf(g_error, sizeof(g_error), "%s", msg);
  }
}

static int load_lib(const char *path, shim_lib *out) {
#if defined(_WIN32)
  // A UTF-8 path becomes UTF-16 here, so a library or model may live under any
  // name. The library's dependencies (onnxruntime) sit beside it, so its own
  // folder is searched for them; PATH never is.
  wchar_t wide[32768];
  if (MultiByteToWideChar(CP_UTF8, 0, path, -1, wide, 32768) <= 0) return 0;
  *out = LoadLibraryExW(wide, NULL, LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR |
                                       LOAD_LIBRARY_SEARCH_DEFAULT_DIRS);
  if (!*out) *out = LoadLibraryExW(wide, NULL, 8);  // loaders without flags
#else
  *out = dlopen(path, RTLD_NOW | RTLD_LOCAL);
#endif
  return *out != NULL;
}

static void *sym(shim_lib lib, const char *name) {
#if defined(_WIN32)
  return (void *)GetProcAddress(lib, name);
#else
  return dlsym(lib, name);
#endif
}

static void save_lib_dir(const char *path);

// sherpa_api_load loads the library at path (UTF-8) and resolves the function
// table. The library stays loaded for the life of the process; recognizers and
// streams are still freed one owner at a time.
const api_t *sherpa_api_load(const char *path) {
  shim_lib lib;
  api_t *a;
  if (g_api) return g_api;
  if (!path || !path[0]) {
    set_error("no sherpa-onnx library path", NULL);
    return NULL;
  }
  if (!load_lib(path, &lib)) {
    set_error("cannot load the sherpa-onnx library", path);
    return NULL;
  }
  a = (api_t *)calloc(1, sizeof(api_t));
  if (!a) {
    set_error("out of memory loading the sherpa-onnx library", NULL);
    return NULL;
  }
#define RESOLVE(field, name)                                    \
  do {                                                          \
    *(void **)(&a->field) = sym(lib, name);                     \
    if (!a->field) {                                            \
      set_error("missing sherpa-onnx entry point " name, path); \
      free(a);                                                  \
      return NULL;                                              \
    }                                                           \
  } while (0)
  RESOLVE(version, "SherpaOnnxGetVersionStr");
  RESOLVE(online_create, "SherpaOnnxCreateOnlineRecognizer");
  RESOLVE(online_destroy, "SherpaOnnxDestroyOnlineRecognizer");
  RESOLVE(online_stream_create, "SherpaOnnxCreateOnlineStream");
  RESOLVE(online_stream_destroy, "SherpaOnnxDestroyOnlineStream");
  RESOLVE(online_stream_accept, "SherpaOnnxOnlineStreamAcceptWaveform");
  RESOLVE(online_stream_ready, "SherpaOnnxIsOnlineStreamReady");
  RESOLVE(online_stream_decode, "SherpaOnnxDecodeOnlineStream");
  RESOLVE(online_stream_result, "SherpaOnnxGetOnlineStreamResult");
  RESOLVE(online_result_destroy, "SherpaOnnxDestroyOnlineRecognizerResult");
  RESOLVE(online_stream_endpoint, "SherpaOnnxOnlineStreamIsEndpoint");
  RESOLVE(online_stream_reset, "SherpaOnnxOnlineStreamReset");
  RESOLVE(online_stream_finish, "SherpaOnnxOnlineStreamInputFinished");
  RESOLVE(offline_create, "SherpaOnnxCreateOfflineRecognizer");
  RESOLVE(offline_destroy, "SherpaOnnxDestroyOfflineRecognizer");
  RESOLVE(offline_stream_create, "SherpaOnnxCreateOfflineStream");
  RESOLVE(offline_stream_destroy, "SherpaOnnxDestroyOfflineStream");
  *(void **)(&a->offline_stream_set_option) =
      sym(lib, "SherpaOnnxOfflineStreamSetOption");
  RESOLVE(offline_stream_accept, "SherpaOnnxAcceptWaveformOffline");
  RESOLVE(offline_stream_decode, "SherpaOnnxDecodeOfflineStream");
  RESOLVE(offline_streams_decode, "SherpaOnnxDecodeMultipleOfflineStreams");
  RESOLVE(offline_stream_result, "SherpaOnnxGetOfflineStreamResult");
  RESOLVE(offline_result_destroy, "SherpaOnnxDestroyOfflineRecognizerResult");
  RESOLVE(diarization_create, "SherpaOnnxCreateOfflineSpeakerDiarization");
  RESOLVE(diarization_destroy, "SherpaOnnxDestroyOfflineSpeakerDiarization");
  RESOLVE(diarization_process, "SherpaOnnxOfflineSpeakerDiarizationProcess");
  RESOLVE(diarization_num_speakers, "SherpaOnnxOfflineSpeakerDiarizationResultGetNumSpeakers");
  RESOLVE(diarization_num_segments, "SherpaOnnxOfflineSpeakerDiarizationResultGetNumSegments");
  RESOLVE(diarization_sorted, "SherpaOnnxOfflineSpeakerDiarizationResultSortByStartTime");
  RESOLVE(diarization_destroy_result, "SherpaOnnxOfflineSpeakerDiarizationDestroyResult");
  RESOLVE(diarization_destroy_segments, "SherpaOnnxOfflineSpeakerDiarizationDestroySegment");
  RESOLVE(embedding_create, "SherpaOnnxCreateSpeakerEmbeddingExtractor");
  RESOLVE(embedding_destroy, "SherpaOnnxDestroySpeakerEmbeddingExtractor");
  RESOLVE(embedding_dim, "SherpaOnnxSpeakerEmbeddingExtractorDim");
  RESOLVE(embedding_stream, "SherpaOnnxSpeakerEmbeddingExtractorCreateStream");
  RESOLVE(embedding_ready, "SherpaOnnxSpeakerEmbeddingExtractorIsReady");
  RESOLVE(embedding_compute, "SherpaOnnxSpeakerEmbeddingExtractorComputeEmbedding");
  RESOLVE(embedding_free, "SherpaOnnxSpeakerEmbeddingExtractorDestroyEmbedding");
  RESOLVE(vad_create, "SherpaOnnxCreateVoiceActivityDetector");
  RESOLVE(vad_destroy, "SherpaOnnxDestroyVoiceActivityDetector");
  RESOLVE(vad_accept, "SherpaOnnxVoiceActivityDetectorAcceptWaveform");
  RESOLVE(vad_detected, "SherpaOnnxVoiceActivityDetectorDetected");
  RESOLVE(vad_clear, "SherpaOnnxVoiceActivityDetectorClear");
#undef RESOLVE
  g_api = a;
  save_lib_dir(path);
  return g_api;
}

const char *sherpa_api_error(void) { return g_error; }

// The version of the loaded library, or "" when it is not loaded.
const char *sherpa_api_version(void) {
  if (!g_api || !g_api->version) return "";
  return g_api->version();
}

// ------------------------------------------------------------------ providers

static char g_lib_dir[1024];
static char g_active_provider[32] = "cpu";

static void save_lib_dir(const char *path) {
  const char *slash = NULL, *p;
  size_t n;
  g_lib_dir[0] = 0;
  if (!path) return;
  for (p = path; *p; p++) {
    if (*p == '/' || *p == '\\') slash = p;
  }
  if (!slash) return;
  n = (size_t)(slash - path);
  if (n >= sizeof(g_lib_dir)) n = sizeof(g_lib_dir) - 1;
  memcpy(g_lib_dir, path, n);
  g_lib_dir[n] = 0;
}

static int sibling_exists(const char *name) {
  char buf[1280];
  if (!g_lib_dir[0] || !name || !name[0]) return 0;
  snprintf(buf, sizeof(buf), "%s/%s", g_lib_dir, name);
#if defined(_WIN32)
  return GetFileAttributesA(buf) != INVALID_FILE_ATTRIBUTES;
#else
  return access(buf, R_OK) == 0;
#endif
}

static void record_provider(const char *prov) {
  if (!prov || !prov[0]) prov = "cpu";
  snprintf(g_active_provider, sizeof(g_active_provider), "%s", prov);
}

// sherpa_select_providers fills out with up to 3 execution providers to try
// in priority order, always ending with "cpu" as a safe fallback.
// Controlled by OTTR_ASR_PROVIDER ("auto", "cpu", "cuda", "directml", "coreml").
static int sherpa_select_providers(const char *out[3]) {
  const char *env = getenv("OTTR_ASR_PROVIDER");
  int n = 0;
  if (env && env[0] && strcmp(env, "auto") != 0) {
    if (strcmp(env, "cpu") == 0) {
      out[0] = "cpu";
      return 1;
    }
    out[n++] = env;
    out[n++] = "cpu";
    return n;
  }
#if defined(_WIN32)
  if (sibling_exists("onnxruntime_providers_cuda.dll")) {
    out[n++] = "cuda";
  } else if (sibling_exists("DirectML.dll")) {
    out[n++] = "directml";
  }
#elif defined(__linux__)
  if (sibling_exists("libonnxruntime_providers_cuda.so")) {
    out[n++] = "cuda";
  }
#endif
  out[n++] = "cpu";
  return n;
}

const char *sherpa_active_provider(void) { return g_active_provider; }

// ------------------------------------------------------------------ online

const void *sherpa_online_create(const char *tokens, const char *encoder,
                                 const char *decoder, const char *joiner,
                                 int32_t threads, int32_t endpoint,
                                 float silence1, float silence2,
                                 float max_utterance) {
  SherpaOnnxOnlineRecognizerConfig c;
  const char *providers[3];
  int i, np;
  if (!g_api) return NULL;
  memset(&c, 0, sizeof(c));
  c.feat_config.sample_rate = 16000;
  c.feat_config.feature_dim = 80;
  c.model_config.transducer.encoder = encoder;
  c.model_config.transducer.decoder = decoder;
  c.model_config.transducer.joiner = joiner;
  c.model_config.tokens = tokens;
  c.model_config.num_threads = threads;
  c.decoding_method = "greedy_search";
  c.max_active_paths = 4;
  c.enable_endpoint = endpoint;
  c.rule1_min_trailing_silence = silence1;
  c.rule2_min_trailing_silence = silence2;
  c.rule3_min_utterance_length = max_utterance;
  np = sherpa_select_providers(providers);
  for (i = 0; i < np; i++) {
    const void *r;
    c.model_config.provider = providers[i];
    r = g_api->online_create(&c);
    if (r) {
      record_provider(providers[i]);
      return r;
    }
  }
  return NULL;
}

void sherpa_online_destroy(const void *r) {
  if (g_api && r) g_api->online_destroy(r);
}

const void *sherpa_online_stream_create(const void *r) {
  if (!g_api || !r) return NULL;
  return g_api->online_stream_create(r);
}

void sherpa_online_stream_destroy(const void *s) {
  if (g_api && s) g_api->online_stream_destroy(s);
}

void sherpa_online_stream_accept(const void *s, int32_t sample_rate,
                                 const float *samples, int32_t n) {
  if (g_api && s) g_api->online_stream_accept(s, sample_rate, samples, n);
}

int32_t sherpa_online_stream_ready(const void *r, const void *s) {
  if (!g_api || !r || !s) return 0;
  return g_api->online_stream_ready(r, s);
}

void sherpa_online_stream_decode(const void *r, const void *s) {
  if (g_api && r && s) g_api->online_stream_decode(r, s);
}

int32_t sherpa_online_stream_endpoint(const void *r, const void *s) {
  if (!g_api || !r || !s) return 0;
  return g_api->online_stream_endpoint(r, s);
}

void sherpa_online_stream_reset(const void *r, const void *s) {
  if (g_api && r && s) g_api->online_stream_reset(r, s);
}

void sherpa_online_stream_finish(const void *s) {
  if (g_api && s) g_api->online_stream_finish(s);
}

// sherpa_online_result copies the stream's current result out of native
// memory: the recognized text into text (NUL terminated, truncated to
// text_len-1 bytes; the length the text needs is returned, so truncation is
// visible) and, when tokens is not NULL, the tokens and timestamps into
// malloc'd blocks freed with sherpa_free. The native result is destroyed here,
// so no pointer into library memory reaches Go.
static int32_t copy_result(const char *src, int32_t n,
                           const char *const *token_strings,
                           const float *timestamps, char *text,
                           int32_t text_len, char ***tokens, float **stamps,
                           int32_t *count) {
  int32_t i, need;
  size_t blobs = 0, off = 0, slot;
  char **out;
  char *data;
  if (tokens) *tokens = NULL;
  if (stamps) *stamps = NULL;
  if (count) *count = 0;
  if (text && text_len > 0) text[0] = 0;
  if (!src) src = "";
  need = (int32_t)strlen(src);
  if (text && text_len > 0) {
    strncpy(text, src, (size_t)text_len - 1);
    text[text_len - 1] = 0;
  }
  if (tokens) {
    slot = (size_t)(n > 0 ? n : 1);
    for (i = 0; i < n; i++) {
      const char *tok = token_strings && token_strings[i] ? token_strings[i] : "";
      blobs += strlen(tok) + 1;
    }
    out = (char **)malloc(sizeof(char *) * slot + blobs);
    if (out) {
      data = (char *)(out + slot);
      for (i = 0; i < n; i++) {
        const char *tok = token_strings && token_strings[i] ? token_strings[i] : "";
        size_t len = strlen(tok) + 1;
        memcpy(data + off, tok, len);
        out[i] = data + off;
        off += len;
      }
      *tokens = out;
    }
    if (n > 0 && timestamps && stamps) {
      float *ts = (float *)malloc(sizeof(float) * (size_t)n);
      if (ts) {
        memcpy(ts, timestamps, sizeof(float) * (size_t)n);
        *stamps = ts;
      }
    }
    if (count) *count = n;
  }
  return need;
}

int32_t sherpa_online_result(const void *r, const void *s, char *text,
                             int32_t text_len, char ***tokens, float **stamps,
                             int32_t *count) {
  const SherpaOnnxOnlineRecognizerResult *res;
  int32_t need;
  if (!g_api || !r || !s) return 0;
  res = g_api->online_stream_result(r, s);
  if (!res) return 0;
  need = copy_result(res->text, res->count, res->tokens_arr, res->timestamps,
                     text, text_len, tokens, stamps, count);
  g_api->online_result_destroy(res);
  return need;
}

// ------------------------------------------------------------------ offline

const void *sherpa_offline_create(int32_t kind, const char **p,
                                  const char *language, int32_t threads) {
  SherpaOnnxOfflineRecognizerConfig c;
  if (!g_api || !p) return NULL;
  memset(&c, 0, sizeof(c));
  c.feat_config.sample_rate = 16000;
  c.feat_config.feature_dim = 80;
  c.model_config.num_threads = threads;
  c.model_config.provider = "cpu";
  c.decoding_method = "greedy_search";
  c.max_active_paths = 4;
  switch (kind) {
  case 0:
    c.model_config.tokens = p[0];
    c.model_config.sense_voice.model = p[1];
    c.model_config.sense_voice.language = (language && language[0]) ? language : "auto";
    c.model_config.sense_voice.use_itn = 1;
    break;
  case 1:
    c.model_config.funasr_nano.encoder_adaptor = p[2];
    c.model_config.funasr_nano.llm = p[3];
    c.model_config.funasr_nano.embedding = p[4];
    c.model_config.funasr_nano.tokenizer = p[5];
    c.model_config.funasr_nano.max_new_tokens = 256;
    c.model_config.funasr_nano.temperature = 0.2f;
    c.model_config.funasr_nano.top_p = 0.8f;
    c.model_config.funasr_nano.seed = 42;
    c.model_config.funasr_nano.language = (language && language[0]) ? language : "";
    c.model_config.funasr_nano.itn = 1;
    break;
  case 2:
    c.model_config.qwen3_asr.conv_frontend = p[6];
    c.model_config.qwen3_asr.encoder = p[7];
    c.model_config.qwen3_asr.decoder = p[8];
    c.model_config.qwen3_asr.tokenizer = p[5];
    /* The decoder keeps an attention cache this many tokens long, set aside
     * on every decode: 32768 was 7 GB for each piece, whatever its length.
     * A 30 s piece is about 375 audio tokens, a short prompt and at most
     * max_new_tokens of text, so 1024 holds it with room to spare. */
    c.model_config.qwen3_asr.max_total_len = 1024;
    c.model_config.qwen3_asr.max_new_tokens = 256;
    c.model_config.qwen3_asr.temperature = 0.2f;
    c.model_config.qwen3_asr.top_p = 0.8f;
    c.model_config.qwen3_asr.seed = 42;
    break;
  default:
    return NULL;
  }
  {
    const char *providers[3];
    int i, np = sherpa_select_providers(providers);
    for (i = 0; i < np; i++) {
      const void *r;
      c.model_config.provider = providers[i];
      r = g_api->offline_create(&c);
      if (r) {
        record_provider(providers[i]);
        return r;
      }
    }
  }
  return NULL;
}

void sherpa_offline_destroy(const void *r) {
  if (g_api && r) g_api->offline_destroy(r);
}

const void *sherpa_offline_stream_create(const void *r) {
  if (!g_api || !r) return NULL;
  return g_api->offline_stream_create(r);
}

void sherpa_offline_stream_destroy(const void *s) {
  if (g_api && s) g_api->offline_stream_destroy(s);
}

void sherpa_offline_stream_set_option(const void *s, const char *key,
                                      const char *value) {
  if (g_api && g_api->offline_stream_set_option && s && key && value) {
    g_api->offline_stream_set_option(s, key, value);
  }
}

void sherpa_offline_stream_accept(const void *s, int32_t sample_rate,
                                  const float *samples, int32_t n) {
  if (g_api && s) g_api->offline_stream_accept(s, sample_rate, samples, n);
}

void sherpa_offline_stream_decode(const void *r, const void *s) {
  if (g_api && r && s) g_api->offline_stream_decode(r, s);
}

void sherpa_offline_streams_decode(const void *r, const void *const *streams,
                                   int32_t n) {
  if (!g_api || !r || !streams || n <= 0) return;
  g_api->offline_streams_decode(
      r, (const SherpaOnnxOfflineStream *const *)streams, n);
}

int32_t sherpa_offline_result(const void *s, char *text, int32_t text_len,
                              char ***tokens, float **stamps, int32_t *count) {
  const SherpaOnnxOfflineRecognizerResult *res;
  int32_t need;
  if (!g_api || !s) return 0;
  res = g_api->offline_stream_result(s);
  if (!res) return 0;
  need = copy_result(res->text, res->count, res->tokens_arr, res->timestamps,
                     text, text_len, tokens, stamps, count);
  g_api->offline_result_destroy(res);
  return need;
}

// sherpa_diarization_process returns a malloc'd, start-time-sorted segment
// array. The caller reads it once and frees it with sherpa_free.
const void *sherpa_diarization_process(const char *segmentation,
                                       const char *embedding,
                                       const float *samples, int32_t n,
                                       int32_t num_threads,
                                       int32_t *out_count) {
  SherpaOnnxOfflineSpeakerDiarizationConfig c;
  const SherpaOnnxOfflineSpeakerDiarization *sd;
  const SherpaOnnxOfflineSpeakerDiarizationResult *res;
  const SherpaOnnxOfflineSpeakerDiarizationSegment *segments;
  OttrDiarizationSegment *out;
  int32_t i, count, threads = num_threads > 0 ? num_threads : 2;
  if (out_count) *out_count = 0;
  if (!g_api || !samples || n <= 0) return NULL;
  memset(&c, 0, sizeof(c));
  c.segmentation.pyannote.model = segmentation;
  c.segmentation.num_threads = threads;
  c.segmentation.provider = "cpu";
  c.embedding.model = embedding;
  c.embedding.num_threads = threads;
  c.embedding.provider = "cpu";
  c.clustering.num_clusters = 0;
  c.clustering.threshold = 0.5f;
  c.min_duration_on = 0.3f;
  c.min_duration_off = 0.5f;
  sd = NULL;
  {
    const char *providers[3];
    int pi, np = sherpa_select_providers(providers);
    for (pi = 0; pi < np && !sd; pi++) {
      c.segmentation.provider = providers[pi];
      c.embedding.provider = providers[pi];
      sd = g_api->diarization_create(&c);
      if (sd) record_provider(providers[pi]);
    }
  }
  if (!sd) return NULL;
  res = g_api->diarization_process(sd, samples, n);
  if (!res) {
    g_api->diarization_destroy(sd);
    return NULL;
  }
  count = g_api->diarization_num_segments(res);
  segments = g_api->diarization_sorted(res);
  out = (OttrDiarizationSegment *)malloc(sizeof(OttrDiarizationSegment) * (size_t)(count > 0 ? count : 1));
  if (out) {
    for (i = 0; i < count; i++) {
      out[i].start = segments[i].start;
      out[i].end = segments[i].end;
      out[i].speaker = segments[i].speaker;
    }
  }
  if (segments) g_api->diarization_destroy_segments(segments);
  if (out_count) *out_count = out ? count : 0;
  g_api->diarization_destroy_result(res);
  g_api->diarization_destroy(sd);
  return out;
}

const void *sherpa_speaker_extractor_create(const char *model,
                                            int32_t num_threads) {
  SherpaOnnxSpeakerEmbeddingExtractorConfig c;
  const char *providers[3];
  int i, np;
  if (!g_api || !model || !model[0]) return NULL;
  memset(&c, 0, sizeof(c));
  c.model = model;
  c.num_threads = num_threads > 0 ? num_threads : 2;
  np = sherpa_select_providers(providers);
  for (i = 0; i < np; i++) {
    const void *ex;
    c.provider = providers[i];
    ex = g_api->embedding_create(&c);
    if (ex) {
      record_provider(providers[i]);
      return ex;
    }
  }
  return NULL;
}

void sherpa_speaker_extractor_destroy(const void *extractor) {
  if (g_api && extractor) g_api->embedding_destroy(extractor);
}

const float *sherpa_speaker_extractor_compute(const void *extractor,
                                              const float *samples, int32_t n,
                                              int32_t *out_dim) {
  const SherpaOnnxSpeakerEmbeddingExtractor *ex =
      (const SherpaOnnxSpeakerEmbeddingExtractor *)extractor;
  const SherpaOnnxOnlineStream *stream;
  const float *computed;
  float *out;
  int32_t dim;
  if (out_dim) *out_dim = 0;
  if (!g_api || !ex || !samples || n <= 0) return NULL;
  stream = g_api->embedding_stream(ex);
  if (!stream) return NULL;
  g_api->online_stream_accept(stream, 16000, samples, n);
  g_api->online_stream_finish(stream);
  computed = NULL;
  if (g_api->embedding_ready(ex, stream))
    computed = g_api->embedding_compute(ex, stream);
  dim = g_api->embedding_dim(ex);
  out = NULL;
  if (computed && dim > 0) {
    out = (float *)malloc(sizeof(float) * (size_t)dim);
    if (out) {
      memcpy(out, computed, sizeof(float) * (size_t)dim);
      if (out_dim) *out_dim = dim;
    }
  }
  if (computed) g_api->embedding_free(computed);
  g_api->online_stream_destroy(stream);
  return out;
}

const float *sherpa_speaker_embedding(const char *model,
                                      const float *samples, int32_t n,
                                      int32_t num_threads,
                                      int32_t *out_dim) {
  const void *ex = sherpa_speaker_extractor_create(model, num_threads);
  const float *out;
  if (!ex) {
    if (out_dim) *out_dim = 0;
    return NULL;
  }
  out = sherpa_speaker_extractor_compute(ex, samples, n, out_dim);
  sherpa_speaker_extractor_destroy(ex);
  return out;
}

void sherpa_free(void *p) { free(p); }

// ------------------------------------------------------------------ VAD

const void *sherpa_vad_create(const char *model, float threshold,
                              float min_silence, float min_speech,
                              int32_t window, int32_t threads) {
  SherpaOnnxVadModelConfig c;
  if (!g_api || !model || !model[0]) return NULL;
  memset(&c, 0, sizeof(c));
  c.silero_vad.model = model;
  c.silero_vad.threshold = threshold;
  c.silero_vad.min_silence_duration = min_silence;
  c.silero_vad.min_speech_duration = min_speech;
  c.silero_vad.window_size = window;
  // Segments are dropped as they come, so none has to be split.
  c.silero_vad.max_speech_duration = 3600;
  c.sample_rate = 16000;
  c.num_threads = threads;
  c.provider = "cpu";
  return g_api->vad_create(&c, 30);
}

void sherpa_vad_destroy(const void *v) {
  if (g_api && v) g_api->vad_destroy(v);
}

void sherpa_vad_accept(const void *v, const float *samples, int32_t n) {
  if (!g_api || !v || !samples || n <= 0) return;
  g_api->vad_accept(v, samples, n);
  g_api->vad_clear(v);
}

int32_t sherpa_vad_detected(const void *v) {
  if (!g_api || !v) return 0;
  return g_api->vad_detected(v);
}
