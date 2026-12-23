// Package httperr хранит таблицу сервиса question «sentinel-ошибка → код» —
// общую для портов public и private. Имя пакета не http, чтобы не конфликтовать
// с net/http в импортёрах.
package httperr

import (
	"net/http"

	"github.com/parta4ok/kvs/question/internal/entities"
	"github.com/parta4ok/kvs/toolkit/pkg/httpx"
)

// StatusMap — достижимые из HTTP строки таблицы question.
var StatusMap = httpx.StatusMap{
	{Err: entities.ErrInvalidParam, Status: http.StatusBadRequest},
	{Err: entities.ErrForbidden, Status: http.StatusForbidden},
	{Err: entities.ErrNotFound, Status: http.StatusNotFound},
	{Err: entities.ErrInvalidState, Status: http.StatusConflict},
	{Err: entities.ErrUnprocessableEntity, Status: http.StatusUnprocessableEntity},
}
