package base

import (
	"encoding/base64"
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
