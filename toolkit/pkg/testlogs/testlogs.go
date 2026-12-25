// Package testlogs — тестовая оснастка для перехвата записей slog по
// умолчанию; общий помощник вместо частных копий в пакетах тестов.
package testlogs

import (
	"bytes"
	"log"
	"log/slog"
	"strings"
	"sync"
	"testing"
)

// Buffer — буфер журнала, безопасный для параллельно пишущих горутин.
type Buffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *Buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

func (b *Buffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

// CaptureLogs: код пишет через slog по умолчанию — перехватываем записи
// в буфер, после теста возвращаем прежний логгер и вывод пакета log:
// SetDefault для defaultHandler не переподключает его, без восстановления
// вывода записи пропадают до конца прогона (50a.19). Тесты с перехватом
// не запускаются параллельно.
func CaptureLogs(t *testing.T) *Buffer {
	t.Helper()

	logs := &Buffer{}
	prev := slog.Default()
	prevOut, prevFlags := log.Writer(), log.Flags()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	t.Cleanup(func() {
		slog.SetDefault(prev)
		log.SetOutput(prevOut)
		log.SetFlags(prevFlags)
	})

	return logs
}

// LogContains сообщает, есть ли в логе запись, содержащая все подстроки wants.
func LogContains(logs string, wants ...string) bool {
	for _, record := range strings.Split(logs, "\n") {
		found := true

		for _, want := range wants {
			if !strings.Contains(record, want) {
				found = false
				break
			}
		}

		if found {
			return true
		}
	}

	return false
}
