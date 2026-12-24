package base

import (
	"bytes"
	"context"
	"encoding/base64"
	"log/slog"
	"net/smtp"
	"net/textproto"
	"testing"

	"github.com/parta4ok/kvs/notificationhub/internal/entities"
	"github.com/stretchr/testify/require"
)

// EC «Событие готовности отчёта»: «Тема письма» — тема равна kind события;
// имя вложения — FileName() (<kind>.<format>), байты вложения равны content.
func TestCreateEmailWithAttachment(t *testing.T) {
	notifier, err := NewMailNotifier(nil, "smtp.kvs.ru", "noreply@kvs.ru", "587", "pwd")
	require.NoError(t, err)

	content := "<html>отчёт по сессии</html>"
	recipient, err := entities.NewUser("mentor-1", map[string]string{"email": "mentor@kvs.ru"})
	require.NoError(t, err)

	event, err := entities.NewNormalEvent(
		entities.ReportFinishedSession.String(), "html", []byte(content), recipient)
	require.NoError(t, err)

	body, err := notifier.createEmailWithAttachment(event, "mentor@kvs.ru")
	require.NoError(t, err)

	text := string(body)
	require.Contains(t, text, "Subject: session_result",
		"mail subject must be the kind value")
	require.Contains(t, text, `filename="session_result.html"`,
		"attachment name must be the event FileName")
	require.Contains(t, text, base64.StdEncoding.EncodeToString([]byte(content)),
		"attachment bytes must equal the event content")
}

// study_platform-50a.17: ошибка smtp.SendMail несёт адрес получателя в
// ответе сервера (RCPT TO:<адрес>), а MailNotifier возвращает её текст в
// составе оборачиваемой ошибки — потребитель пишет err.Error() в журнал
// при каждой неудачной отправке. Ожидание (ADR event-contract, раздел 3):
// адреса в журнале и в тексте ошибки нет, причина сбоя сохранена,
// sentinel-цепочка ErrInternal жива.
func TestNotify_SendErrNoRecipientAddressInLog(t *testing.T) {
	const recipientAddr = "mentor@kvs.ru"

	sendMail = func(_ string, _ smtp.Auth, _ string, _ []string, _ []byte) error {
		return &textproto.Error{
			Code: 550,
			Msg:  "5.1.1 <" + recipientAddr + ">: Recipient address rejected",
		}
	}
	t.Cleanup(func() { sendMail = smtp.SendMail })

	var logBuf bytes.Buffer
	prevLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logBuf, nil)))
	t.Cleanup(func() { slog.SetDefault(prevLogger) })

	notifier, err := NewMailNotifier(nil, "smtp.kvs.ru", "noreply@kvs.ru", "587", "pwd")
	require.NoError(t, err)

	recipient, err := entities.NewUser("mentor-1", map[string]string{"email": recipientAddr})
	require.NoError(t, err)

	event, err := entities.NewNormalEvent(
		entities.ReportFinishedSession.String(), "html",
		[]byte("<html>report</html>"), recipient)
	require.NoError(t, err)

	notifyErr := notifier.Notify(context.Background(), event)
	require.Error(t, notifyErr)
	require.ErrorIs(t, notifyErr, entities.ErrInternal,
		"sentinel-цепочка ErrInternal сохраняется")

	logOut := logBuf.String()
	require.Contains(t, logOut, "failed to send email",
		"путь ошибки отправки состоялся и записан в журнал")
	require.NotContains(t, logOut, recipientAddr,
		"адрес получателя не должен попадать в журнал")
	require.NotContains(t, notifyErr.Error(), recipientAddr,
		"текст возвращённой ошибки потребитель пишет в журнал")
	require.Contains(t, notifyErr.Error(), "Recipient address rejected",
		"причина сбоя SMTP сохраняется после маскирования адреса")
}
