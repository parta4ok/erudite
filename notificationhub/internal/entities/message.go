package entities

// Значения констант равны контрактным kind (toolkit/pkg/events/v1); свои
// константы — потому что entities не импортирует toolkit (depguard).
const (
	ReportFinishedSession = MessageType("session_result")
	ReportPassedTopics    = MessageType("passed_topics")
	ReportShortPassword   = MessageType("report.short_password")
)

type MessageType string
type Format string

type Event interface {
	Kind() MessageType
	Format() Format
	Payload() []byte
	GetRecipient() *User
	FileName() string
}

func (m MessageType) String() string {
	return string(m)
}
