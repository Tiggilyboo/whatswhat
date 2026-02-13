package view

import (
	"fmt"

	"github.com/tiggilyboo/whatswhat/internal/logging"
)

var viewLogger = logging.NewRootLogger("view")

func logDebug(args ...interface{}) {
	viewLogger.Debug().Msg(fmt.Sprint(args...))
}

func logDebugf(format string, args ...interface{}) {
	viewLogger.Debug().Msgf(format, args...)
}

func logInfo(args ...interface{}) {
	viewLogger.Info().Msg(fmt.Sprint(args...))
}

func logInfof(format string, args ...interface{}) {
	viewLogger.Info().Msgf(format, args...)
}

func logWarnf(format string, args ...interface{}) {
	viewLogger.Warn().Msgf(format, args...)
}

func logErrorf(format string, args ...interface{}) {
	viewLogger.Error().Msgf(format, args...)
}
