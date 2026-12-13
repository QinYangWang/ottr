// Package practice coordinates spoken conversations for language learners.
package practice

import "time"

type State uint8

const (
	StateIdle State = iota
	StateListening
	StateThinking
	StateSpeaking
)

type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleSystem    Role = "system"
)

type Message struct {
	ID        uint64
	Role      Role
	Text      string
	Feedback  string
	CreatedAt time.Time
}

type Scenario string

const (
	ScenarioFreeConversation Scenario = "Free Conversation"
	ScenarioCoffeeShop       Scenario = "Coffee Shop"
	ScenarioJobInterview     Scenario = "Job Interview"
	ScenarioTravelHotel      Scenario = "Travel / Hotel"
	ScenarioDailyStandup     Scenario = "Daily Standup"
)

func Scenarios() []Scenario {
	return []Scenario{ScenarioFreeConversation, ScenarioCoffeeShop, ScenarioJobInterview, ScenarioTravelHotel, ScenarioDailyStandup}
}

func TargetLanguages() []string {
	return []string{"English", "Japanese", "Spanish", "French", "Chinese", "German", "Korean", "Italian", "Portuguese"}
}

type Config struct {
	TargetLanguage       string
	NativeLanguage       string
	Scenario             Scenario
	ProviderID           string
	EnableFeedback       bool
	TTSBaseURL           string
	TTSAPIKey            string
	TTSModel             string
	TTSBackend           string
	TTSVoice             string
	TTSSpeed             float64
	VoiceCloneRefPath    string
	VoiceCloneAuthorized bool
	OutputDeviceID       string
}
