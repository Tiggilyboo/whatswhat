package logging

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/rs/zerolog"
	"go.mau.fi/util/dbutil"
	walog "go.mau.fi/whatsmeow/util/log"
)

const (
	envLogLevel  = "WW_LOG_LEVEL"
	envLogFormat = "WW_LOG_FORMAT"
)

// NewRootLogger returns the base application logger with timestamp enabled.
func NewRootLogger(component string) zerolog.Logger {
	level := parseLevel(os.Getenv(envLogLevel))
	zerolog.SetGlobalLevel(level)

	var writer io.Writer = os.Stdout
	if strings.EqualFold(os.Getenv(envLogFormat), "console") {
		writer = zerolog.ConsoleWriter{Out: os.Stdout}
	}

	return zerolog.New(writer).With().Timestamp().Str("component", component).Logger()
}

func parseLevel(raw string) zerolog.Level {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "trace":
		return zerolog.TraceLevel
	case "debug":
		return zerolog.DebugLevel
	case "warn":
		return zerolog.WarnLevel
	case "error":
		return zerolog.ErrorLevel
	default:
		return zerolog.InfoLevel
	}
}

func Sub(logger zerolog.Logger, component string) zerolog.Logger {
	return logger.With().Str("component", component).Logger()
}

func DBLogger(logger zerolog.Logger) dbutil.DatabaseLogger {
	return dbutil.ZeroLogger(logger)
}

func NewWhatsmeowLogger(logger zerolog.Logger) walog.Logger {
	return &waLogger{logger: logger}
}

type waLogger struct {
	logger zerolog.Logger
}

func (w *waLogger) Warnf(msg string, args ...interface{}) {
	w.logger.Warn().Msgf(msg, args...)
}

func (w *waLogger) Errorf(msg string, args ...interface{}) {
	w.logger.Error().Msgf(msg, args...)
}

func (w *waLogger) Infof(msg string, args ...interface{}) {
	w.logger.Info().Msgf(msg, args...)
}

func (w *waLogger) Debugf(msg string, args ...interface{}) {
	w.logger.Debug().Msgf(msg, args...)
}

func (w *waLogger) Sub(module string) walog.Logger {
	next := w.logger.With().Str("module", module).Logger()
	return &waLogger{logger: next}
}

func FormatConnectFailure(reasonCode int, reasonText, message string) string {
	if strings.TrimSpace(message) == "" {
		return fmt.Sprintf("Connection failed (%d: %s).", reasonCode, reasonText)
	}
	return fmt.Sprintf("Connection failed (%d: %s): %s", reasonCode, reasonText, message)
}

func ClientOutdatedMessage() string {
	return "Client outdated. Please update dependencies and rebuild WhatsWhat."
}
