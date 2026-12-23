package httpx

import (
	"encoding/json"
	"errors"
	"net/http"
)

type ErrorResponse struct {
	StatusCode int    `json:"status_code"`
	ErrMsg     string `json:"err_msg"`
}

// statusTexts — транспортный словарь «код → текст»: единственный источник открытых текстов err_msg.
var statusTexts = map[int]string{
	http.StatusBadRequest:            "invalid param",
	http.StatusUnauthorized:         "unauthorized",
	http.StatusForbidden:            "forbidden",
	http.StatusNotFound:             "not found",
	http.StatusMethodNotAllowed:     "method not allowed",
	http.StatusConflict:             "conflict",
	http.StatusUnprocessableEntity:  "unprocessable entity",
	http.StatusInternalServerError: "internal error",
	http.StatusServiceUnavailable:   "service unavailable",
}

// ErrorStatus — строка таблицы сервиса «sentinel-ошибка → код ответа».
type ErrorStatus struct {
	Err    error
	Status int
}

// StatusMap — упорядоченный список, а не map: при совпадении берётся первая строка.
type StatusMap []ErrorStatus

// Error пишет ответ по первой строке таблицы с errors.Is; ошибка вне таблицы — 500 internal error.
func Error(w http.ResponseWriter, err error, m StatusMap) {
	for _, row := range m {
		if errors.Is(err, row.Err) {
			WriteError(w, row.Status, statusTexts[row.Status])
			return
		}
	}

	WriteError(w, http.StatusInternalServerError, statusTexts[http.StatusInternalServerError])
}

// WriteStatus пишет тело с открытым текстом кода из словаря.
func WriteStatus(w http.ResponseWriter, status int) {
	WriteError(w, status, statusTexts[status])
}

func WriteError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(ErrorResponse{StatusCode: status, ErrMsg: msg})
}
