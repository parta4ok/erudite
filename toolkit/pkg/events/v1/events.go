// Package eventsv1 — единый версионированный контракт событий, которыми сервисы
// обмениваются через NATS: конверт, типы полезных нагрузок, кодирование. Единственное
// место, где описан межсервисный контракт; сервисы хранят доменные типы, преобразование
// домен ↔ контракт — в адаптерах и портах.
package eventsv1

import (
	"encoding/json"

	"github.com/pkg/errors"
)

const Version = "1"

const (
	SessionCompletedEventType           = "SessionCompleted"
	ReportReadyEventType                = "ReportReady"
	DynamicRegistrationStartedEventType = "DynamicRegistrationStarted"
)

const (
	SessionsResultSubject      = "sessions.result"
	ReportSessionResultSubject = "report.session_result"
	ReportPassedTopicsSubject  = "report.passed_topics"
	ReportShortPasswordSubject = "report.short_password"
)

// Envelope — конверт события: производитель задаёт event_type, версию проставляет NewEnvelope.
type Envelope struct {
	EventType string          `json:"event_type"`
	Version   string          `json:"version"`
	Payload   json.RawMessage `json:"payload"`
}

// NewEnvelope кодирует полезную нагрузку и проставляет версию: версия задаётся в одном месте.
func NewEnvelope(eventType string, payload any) (Envelope, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return Envelope{}, errors.Wrap(ErrMalformed, "encode payload")
	}
	return Envelope{EventType: eventType, Version: Version, Payload: raw}, nil
}

// Marshal отдаёт байты готового сообщения.
func Marshal(env Envelope) ([]byte, error) {
	data, err := json.Marshal(env)
	if err != nil {
		return nil, errors.Wrap(ErrMalformed, "marshal envelope")
	}
	return data, nil
}

// Unmarshal читает конверт. Порядок проверок фиксирован — разбор JSON → версия → обязательные
// поля: строка старого формата без version получает ErrUnsupportedVersion, а не ErrMalformed.
func Unmarshal(data []byte) (Envelope, error) {
	var env Envelope
	if err := json.Unmarshal(data, &env); err != nil {
		// Текст ошибки encoding/json цитирует символы тела сообщения — в ошибку пакета
		// он не попадает: причина без фрагментов тела.
		return Envelope{}, errors.Wrap(ErrMalformed, "envelope is not valid JSON")
	}
	if env.Version != Version {
		return Envelope{}, errors.Wrapf(ErrUnsupportedVersion, "version %q is not supported", env.Version)
	}
	if env.EventType == "" {
		return Envelope{}, errors.Wrap(ErrMalformed, "missing event_type")
	}
	if len(env.Payload) == 0 {
		return Envelope{}, errors.Wrap(ErrMalformed, "missing payload")
	}
	return env, nil
}

// SessionCompleted декодирует полезную нагрузку события завершения сессии.
func (env Envelope) SessionCompleted() (*SessionCompleted, error) {
	if env.EventType != SessionCompletedEventType {
		return nil, mismatchErr(env.EventType, SessionCompletedEventType)
	}

	var ev SessionCompleted
	if err := json.Unmarshal(env.Payload, &ev); err != nil {
		return nil, errors.Wrap(ErrMalformed, "payload does not decode as SessionCompleted")
	}

	switch ev.Status {
	case StatusPassed, StatusFailed, StatusExpired:
	default:
		return nil, errors.Wrap(ErrMalformed, "status is outside the enumeration")
	}

	return &ev, nil
}

// ReportReady декодирует полезную нагрузку события готовности отчёта.
func (env Envelope) ReportReady() (*ReportReady, error) {
	if env.EventType != ReportReadyEventType {
		return nil, mismatchErr(env.EventType, ReportReadyEventType)
	}

	var ev ReportReady
	if err := json.Unmarshal(env.Payload, &ev); err != nil {
		return nil, errors.Wrap(ErrMalformed, "payload does not decode as ReportReady")
	}

	if ev.Kind != KindSessionResult && ev.Kind != KindPassedTopics {
		return nil, errors.Wrap(ErrMalformed, "kind is outside the enumeration")
	}
	if ev.Format != FormatHTML {
		return nil, errors.Wrap(ErrMalformed, "format is outside the enumeration")
	}

	return &ev, nil
}

// DynamicRegistrationStarted декодирует полезную нагрузку события начала динамической регистрации.
func (env Envelope) DynamicRegistrationStarted() (*DynamicRegistrationStarted, error) {
	if env.EventType != DynamicRegistrationStartedEventType {
		return nil, mismatchErr(env.EventType, DynamicRegistrationStartedEventType)
	}

	var ev DynamicRegistrationStarted
	if err := json.Unmarshal(env.Payload, &ev); err != nil {
		return nil, errors.Wrap(ErrMalformed, "payload does not decode as DynamicRegistrationStarted")
	}

	return &ev, nil
}

func mismatchErr(got, want string) error {
	return errors.Wrapf(ErrEventTypeMismatch, "event_type %q, want %q", got, want)
}
