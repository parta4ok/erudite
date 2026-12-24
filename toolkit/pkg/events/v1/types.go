package eventsv1

// Перечисления контракта — значения полей полезных нагрузок на проводе.
const (
	StatusPassed  = "passed"
	StatusFailed  = "failed"
	StatusExpired = "expired"
)

const (
	KindSessionResult = "session_result"
	KindPassedTopics  = "passed_topics"
)

const FormatHTML = "html"

// SessionCompleted — событие завершения сессии, субъект sessions.result.
type SessionCompleted struct {
	UserID    string     `json:"user_id"`
	Topics    []string   `json:"topics"`
	Questions []Question `json:"questions"`
	Answers   []Answer   `json:"answers"`
	Status    string     `json:"status"`
	Score     float64    `json:"score"`
}

// Question — вопрос сессии: полезная нагрузка ключируется question_id, не текстом.
type Question struct {
	QuestionID string `json:"question_id"`
	Subject    string `json:"subject"`
}

// Answer — отправленный пользователем ответ; части вопросов может не быть.
type Answer struct {
	QuestionID string   `json:"question_id"`
	Selections []string `json:"selections"`
}

// ReportReady — событие готовности отчёта, субъект report.<kind>.
type ReportReady struct {
	Kind      string    `json:"kind"`
	Format    string    `json:"format"`
	Content   string    `json:"content"`
	Recipient Recipient `json:"recipient"`
}

// DynamicRegistrationStarted — событие начала динамической регистрации,
// субъект report.short_password.
type DynamicRegistrationStarted struct {
	Content   string    `json:"content"`
	Recipient Recipient `json:"recipient"`
}

// Recipient — получатель события; contacts передаются как хранятся в auth.
type Recipient struct {
	ID       string            `json:"id"`
	Contacts map[string]string `json:"contacts"`
}
