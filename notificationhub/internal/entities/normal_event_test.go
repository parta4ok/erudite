package entities_test

import (
	"testing"

	"github.com/parta4ok/kvs/notificationhub/internal/entities"
	"github.com/stretchr/testify/require"
)

func newRecipient(t *testing.T) *entities.User {
	t.Helper()

	recipient, err := entities.NewUser("user-1", map[string]string{"email": "u@kvs.ru"})
	require.NoError(t, err)

	return recipient
}

// Значения констант равны контрактным kind (toolkit/pkg/events/v1): домен
// проверяет kind события по локальным константам, не импортируя контракт.
func TestReportKindConstants(t *testing.T) {
	t.Parallel()

	require.Equal(t, "session_result", entities.ReportFinishedSession.String())
	require.Equal(t, "passed_topics", entities.ReportPassedTopics.String())
	require.Equal(t, "report.short_password", entities.ReportShortPassword.String())
}

func TestNewNormalEvent_KnownKinds(t *testing.T) {
	t.Parallel()

	for _, kind := range []string{
		"session_result",
		"passed_topics",
		"report.short_password",
	} {
		event, err := entities.NewNormalEvent(kind, "html", []byte("payload"), newRecipient(t))
		require.NoError(t, err)
		require.Equal(t, entities.MessageType(kind), event.Kind())
	}
}

// kind проверяется по локальным константам, а не по префиксам: старая форма
// report.session_result_<ФИО> больше не проходит проверку.
func TestNewNormalEvent_OldPrefixedKindRejected(t *testing.T) {
	t.Parallel()

	_, err := entities.NewNormalEvent(
		"report.session_result_Иванов Иван", "html", []byte("payload"), newRecipient(t))
	require.ErrorIs(t, err, entities.ErrInvalidParam)
}

func TestNewNormalEvent_UnknownKindRejected(t *testing.T) {
	t.Parallel()

	_, err := entities.NewNormalEvent(
		"unknown.kind", "html", []byte("payload"), newRecipient(t))
	require.ErrorIs(t, err, entities.ErrInvalidParam)
}

func TestNewNormalEvent_EmptyFormatRejected(t *testing.T) {
	t.Parallel()

	_, err := entities.NewNormalEvent(
		entities.ReportFinishedSession.String(), "", []byte("payload"), newRecipient(t))
	require.ErrorIs(t, err, entities.ErrInvalidParam)
}

func TestNewNormalEvent_EmptyPayloadRejected(t *testing.T) {
	t.Parallel()

	_, err := entities.NewNormalEvent(
		entities.ReportFinishedSession.String(), "html", nil, newRecipient(t))
	require.ErrorIs(t, err, entities.ErrInvalidParam)
}

func TestNewNormalEvent_NilRecipientRejected(t *testing.T) {
	t.Parallel()

	_, err := entities.NewNormalEvent(
		entities.ReportFinishedSession.String(), "html", []byte("payload"), nil)
	require.ErrorIs(t, err, entities.ErrInvalidParam)
}

// Имя вложения считает один метод домена: <kind>.<format>.
func TestNormalEvent_FileName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		kind   entities.MessageType
		format entities.Format
		want   string
	}{
		{entities.ReportFinishedSession, "html", "session_result.html"},
		{entities.ReportPassedTopics, "html", "passed_topics.html"},
		{entities.ReportShortPassword, "text", "report.short_password.text"},
	}

	for _, test := range tests {
		event, err := entities.NewNormalEvent(
			test.kind.String(), string(test.format), []byte("payload"), newRecipient(t))
		require.NoError(t, err)
		require.Equal(t, test.want, event.FileName())
	}
}
