package asr

import (
	"errors"
	"strings"
	"unicode"

	"ottr/internal/models"
)

// DefaultLanguage is what a transcript says when the text offers no evidence:
// the acronym for an undetermined language.
const DefaultLanguage = "und"

// NormalizeLanguage trims and lowercases lang, returning "" for auto /
// undetermined values so callers can tell an explicit language from Auto.
func NormalizeLanguage(lang string) string {
	lang = strings.ToLower(strings.TrimSpace(lang))
	if lang == "" || lang == DefaultLanguage || lang == "auto" {
		return ""
	}
	return lang
}

// crispASRLanguage returns the -l flag value for CrispASR, or "" to let the
// backend auto-detect when lang is auto or unsupported by the chosen family.
func crispASRLanguage(kind, lang string) string {
	code := NormalizeLanguage(lang)
	if code == "" {
		return ""
	}
	switch kind {
	case models.KindSenseVoice:
		switch code {
		case "zh", "en", "ja", "ko", "yue":
			return code
		default:
			return ""
		}
	case models.KindCohereTranscribe2, models.KindCohereTranscribe2Nano:
		switch code {
		case "ar", "de", "el", "en", "es", "fr", "it", "ja", "ko", "nl", "pl", "pt", "vi", "zh":
			return code
		default:
			return ""
		}
	case models.KindHaasJA:
		if code == "ja" {
			return "ja"
		}
		return ""
	default:
		return code
	}
}

// recognizerLanguage turns a BCP-47 language code into the recognizer-level
// language config value for a model family. Models that take language per
// stream (Qwen3 ASR) return "" so switching language does not reload them.
func recognizerLanguage(kind, lang string) string {
	code := NormalizeLanguage(lang)
	switch kind {
	case models.KindSenseVoice:
		switch code {
		case "zh", "en", "ja", "ko", "yue":
			return code
		default:
			return "auto"
		}
	case models.KindCohereTranscribe2, models.KindCohereTranscribe2Nano:
		switch code {
		case "ar", "de", "el", "en", "es", "fr", "it", "ja", "ko", "nl", "pl", "pt", "vi", "zh":
			return code
		default:
			return "auto"
		}
	case models.KindHaasJA:
		return "ja"
	case models.KindFunASRNano:
		switch code {
		case "zh":
			return "中文"
		case "en":
			return "英文"
		case "ja":
			return "日文"
		case "ko":
			return "韩文"
		case "yue":
			return "粤语"
		default:
			return ""
		}
	default:
		return ""
	}
}

// streamLanguage turns a BCP-47 language code into the per-stream "language"
// option value for models that take language hints on each stream.
func streamLanguage(kind, lang string) string {
	code := NormalizeLanguage(lang)
	if code == "" || kind != models.KindQwen3ASR {
		return ""
	}
	switch code {
	case "zh":
		return "Chinese"
	case "en":
		return "English"
	case "ja":
		return "Japanese"
	case "ko":
		return "Korean"
	case "es":
		return "Spanish"
	case "fr":
		return "French"
	case "de":
		return "German"
	case "it":
		return "Italian"
	case "pt":
		return "Portuguese"
	case "ru":
		return "Russian"
	case "ar":
		return "Arabic"
	case "hi":
		return "Hindi"
	case "yue":
		return "Cantonese"
	default:
		return ""
	}
}

func savedLanguage(lang string, segments []Segment) string {
	if code := NormalizeLanguage(lang); code != "" {
		return code
	}
	return DetectLanguage(segments)
}

// DetectLanguage guesses the spoken language from the text a recognizer
// produced, by the script it used: kana means Japanese, hangul Korean, Han
// Chinese, and Latin letters a Latin-script language (English here, which is
// what the recognizer writes). It returns DefaultLanguage when there is
// nothing to judge by.
//
// shortcut: the script only, not language identification. Upgrade when an
// sherpa-onnx language-ID model is bundled, or the user says otherwise.
func DetectLanguage(segments []Segment) string {
	var han, kana, hangul, latin int
	for _, seg := range segments {
		for _, r := range seg.Text {
			switch {
			case unicode.In(r, unicode.Hiragana, unicode.Katakana):
				kana++
			case unicode.Is(unicode.Hangul, r):
				hangul++
			case unicode.Is(unicode.Han, r):
				han++
			case unicode.Is(unicode.Latin, r):
				latin++
			}
		}
	}
	switch {
	case kana > 0:
		return "ja"
	case hangul > 0:
		return "ko"
	case han > latin:
		return "zh"
	case latin > 0:
		return "en"
	}
	return DefaultLanguage
}

// SetLanguage records the language the user says a transcript is in, which
// is what translation takes as its source.
func (s *Service) SetLanguage(mediaID int64, lang string) error {
	lang = strings.ToLower(strings.TrimSpace(lang))
	if lang == "" {
		lang = DefaultLanguage
	}
	db, err := s.store()
	if err != nil {
		return err
	}
	res, err := db.Exec(`UPDATE transcript SET language = ? WHERE media_id = ?`, lang, mediaID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return errors.New("no transcript yet to set a language on")
	}
	return nil
}
