// sherpa_shim.h is the C ABI between Go and sherpa_shim.c. Handles are opaque
// voids: nothing here names a sherpa-onnx type, so Go never includes its
// headers.
#ifndef OTTR_SHERPA_SHIM_H_
#define OTTR_SHERPA_SHIM_H_

#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

typedef struct api_t api_t;

// sherpa_api_load loads the library at path (UTF-8, also on Windows) and
// resolves its entry points. It returns NULL on failure, and sherpa_api_error
// says why. Once loaded the library stays for the life of the process.
const api_t *sherpa_api_load(const char *path);
const char *sherpa_api_error(void);
const char *sherpa_api_version(void);
const char *sherpa_active_provider(void);

// --- streaming recognition, used for live audio and streaming-model batch jobs
const void *sherpa_online_create(const char *tokens, const char *encoder,
                                 const char *decoder, const char *joiner,
                                 int32_t num_threads, int32_t enable_endpoint,
                                 float rule1_min_trailing_silence,
                                 float rule2_min_trailing_silence,
                                 float rule3_min_utterance_length);
void sherpa_online_destroy(const void *recognizer);
const void *sherpa_online_stream_create(const void *recognizer);
void sherpa_online_stream_destroy(const void *stream);
void sherpa_online_stream_accept(const void *stream, int32_t rate,
                                 const float *samples, int32_t n);
int32_t sherpa_online_stream_ready(const void *recognizer, const void *stream);
void sherpa_online_stream_decode(const void *recognizer, const void *stream);
int32_t sherpa_online_stream_endpoint(const void *recognizer,
                                      const void *stream);
void sherpa_online_stream_reset(const void *recognizer, const void *stream);
void sherpa_online_stream_finish(const void *stream);
// Copies the stream's current result out: the text into text (NUL terminated,
// truncated to text_len-1 bytes; the length it needs is returned) and, when
// tokens is not NULL, its tokens and timestamps into malloc'd blocks freed with
// sherpa_free (*stamps may be NULL when the model gives no timestamps).
int32_t sherpa_online_result(const void *recognizer, const void *stream,
                             char *text, int32_t text_len, char ***tokens,
                             float **stamps, int32_t *count);

// --- offline recognition, used for non-streaming model batch jobs
// kind: 0 SenseVoice, 1 FunASR Nano, 2 Qwen3 ASR. p contains tokens,
// model, encoder_adaptor, llm, embedding, tokenizer, conv_frontend,
// encoder and decoder, with NULL/empty entries for the other families.
const void *sherpa_offline_create(int32_t kind, const char **p,
                                  const char *language, int32_t num_threads);
void sherpa_offline_destroy(const void *recognizer);
const void *sherpa_offline_stream_create(const void *recognizer);
void sherpa_offline_stream_destroy(const void *stream);
void sherpa_offline_stream_set_option(const void *stream, const char *key,
                                      const char *value);
void sherpa_offline_stream_accept(const void *stream, int32_t rate,
                                  const float *samples, int32_t n);
void sherpa_offline_stream_decode(const void *recognizer, const void *stream);
void sherpa_offline_streams_decode(const void *recognizer,
                                   const void *const *streams, int32_t n);
int32_t sherpa_offline_result(const void *stream, char *text,
                              int32_t text_len, char ***tokens, float **stamps,
                              int32_t *count);

typedef struct OttrDiarizationSegment {
  float start;
  float end;
  int32_t speaker;
} OttrDiarizationSegment;

const void *sherpa_diarization_process(const char *segmentation,
                                       const char *embedding,
                                       const float *samples, int32_t n,
                                       int32_t num_threads,
                                       int32_t *out_count);

const void *sherpa_speaker_extractor_create(const char *model,
                                            int32_t num_threads);
void sherpa_speaker_extractor_destroy(const void *extractor);
const float *sherpa_speaker_extractor_compute(const void *extractor,
                                              const float *samples, int32_t n,
                                              int32_t *out_dim);

const float *sherpa_speaker_embedding(const char *model,
                                      const float *samples, int32_t n,
                                      int32_t num_threads,
                                      int32_t *out_dim);

// --- voice activity detection (Silero VAD), used to cut live audio at pauses.
// The detector keeps no speech segments: sherpa_vad_accept drops them as it
// goes, and only whether voice is heard now is read.
const void *sherpa_vad_create(const char *model, float threshold,
                              float min_silence, float min_speech,
                              int32_t window, int32_t num_threads);
void sherpa_vad_destroy(const void *vad);
void sherpa_vad_accept(const void *vad, const float *samples, int32_t n);
int32_t sherpa_vad_detected(const void *vad);

void sherpa_free(void *p);

#ifdef __cplusplus
}
#endif

#endif  // OTTR_SHERPA_SHIM_H_
