package pix

import "errors"

var (
	ErrNotFound      = errors.New("charge not found")
	ErrInvalidInput  = errors.New("invalid input")
	ErrUnauthorized  = errors.New("unauthorized")
	ErrConflict      = errors.New("conflict")
	ErrProvider      = errors.New("provider error")
)
