package entities

import (
	"github.com/pkg/errors"
)

var (
	ErrInvalidParam            = errors.New("invalid param")
	ErrInternal                = errors.New("internal error")
	ErrForbidden               = errors.New("forbidden")
	ErrNotFound                = errors.New("not found")
	ErrServiceUnavailable      = errors.New("service unavailable")
	ErrReportingServiceStopped = errors.New(
		"service has stopped and the operation cannot be completed")
)

// IsFinal сообщает, что повтор обработки бессмыслен: ошибка перечислена как
// окончательная. Неперечисленные ошибки считаются временными — безопасный
// по данным вариант: нераспознанная окончательная повторяется, но не теряется.
func IsFinal(err error) bool {
	return errors.Is(err, ErrNotFound) || errors.Is(err, ErrInvalidParam)
}
