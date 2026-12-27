package base

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"log/slog"
	"net"
	"net/smtp"
	"net/textproto"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/parta4ok/kvs/notificationhub/internal/entities"
	"github.com/stretchr/testify/require"
)

const (
	recipientAddr = "mentor@kvs.ru"
)

func mailEvent(t *testing.T) entities.Event {
	t.Helper()

	recipient, err := entities.NewUser("mentor-1", map[string]string{"email": recipientAddr})
	require.NoError(t, err)

	event, err := entities.NewNormalEvent(
		entities.ReportFinishedSession.String(), "html", []byte("<html>report</html>"), recipient)
	require.NoError(t, err)

	return event
}

// slowSMTPServer принимает соединения и не отвечает: чтение приветствия
// упирается в дедлайн соединения.
func slowSMTPServer(t *testing.T) (host, port string) {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close() //nolint:errcheck //ok
				buf := make([]byte, 4096)
				for {
					if _, err := c.Read(buf); err != nil {
						return
					}
				}
			}(conn)
		}
	}()

	host, port, err = net.SplitHostPort(ln.Addr().String())
	require.NoError(t, err)

	return host, port
}

// smtpMailbox собирает диалог фиктивного сервера: получатели и тело письма.
type smtpMailbox struct {
	mu   sync.Mutex
	rcpt []string
	body bytes.Buffer
}

func (b *smtpMailbox) addRcpt(addr string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.rcpt = append(b.rcpt, addr)
}

func (b *smtpMailbox) writeBody(line string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.body.WriteString(line)
	b.body.WriteString("\r\n")
}

func (b *smtpMailbox) recipients() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.rcpt...)
}

func (b *smtpMailbox) bodyText() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.body.String()
}

// scriptSMTPServer — фиктивный SMTP-сервер: полный диалог EHLO → AUTH PLAIN
// → DATA → QUIT с ответами, валидными для net/smtp. AUTH разрешён без TLS:
// соединение локальное.
func scriptSMTPServer(t *testing.T) (host, port string, mailbox *smtpMailbox) {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })

	mb := &smtpMailbox{}

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go handleSMTPConn(conn, mb)
		}
	}()

	host, port, err = net.SplitHostPort(ln.Addr().String())
	require.NoError(t, err)

	return host, port, mb
}

func handleSMTPConn(conn net.Conn, mb *smtpMailbox) {
	defer conn.Close() //nolint:errcheck //ok

	reader := bufio.NewReader(conn)
	writer := bufio.NewWriter(conn)

	writeLine := func(line string) {
		_, _ = writer.WriteString(line + "\r\n")
		_ = writer.Flush()
	}

	writeLine("220 fake ESMTP ready")

	inData := false
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")

		if inData {
			if line == "." {
				inData = false
				writeLine("250 2.0.0 Ok: queued")
			} else {
				mb.writeBody(line)
			}
			continue
		}

		switch {
		case strings.HasPrefix(line, "EHLO"), strings.HasPrefix(line, "HELO"):
			writeLine("250-fake greets you")
			writeLine("250 AUTH PLAIN")
		case strings.HasPrefix(line, "AUTH"):
			writeLine("235 2.7.0 Authentication successful")
		case strings.HasPrefix(line, "MAIL FROM:"):
			writeLine("250 2.1.0 Ok")
		case strings.HasPrefix(line, "RCPT TO:"):
			mb.addRcpt(strings.TrimPrefix(line, "RCPT TO:"))
			writeLine("250 2.1.5 Ok")
		case strings.HasPrefix(line, "DATA"):
			writeLine("354 End data with <CR><LF>.<CR><LF>")
			inData = true
		case strings.HasPrefix(line, "QUIT"):
			writeLine("221 2.0.0 Bye")
			return
		default:
			writeLine("502 5.5.2 Unknown command")
		}
	}
}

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
	prev := sendMail
	sendMail = func(_ context.Context, _ string, _ smtp.Auth, _ string, _ []string, _ []byte,
	) error {
		return &textproto.Error{
			Code: 550,
			Msg:  "5.1.1 <" + recipientAddr + ">: Recipient address rejected",
		}
	}
	t.Cleanup(func() { sendMail = prev })

	var logBuf bytes.Buffer
	prevLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logBuf, nil)))
	t.Cleanup(func() { slog.SetDefault(prevLogger) })

	notifier, err := NewMailNotifier(nil, "smtp.kvs.ru", "noreply@kvs.ru", "587", "pwd")
	require.NoError(t, err)

	notifyErr := notifier.Notify(context.Background(), mailEvent(t))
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

// study_platform-50a.15: smtp.SendMail без дедлайна — при недоступном
// канале обработка занимала всё время сетевого таймаута ОС, а потребитель
// подтверждает по одному с AckWait 30 с. Ожидание: вызов канала завершается
// ошибкой не позже таймаута канала с запасом; цепочка telegram → mail
// (10 с + 10 с) укладывается в 30 с.
func TestNotify_SlowSMTPBoundedByChannelTimeout(t *testing.T) {
	host, port := slowSMTPServer(t)

	notifier, err := NewMailNotifier(nil, host, "noreply@kvs.ru", port, "pwd")
	require.NoError(t, err)

	start := time.Now()
	notifyErr := notifier.Notify(context.Background(), mailEvent(t))
	elapsed := time.Since(start)

	require.Error(t, notifyErr, "вызов канала завершается ошибкой, не успехом")
	require.ErrorIs(t, notifyErr, entities.ErrInternal)
	require.Less(t, elapsed, sendTimeout+2*time.Second,
		"вызов канала завершается не позже таймаута с запасом")
}

// Отменённый ctx — тоже ошибка: соединение не устанавливается, вызов канала
// не ждёт сетевого таймаута ОС.
func TestNotify_CancelledCtxReturnsFast(t *testing.T) {
	host, port := slowSMTPServer(t)

	notifier, err := NewMailNotifier(nil, host, "noreply@kvs.ru", port, "pwd")
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	start := time.Now()
	notifyErr := notifier.Notify(ctx, mailEvent(t))
	elapsed := time.Since(start)

	require.Error(t, notifyErr, "отменённый ctx — ошибка, а не отправка")
	require.ErrorIs(t, notifyErr, entities.ErrInternal)
	require.Less(t, elapsed, time.Second, "отменённый ctx не ждёт сети")
}

// При доступном канале поведение прежнее: письмо уходит получателю, ошибки
// нет.
func TestNotify_AvailableSMTPSendSucceeds(t *testing.T) {
	host, port, mailbox := scriptSMTPServer(t)

	notifier, err := NewMailNotifier(nil, host, "noreply@kvs.ru", port, "pwd")
	require.NoError(t, err)

	require.NoError(t, notifier.Notify(context.Background(), mailEvent(t)))

	require.Equal(t, []string{"<" + recipientAddr + ">"}, mailbox.recipients())
	body := mailbox.bodyText()
	require.Contains(t, body, "Subject: session_result",
		"тема письма доходит до сервера")
	require.Contains(t, body, base64.StdEncoding.EncodeToString([]byte("<html>report</html>")),
		"вложение доходит до сервера")
}
