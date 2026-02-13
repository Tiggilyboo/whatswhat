package db

import (
	"fmt"
	"os"
	"strings"

	"github.com/tiggilyboo/whatswhat/internal/logging"
)

var dbLogger = logging.NewRootLogger("db")

func sqlTraceEnabled() bool {
	return strings.TrimSpace(os.Getenv("WW_LOG_SQL_TRACE")) == "1"
}

func logSQLTracef(format string, args ...interface{}) {
	if !sqlTraceEnabled() {
		return
	}
	dbLogger.Debug().Msgf(format, args...)
}

func logDebugf(format string, args ...interface{}) {
	dbLogger.Debug().Msgf(format, args...)
}

func logWarnf(format string, args ...interface{}) {
	dbLogger.Warn().Msgf(format, args...)
}

func logErrorf(format string, args ...interface{}) {
	dbLogger.Error().Msgf(format, args...)
}

func logError(args ...interface{}) {
	dbLogger.Error().Msg(fmt.Sprint(args...))
}
