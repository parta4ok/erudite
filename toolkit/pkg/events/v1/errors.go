package eventsv1

import "github.com/pkg/errors"

// Ошибки несут только причину (имя поля, значение версии, несоответствие типа):
// в теле события могут быть ФИО и код регистрации, текст ошибки их не несёт.
var (
	ErrMalformed           = errors.New("malformed event message")
	ErrUnsupportedVersion = errors.New("unsupported event version")
	ErrEventTypeMismatch  = errors.New("event type mismatch")
)
