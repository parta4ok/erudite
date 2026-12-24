package eventsv1

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func marshalEnvelope(t *testing.T, eventType string, payload any) []byte {
	t.Helper()

	env, err := NewEnvelope(eventType, payload)
	require.NoError(t, err)

	data, err := Marshal(env)
	require.NoError(t, err)

	return data
}

// Значения контракта на проводе: имена событий, субъекты, перечисления закреплены литералами.
func TestConstants(t *testing.T) {
	t.Parallel()

	require.Equal(t, "1", Version)
	require.Equal(t, "SessionCompleted", SessionCompletedEventType)
	require.Equal(t, "ReportReady", ReportReadyEventType)
	require.Equal(t, "DynamicRegistrationStarted", DynamicRegistrationStartedEventType)

	require.Equal(t, "sessions.result", SessionsResultSubject)
	require.Equal(t, "report.session_result", ReportSessionResultSubject)
	require.Equal(t, "report.passed_topics", ReportPassedTopicsSubject)
	require.Equal(t, "report.short_password", ReportShortPasswordSubject)

	require.Equal(t, "passed", StatusPassed)
	require.Equal(t, "failed", StatusFailed)
	require.Equal(t, "expired", StatusExpired)

	require.Equal(t, "session_result", KindSessionResult)
	require.Equal(t, "passed_topics", KindPassedTopics)
	require.Equal(t, "html", FormatHTML)
}

// Провод контракта закреплён: ключи конверта и полезных нагрузок трёх типов.
func TestWireFormat(t *testing.T) {
	t.Parallel()

	t.Run("session completed", func(it *testing.T) {
		it.Parallel()

		data := marshalEnvelope(it, SessionCompletedEventType, SessionCompleted{
			UserID:    "u1",
			Topics:    []string{"algebra"},
			Questions: []Question{{QuestionID: "2", Subject: "Интеграл"}},
			Answers:   []Answer{{QuestionID: "2", Selections: []string{"a", "b"}}},
			Status:    StatusPassed,
			Score:     100,
		})

		require.JSONEq(it, `{"event_type":"SessionCompleted","version":"1","payload":{
			"user_id":"u1","topics":["algebra"],
			"questions":[{"question_id":"2","subject":"Интеграл"}],
			"answers":[{"question_id":"2","selections":["a","b"]}],
			"status":"passed","score":100}}`, string(data))
	})

	t.Run("report ready", func(it *testing.T) {
		it.Parallel()

		data := marshalEnvelope(it, ReportReadyEventType, ReportReady{
			Kind:      KindPassedTopics,
			Format:    FormatHTML,
			Content:   "<html>report</html>",
			Recipient: Recipient{ID: "u9", Contacts: map[string]string{"email": "mentor@example.com"}},
		})

		require.JSONEq(it, `{"event_type":"ReportReady","version":"1","payload":{
			"kind":"passed_topics","format":"html","content":"<html>report</html>",
			"recipient":{"id":"u9","contacts":{"email":"mentor@example.com"}}}}`, string(data))
	})

	t.Run("dynamic registration started", func(it *testing.T) {
		it.Parallel()

		data := marshalEnvelope(it, DynamicRegistrationStartedEventType, DynamicRegistrationStarted{
			Content:   "1234",
			Recipient: Recipient{ID: "u1", Contacts: map[string]string{"telegram": "@user"}},
		})

		require.JSONEq(it, `{"event_type":"DynamicRegistrationStarted","version":"1","payload":{
			"content":"1234","recipient":{"id":"u1","contacts":{"telegram":"@user"}}}}`, string(data))
	})
}

// EC «Единый версионированный контракт»: «Событие читается по контракту» — round-trip
// SessionCompleted: NewEnvelope проставляет версию, конверт читается, payload декодируется в тип.
func TestRoundTrip_SessionCompleted(t *testing.T) {
	t.Parallel()

	payload := SessionCompleted{
		UserID:    "u1",
		Topics:    []string{"algebra", "geometry"},
		Questions: []Question{{QuestionID: "2", Subject: "Интеграл"}, {QuestionID: "10", Subject: "Лимит"}},
		Answers:   []Answer{{QuestionID: "2", Selections: []string{"a", "c"}}},
		Status:    StatusPassed,
		Score:     50,
	}

	env, err := Unmarshal(marshalEnvelope(t, SessionCompletedEventType, payload))
	require.NoError(t, err)

	require.Equal(t, SessionCompletedEventType, env.EventType)
	require.Equal(t, Version, env.Version)

	ev, err := env.SessionCompleted()
	require.NoError(t, err)
	require.Equal(t, &payload, ev)
}

func TestRoundTrip_ReportReady(t *testing.T) {
	t.Parallel()

	payload := ReportReady{
		Kind:      KindSessionResult,
		Format:    FormatHTML,
		Content:   "<html>report</html>",
		Recipient: Recipient{ID: "u9", Contacts: map[string]string{"email": "mentor@example.com"}},
	}

	env, err := Unmarshal(marshalEnvelope(t, ReportReadyEventType, payload))
	require.NoError(t, err)

	ev, err := env.ReportReady()
	require.NoError(t, err)
	require.Equal(t, &payload, ev)
}

func TestRoundTrip_DynamicRegistrationStarted(t *testing.T) {
	t.Parallel()

	payload := DynamicRegistrationStarted{
		Content:   "1234",
		Recipient: Recipient{ID: "u1", Contacts: map[string]string{"telegram": "@user"}},
	}

	env, err := Unmarshal(marshalEnvelope(t, DynamicRegistrationStartedEventType, payload))
	require.NoError(t, err)

	ev, err := env.DynamicRegistrationStarted()
	require.NoError(t, err)
	require.Equal(t, &payload, ev)
}

// EC «Порядок списков события»: «Порядок вопросов» — round-trip сохраняет порядок списков
// как есть: сортировку по числовому question_id делает домен-продюсер, контракт не переупорядочивает.
func TestRoundTrip_PreservesListOrder(t *testing.T) {
	t.Parallel()

	payload := SessionCompleted{
		UserID: "u1",
		Questions: []Question{
			{QuestionID: "37", Subject: "Производная"},
			{QuestionID: "2", Subject: "Интеграл"},
			{QuestionID: "10", Subject: "Лимит"},
		},
		Answers: []Answer{
			{QuestionID: "10", Selections: []string{"b"}},
			{QuestionID: "37", Selections: []string{"a"}},
		},
		Status: StatusFailed,
		Score:  33.33,
	}

	env, err := Unmarshal(marshalEnvelope(t, SessionCompletedEventType, payload))
	require.NoError(t, err)

	ev, err := env.SessionCompleted()
	require.NoError(t, err)

	require.Len(t, ev.Questions, 3)
	require.Equal(t, "37", ev.Questions[0].QuestionID)
	require.Equal(t, "2", ev.Questions[1].QuestionID)
	require.Equal(t, "10", ev.Questions[2].QuestionID)

	require.Len(t, ev.Answers, 2)
	require.Equal(t, "10", ev.Answers[0].QuestionID)
	require.Equal(t, "37", ev.Answers[1].QuestionID)
}

// EC «Единый версионированный контракт»: «Событие читается по контракту» — чужая version, и
// «Строка outbox без версии» — сообщение старого формата. Версия проверяется раньше обязательных
// полей, поэтому обе дают ErrUnsupportedVersion, а не ErrMalformed.
func TestUnmarshal_UnsupportedVersion(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		data string
	}{
		{"foreign version", `{"event_type":"SessionCompleted","version":"2","payload":{"user_id":"u1"}}`},
		{"old outbox line without version", `{"event_type":"SessionResultEvent","payload":{"user_id":"u1"}}`},
		{"version only, no other fields", `{"version":"2"}`},
		{"no fields at all", `{}`},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(it *testing.T) {
			it.Parallel()

			_, err := Unmarshal([]byte(tc.data))
			require.ErrorIs(it, err, ErrUnsupportedVersion)
			require.NotErrorIs(it, err, ErrMalformed)
		})
	}
}

// EC «Единый версионированный контракт»: «Битое событие» — не-JSON, не-объект и отсутствие
// обязательных полей конверта дают ErrMalformed.
func TestUnmarshal_MalformedEnvelope(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		data string
	}{
		{"broken json", `{"event_type":"SessionCompleted","version":"1","payload":`},
		{"json array", `["sessions", "result"]`},
		{"json string", `"not an envelope"`},
		{"missing event_type", `{"version":"1","payload":{"user_id":"u1"}}`},
		{"missing payload", `{"event_type":"SessionCompleted","version":"1"}`},
		{"version only", `{"version":"1"}`},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(it *testing.T) {
			it.Parallel()

			_, err := Unmarshal([]byte(tc.data))
			require.ErrorIs(it, err, ErrMalformed)
		})
	}
}

// EC «Единый версионированный контракт»: «Битое событие» — несоответствие event_type методу,
// включая неизвестный тип, даёт ErrEventTypeMismatch.
func TestTypedMethods_EventTypeMismatch(t *testing.T) {
	t.Parallel()

	env := Envelope{EventType: ReportReadyEventType, Version: Version, Payload: json.RawMessage(`{}`)}

	_, err := env.SessionCompleted()
	require.ErrorIs(t, err, ErrEventTypeMismatch)

	unknown := Envelope{EventType: "SomethingElse", Version: Version, Payload: json.RawMessage(`{}`)}
	_, err = unknown.SessionCompleted()
	require.ErrorIs(t, err, ErrEventTypeMismatch)
	_, err = unknown.ReportReady()
	require.ErrorIs(t, err, ErrEventTypeMismatch)
	_, err = unknown.DynamicRegistrationStarted()
	require.ErrorIs(t, err, ErrEventTypeMismatch)
}

// EC «Единый версионированный контракт»: «Битое событие» — полезная нагрузка не декодируется в тип.
func TestTypedMethods_PayloadNotDecodable(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		eventType string
		call      func(Envelope) error
	}{
		{"SessionCompleted", SessionCompletedEventType, func(e Envelope) error {
			_, err := e.SessionCompleted()
			return err
		}},
		{"ReportReady", ReportReadyEventType, func(e Envelope) error {
			_, err := e.ReportReady()
			return err
		}},
		{"DynamicRegistrationStarted", DynamicRegistrationStartedEventType, func(e Envelope) error {
			_, err := e.DynamicRegistrationStarted()
			return err
		}},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(it *testing.T) {
			it.Parallel()

			env := Envelope{EventType: tc.eventType, Version: Version, Payload: json.RawMessage(`"oops"`)}
			require.ErrorIs(it, tc.call(env), ErrMalformed)
		})
	}
}

// EC «Единый версионированный контракт»: «Битое событие» — значение вне перечисления
// даёт ErrMalformed; все значения перечисления проходят.
func TestSessionCompleted_StatusEnumeration(t *testing.T) {
	t.Parallel()

	for _, status := range []string{StatusPassed, StatusFailed, StatusExpired} {
		status := status
		t.Run(status, func(it *testing.T) {
			it.Parallel()

			env := Envelope{
				EventType: SessionCompletedEventType,
				Version:   Version,
				Payload:   json.RawMessage(`{"user_id":"u1","status":"` + status + `"}`),
			}

			ev, err := env.SessionCompleted()
			require.NoError(it, err)
			require.Equal(it, status, ev.Status)
		})
	}

	t.Run("outside enumeration", func(it *testing.T) {
		it.Parallel()

		env := Envelope{
			EventType: SessionCompletedEventType,
			Version:   Version,
			Payload:   json.RawMessage(`{"user_id":"u1","status":"unknown"}`),
		}

		_, err := env.SessionCompleted()
		require.ErrorIs(it, err, ErrMalformed)
	})
}

// EC «Единый версионированный контракт»: «Битое событие» — kind и format вне перечисления
// дают ErrMalformed; оба kind и html проходят.
func TestReportReady_Enumeration(t *testing.T) {
	t.Parallel()

	for _, kind := range []string{KindSessionResult, KindPassedTopics} {
		kind := kind
		t.Run(kind, func(it *testing.T) {
			it.Parallel()

			env := Envelope{
				EventType: ReportReadyEventType,
				Version:   Version,
				Payload:   json.RawMessage(`{"kind":"` + kind + `","format":"html","content":"x"}`),
			}

			ev, err := env.ReportReady()
			require.NoError(it, err)
			require.Equal(it, kind, ev.Kind)
			require.Equal(it, FormatHTML, ev.Format)
		})
	}

	t.Run("kind outside enumeration", func(it *testing.T) {
		it.Parallel()

		env := Envelope{
			EventType: ReportReadyEventType,
			Version:   Version,
			Payload:   json.RawMessage(`{"kind":"session_result_x","format":"html","content":"x"}`),
		}

		_, err := env.ReportReady()
		require.ErrorIs(it, err, ErrMalformed)
	})

	t.Run("format outside enumeration", func(it *testing.T) {
		it.Parallel()

		env := Envelope{
			EventType: ReportReadyEventType,
			Version:   Version,
			Payload:   json.RawMessage(`{"kind":"session_result","format":"pdf","content":"x"}`),
		}

		_, err := env.ReportReady()
		require.ErrorIs(it, err, ErrMalformed)
	})
}

// Полезная нагрузка, не кодируемая в JSON, — ошибка продюсера.
func TestNewEnvelope_UnmarshalablePayload(t *testing.T) {
	t.Parallel()

	_, err := NewEnvelope(SessionCompletedEventType, func() {})
	require.ErrorIs(t, err, ErrMalformed)
}

// D5, пункт 1: ошибки пакета не несут тело сообщения и его фрагменты — в конверте могут быть
// ФИО и код регистрации.
func TestErrors_DoNotCarryBody(t *testing.T) {
	t.Parallel()

	const (
		fullname = "Иванов Иван"
		code     = "9876"
	)

	_, errBrokenJSON := Unmarshal([]byte(
		`{"event_type":"SessionCompleted","version":"1","payload":{"content":"` + fullname + ` ` + code + `"}x`))

	env, err := Unmarshal([]byte(
		`{"event_type":"DynamicRegistrationStarted","version":"1","payload":"` + fullname + ` ` + code + `"}`))
	require.NoError(t, err)
	_, errNotDecodable := env.DynamicRegistrationStarted()

	envStatus := Envelope{
		EventType: SessionCompletedEventType,
		Version:   Version,
		Payload:   json.RawMessage(`{"status":"` + fullname + ` ` + code + `"}`),
	}
	_, errStatus := envStatus.SessionCompleted()

	envKind := Envelope{
		EventType: ReportReadyEventType,
		Version:   Version,
		Payload:   json.RawMessage(`{"kind":"` + fullname + ` ` + code + `","format":"html"}`),
	}
	_, errKind := envKind.ReportReady()

	for _, tc := range []struct {
		name string
		err  error
	}{
		{"broken json", errBrokenJSON},
		{"payload does not decode", errNotDecodable},
		{"status outside enumeration", errStatus},
		{"kind outside enumeration", errKind},
	} {
		t.Run(tc.name, func(it *testing.T) {
			it.Parallel()

			require.Error(it, tc.err)
			require.NotContains(it, tc.err.Error(), fullname)
			require.NotContains(it, tc.err.Error(), code)
		})
	}
}
