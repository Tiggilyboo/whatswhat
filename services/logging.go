package services

import (
	"fmt"

	"github.com/tiggilyboo/whatswhat/internal/logging"
)

var serviceLogger = logging.NewRootLogger("services")

func logDebugf(format string, args ...interface{}) {
	serviceLogger.Debug().Msgf(format, args...)
}

func logErrorf(format string, args ...interface{}) {
	serviceLogger.Error().Msgf(format, args...)
}

func logInfo(args ...interface{}) {
	serviceLogger.Info().Msg(fmt.Sprint(args...))
}
