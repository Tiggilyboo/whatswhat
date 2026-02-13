package models

import (
	"fmt"

	"github.com/tiggilyboo/whatswhat/internal/logging"
)

var modelLogger = logging.NewRootLogger("view.models")

func logDebug(args ...interface{}) {
	modelLogger.Debug().Msg(fmt.Sprint(args...))
}

func logDebugf(format string, args ...interface{}) {
	modelLogger.Debug().Msgf(format, args...)
}
