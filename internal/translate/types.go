package translate

// TranslationSegment represents one timestamped translated subtitle line.
type TranslationSegment struct {
	ID             int64  `json:"id,omitempty"`
	SegmentID      int64  `json:"segmentId"`
	Idx            int    `json:"idx"`
	StartMs        int64  `json:"startMs"`
	EndMs          int64  `json:"endMs"`
	OriginalText   string `json:"originalText"`
	TranslatedText string `json:"translatedText"`
}

// Translation contains all translated segments for a media file in a specific target language.
type Translation struct {
	ID         int64                `json:"id"`
	MediaID    int64                `json:"mediaId"`
	TargetLang string               `json:"targetLang"`
	SourceLang string               `json:"sourceLang"`
	CreatedAt  string               `json:"createdAt"`
	Segments   []TranslationSegment `json:"segments"`
}

// Settings stores how subtitles are translated.
type Settings struct {
	// Provider is the translator in use: ProviderIndex (the default),
	// ProviderGoogle, ProviderBing, or the ID of an AI provider
	// (internal/providers).
	Provider string `json:"provider"`
	// GoogleKey is a Google Cloud Translation API key; without one Google
	// translates through its free endpoint.
	GoogleKey string `json:"googleKey"`
	// BingKey and BingRegion are a Microsoft Translator (Azure) key and its
	// resource's region, which Bing needs.
	BingKey    string `json:"bingKey"`
	BingRegion string `json:"bingRegion"`
	// Prompt is the instruction an AI provider starts from; {source} and
	// {target} are filled in. Empty means DefaultPrompt. The other
	// translators take no prompt.
	Prompt string `json:"prompt"`
}

// The translators that are not AI providers: they take no prompt.
const (
	ProviderIndex  = "index"
	ProviderGoogle = "google"
	ProviderBing   = "bing"
)

// Builtin says whether id is one of the translators that are not AI
// providers.
func Builtin(id string) bool {
	return id == ProviderIndex || id == ProviderGoogle || id == ProviderBing
}

// KeyedTranslators says whether Google and Bing are offered. For now they
// are not: Index-Translate is the one translator that is not an AI provider,
// and a choice of Google or Bing saved before translates with it. Their
// translators are kept, and tested with this on, for when they come back.
var KeyedTranslators = false

// Offered says whether a translator that is not an AI provider can be
// chosen and translates.
func Offered(id string) bool {
	return id == ProviderIndex || KeyedTranslators && (id == ProviderGoogle || id == ProviderBing)
}

// Index-Translate's free public API, the default provider: OpenAI-compatible,
// with no key (github.com/bilibili/Index-Translate, "Free Online API").
// IndexBaseURL is a variable only so a test can point it at a fake server.
var IndexBaseURL = "https://index-translate.bilibili.com/v1"

const IndexModel = "Index-Translate-35B-A3B"

// DefaultPrompt is the translation instruction Ottr ships with.
const DefaultPrompt = "Translate the following subtitles from {source} to {target}. " +
	"Keep the line numbers and return only the translated lines."
