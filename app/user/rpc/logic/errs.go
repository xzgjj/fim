package logic

import (
	"log/slog"

	"fim/pkg/errno"
)

func slogAny(err error) slog.Attr { return slog.Any("error", err) }

func errnoInternal() error { return errno.New(errno.InternalError, "") }
