package base

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"log/slog"
	"mime/multipart"
	"net"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"

	"github.com/parta4ok/kvs/notificationhub/internal/cases"
	"github.com/parta4ok/kvs/notificationhub/internal/entities"
	"github.com/parta4ok/kvs/toolkit/pkg/tracer"
	"github.com/pkg/errors"
)

// sendTimeout ограничивает один вызов канала: потребитель подтверждает по
// одному с AckWait 30 с, и цепочка «telegram → mail» (10 с + 10 с) должна
// укладываться в него — при недоступном SMTP обработка не занимает
// сетевой таймаут ОС (study_platform-50a.15).
const sendTimeout = 10 * time.Second

// sendMail — точка подмены отправки в тестах.
var sendMail = sendMailDeadline

// sendMailDeadline повторяет smtp.SendMail с общим дедлайном на вызов:
// соединение устанавливается net.Dialer с ctx, команды ограничены
// SetDeadline — горутина с отменой не нужна, чтение из сокета
// отваливается по дедлайну.
//
//nolint:funlen //ok
func sendMailDeadline(ctx context.Context, addr string, a smtp.Auth, from string,
	to []string, msg []byte,
) error {
	if err := validateLine(from); err != nil {
		return err
	}
	for _, recp := range to {
		if err := validateLine(recp); err != nil {
			return err
		}
	}

	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}

	deadline := time.Now().Add(sendTimeout)

	conn, err := (&net.Dialer{Timeout: sendTimeout}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck //ok

	if err = conn.SetDeadline(deadline); err != nil {
		return err
	}

	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}

	if ok, _ := c.Extension("STARTTLS"); ok {
		if err = c.StartTLS(&tls.Config{ServerName: host}); err != nil { //nolint:gosec //ok
			return err
		}
	}

	ok, _ := c.Extension("AUTH")
	if a != nil && ok {
		if err = c.Auth(a); err != nil {
			return err
		}
	}

	if err = c.Mail(from); err != nil {
		return err
	}
	for _, recp := range to {
		if err = c.Rcpt(recp); err != nil {
			return err
		}
	}

	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err = w.Write(msg); err != nil {
		return err
	}
	if err = w.Close(); err != nil {
		return err
	}

	return c.Quit()
}

// validateLine — как в net/smtp: адрес в командной строке не содержит CR/LF.
func validateLine(line string) error {
	if strings.ContainsAny(line, "\r\n") {
		return errors.New("smtp: A line must not contain CR or LF")
	}
	return nil
}

var (
	_ cases.Notifier = (*MailNotifier)(nil)
)

var (
	emailTitles = [...]entities.DeliveryService{
		"mail",
		"email",
		"e-mail",
		"почта",
		"электронная почта",
		"почтовый ящик",
	}
)

type MailNotifier struct {
	next cases.Notifier

	host     string
	baseMail string
	basePort string
	pwd      string
}

func NewMailNotifier(
	next cases.Notifier,
	host, baseMail, basePort, pwd string) (*MailNotifier, error) {
	mailNotifier := &MailNotifier{}

	if host == "" {
		return mailNotifier.processErr("host")
	}

	if baseMail == "" {
		return mailNotifier.processErr("base mail")
	}

	if basePort == "" {
		return mailNotifier.processErr("base port")
	}

	if pwd == "" {
		return mailNotifier.processErr("pwd")
	}

	mailNotifier.host = host
	mailNotifier.baseMail = baseMail
	mailNotifier.basePort = basePort
	mailNotifier.pwd = pwd

	return mailNotifier, nil
}

func (m *MailNotifier) SetNextNotifier(notifier cases.Notifier) {
	slog.Info("Setting in mail notifier next notifier")
	m.next = notifier
}

func (m *MailNotifier) Next() cases.Notifier {
	if m.next == nil {
		slog.Info("No next notifier set for mail notifier")
		return nil
	}
	return m.next
}

func (m *MailNotifier) Notify(ctx context.Context, message entities.Event) error {
	ctx, span, cancel := tracer.Start(ctx, "MailNotifySpan")
	defer cancel()

	slog.Info("Notify for mail notifier started")

	email := m.checkMailInContacts(message.GetRecipient().Contacts)
	if email == "" {
		slog.Warn("Recipient mail address not found")
		if nextNotifier := m.Next(); nextNotifier != nil {
			return nextNotifier.Notify(ctx, message)
		}
		slog.Warn("Mail notifier is last. Message not be sent")
		return nil
	}

	auth := smtp.PlainAuth("", m.baseMail, m.pwd, m.host)

	body, err := m.createEmailWithAttachment(message, email.String())
	if err != nil {
		err := errors.Wrapf(entities.ErrInternal, "failed to create email body: %v", err)
		slog.Error("failed to create email body", "error", err.Error())
		span.SetError(err)
		if next := m.Next(); next != nil {
			return next.Notify(ctx, message)
		}
		return err
	}

	err = sendMail(
		ctx,
		fmt.Sprintf("%s:%s", m.host, m.basePort),
		auth,
		m.baseMail,
		[]string{email.String()},
		body,
	)
	if err != nil {
		err := errors.Wrapf(entities.ErrInternal,
			"failed to send email: %s", maskRecipient(err.Error(), email.String()))
		slog.Error("failed to send email", "error", err.Error())
		span.SetError(err)
		if next := m.Next(); next != nil {
			return next.Notify(ctx, message)
		}
		return err
	}

	slog.Info("notification by email sent successfully")
	return nil
}

//nolint:gosec //ok
func (m *MailNotifier) createEmailWithAttachment(message entities.Event, recipientEmail string,
) ([]byte, error) {
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)

	header := make(textproto.MIMEHeader)
	header.Set("From", m.baseMail)
	header.Set("To", recipientEmail)
	header.Set("Subject", message.Kind().String())
	header.Set("MIME-Version", "1.0")
	header.Set("Content-Type", fmt.Sprintf("multipart/mixed; boundary=%s", writer.Boundary()))

	for key, values := range header {
		for _, value := range values {
			buffer.WriteString(fmt.Sprintf("%s: %s\r\n", key, value)) //nolint:staticcheck //ok
		}
	}
	buffer.WriteString("\r\n")

	textPart, err := writer.CreatePart(textproto.MIMEHeader{
		"Content-Type": {"text/plain; charset=UTF-8"},
	})
	if err != nil {
		return nil, err
	}
	textPart.Write([]byte("Please find the report attached.")) //nolint:errcheck //ok

	fileName := message.FileName()
	attachmentHeader := make(textproto.MIMEHeader)
	attachmentHeader.Set("Content-Type", "application/octet-stream")
	attachmentHeader.Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", fileName))
	attachmentHeader.Set("Content-Transfer-Encoding", "base64")

	attachmentPart, err := writer.CreatePart(attachmentHeader)
	if err != nil {
		return nil, err
	}

	encoder := base64.NewEncoder(base64.StdEncoding, attachmentPart)
	encoder.Write(message.Payload()) //nolint:errcheck //ok
	encoder.Close()                  //nolint:errcheck //ok

	writer.Close() //nolint:errcheck //ok
	return buffer.Bytes(), nil
}

// maskRecipient прячет адрес получателя в тексте ошибки smtp: ответ сервера
// повторяет RCPT TO:<адрес>, а текст ошибки попадает в журнал
// (docs/adr/event-contract.md, раздел 3). Вызывается при addr != "".
func maskRecipient(text, addr string) string {
	return strings.ReplaceAll(text, addr, "***")
}

func (m *MailNotifier) processErr(failureArg string) (*MailNotifier, error) {
	err := errors.Wrapf(entities.ErrInvalidParam, "%s is invalid", failureArg)
	slog.Error("%s is invalid", "error", err.Error())
	return nil, err
}

func (m *MailNotifier) checkMailInContacts(
	contacts map[entities.DeliveryService]entities.Contact) entities.Contact {
	slog.Info("Checking mail in contacts started")

	for _, probableContact := range emailTitles {
		address, ok := contacts[probableContact]
		if ok {
			slog.Info("Checking mail in contacts finished, mail found")
			return address
		}
	}

	slog.Info("Checking mail in contacts finished, contacts not found")
	return ""
}
