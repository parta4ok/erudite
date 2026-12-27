package entities

import "github.com/pkg/errors"

var (
	ErrInvalidParam        = errors.New("invalid param")
	ErrNotFound            = errors.New("not found")
	ErrInternal            = errors.New("internal error")
	ErrInvalidJWT          = errors.New("invalid JWT")
	ErrInvalidPassword     = errors.New("invalid password")
	ErrForbidden           = errors.New("forbidden")
	ErrAlreadyExists       = errors.New("already exists")
	ErrUnprocessableEntity = errors.New("unprocessable entity")
	ErrInvalidState        = errors.New("invalid state")
)
