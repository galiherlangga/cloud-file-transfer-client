package logger

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sirupsen/logrus"
	"gopkg.in/natefinch/lumberjack.v2"
)

type Logger struct {
	*logrus.Logger
	config LogConfig
}

type LogConfig struct {
	Level         string
	Format        string
	File          string
	IncludeCaller bool
	Rotation      RotationConfig
}

type RotationConfig struct {
	Enabled  bool
	MaxSize  int
	MaxFiles int
	MaxAge   int
	Compress bool
}

type Fields map[string]interface{}

func New(config LogConfig) (*Logger, error) {
	log := logrus.New()

	level, err := logrus.ParseLevel(strings.ToLower(config.Level))
	if err != nil {
		return nil, fmt.Errorf("invalid log level '%s': %w", config.Level, err)
	}
	log.SetLevel(level)

	switch strings.ToLower(config.Format) {
	case "json":
		log.SetFormatter(&logrus.JSONFormatter{
			TimestampFormat: time.RFC3339,
			FieldMap: logrus.FieldMap{
				logrus.FieldKeyTime:  "timestamp",
				logrus.FieldKeyLevel: "level",
				logrus.FieldKeyMsg:   "message",
				logrus.FieldKeyFunc:  "function",
			},
		})
	case "text":
		log.SetFormatter(&logrus.TextFormatter{
			TimestampFormat: time.RFC3339,
			FullTimestamp:   true,
			ForceColors:     false,
		})
	default:
		return nil, fmt.Errorf("unsupported log format: %s", config.Format)
	}

	log.SetReportCaller(config.IncludeCaller)

	var output io.Writer = os.Stdout

	if config.File != "" {
		// Ensure log directory exists
		logDir := filepath.Dir(config.File)
		if err := os.MkdirAll(logDir, 0755); err != nil {
			return nil, fmt.Errorf("failed to create log directory: %w", err)
		}

		if config.Rotation.Enabled {
			// Use lumberjack for log rotation
			output = &lumberjack.Logger{
				Filename:   config.File,
				MaxSize:    config.Rotation.MaxSize, // MB
				MaxBackups: config.Rotation.MaxFiles,
				MaxAge:     config.Rotation.MaxAge, // days
				Compress:   config.Rotation.Compress,
				LocalTime:  true,
			}
		} else {
			// Simple file output without rotation
			file, err := os.OpenFile(config.File, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
			if err != nil {
				return nil, fmt.Errorf("failed to open log file: %w", err)
			}
			output = file
		}

		// For development, also log to stdout
		if strings.ToLower(config.Level) == "debug" {
			output = io.MultiWriter(output, os.Stdout)
		}
	}

	log.SetOutput(output)

	logger := &Logger{
		Logger: log,
		config: config,
	}

	// Log initialization
	logger.WithFields(Fields{
		"level":          config.Level,
		"format":         config.Format,
		"file":           config.File,
		"rotation":       config.Rotation.Enabled,
		"include_caller": config.IncludeCaller,
	}).Info("Logger initialized")

	return logger, nil
}

// WithFields creates a new entry with the specified fields
func (l *Logger) WithFields(fields Fields) *logrus.Entry {
	return l.Logger.WithFields(logrus.Fields(fields))
}

// WithField creates a new entry with a single field
func (l *Logger) WithField(key string, value interface{}) *logrus.Entry {
	return l.Logger.WithField(key, value)
}

// WithError creates a new entry with an error field
func (l *Logger) WithError(err error) *logrus.Entry {
	return l.Logger.WithError(err)
}

// Connection logging methods
func (l *Logger) LogConnection(event string, fields Fields) {
	if fields == nil {
		fields = Fields{}
	}
	fields["component"] = "connection"
	fields["event"] = event
	l.WithFields(fields).Info("Connection event")
}

func (l *Logger) LogConnectionError(event string, err error, fields Fields) {
	if fields == nil {
		fields = Fields{}
	}
	fields["component"] = "connection"
	fields["event"] = event
	l.WithFields(fields).WithError(err).Error("Connection error")
}

// Upload logging methods
func (l *Logger) LogUploadStart(filename string, size int64) {
	l.WithFields(Fields{
		"component": "upload",
		"event":     "start",
		"filename":  filename,
		"size":      size,
	}).Info("Upload started")
}

func (l *Logger) LogUploadProgress(filename string, uploaded int64, total int64) {
	progress := float64(uploaded) / float64(total) * 100
	l.WithFields(Fields{
		"component": "upload",
		"event":     "progress",
		"filename":  filename,
		"uploaded":  uploaded,
		"total":     total,
		"progress":  fmt.Sprintf("%.1f%%", progress),
	}).Debug("Upload progress")
}

func (l *Logger) LogUploadComplete(filename string, size int64, duration time.Duration) {
	l.WithFields(Fields{
		"component": "upload",
		"event":     "complete",
		"filename":  filename,
		"size":      size,
		"duration":  duration.String(),
	}).Info("Upload completed")
}

func (l *Logger) LogUploadError(filename string, err error, attempt int) {
	l.WithFields(Fields{
		"component": "upload",
		"event":     "error",
		"filename":  filename,
		"attempt":   attempt,
	}).WithError(err).Error("Upload failed")
}

// WebSocket logging methods
func (l *Logger) LogWebSocketEvent(event string, fields Fields) {
	if fields == nil {
		fields = Fields{}
	}
	fields["component"] = "websocket"
	fields["event"] = event
	l.WithFields(fields).Info("WebSocket event")
}

func (l *Logger) LogWebSocketError(event string, err error, fields Fields) {
	if fields == nil {
		fields = Fields{}
	}
	fields["component"] = "websocket"
	fields["event"] = event
	l.WithFields(fields).WithError(err).Error("WebSocket error")
}

// Command logging methods
func (l *Logger) LogCommandReceived(command string, fields Fields) {
	if fields == nil {
		fields = Fields{}
	}
	fields["component"] = "command"
	fields["event"] = "received"
	fields["command"] = command
	l.WithFields(fields).Info("Command received")
}

func (l *Logger) LogCommandProcessed(command string, success bool, duration time.Duration) {
	level := logrus.InfoLevel
	if !success {
		level = logrus.ErrorLevel
	}

	l.WithFields(Fields{
		"component": "command",
		"event":     "processed",
		"command":   command,
		"success":   success,
		"duration":  duration.String(),
	}).Log(level, "Command processed")
}

// File operation logging methods
func (l *Logger) LogFileOperation(operation, filename string, fields Fields) {
	if fields == nil {
		fields = Fields{}
	}
	fields["component"] = "file"
	fields["operation"] = operation
	fields["filename"] = filename
	l.WithFields(fields).Debug("File operation")
}

func (l *Logger) LogFileError(operation, filename string, err error) {
	l.WithFields(Fields{
		"component": "file",
		"operation": operation,
		"filename":  filename,
	}).WithError(err).Error("File operation failed")
}

// Health check logging methods
func (l *Logger) LogHealthCheck(status string, fields Fields) {
	if fields == nil {
		fields = Fields{}
	}
	fields["component"] = "health"
	fields["status"] = status
	l.WithFields(fields).Debug("Health check")
}

// Security logging methods
func (l *Logger) LogSecurityEvent(event string, fields Fields) {
	if fields == nil {
		fields = Fields{}
	}
	fields["component"] = "security"
	fields["event"] = event
	l.WithFields(fields).Warn("Security event")
}

func (l *Logger) LogSecurityError(event string, err error, fields Fields) {
	if fields == nil {
		fields = Fields{}
	}
	fields["component"] = "security"
	fields["event"] = event
	l.WithFields(fields).WithError(err).Error("Security error")
}

// Application lifecycle logging methods
func (l *Logger) LogStartup(version, buildTime string) {
	l.WithFields(Fields{
		"component":  "app",
		"event":      "startup",
		"version":    version,
		"build_time": buildTime,
	}).Info("Application starting")
}

func (l *Logger) LogShutdown(reason string) {
	l.WithFields(Fields{
		"component": "app",
		"event":     "shutdown",
		"reason":    reason,
	}).Info("Application shutting down")
}

func (l *Logger) LogConfigLoaded(configPath string) {
	l.WithFields(Fields{
		"component":   "app",
		"event":       "config_loaded",
		"config_path": configPath,
	}).Info("Configuration loaded")
}

// Performance logging methods
func (l *Logger) LogPerformance(operation string, duration time.Duration, fields Fields) {
	if fields == nil {
		fields = Fields{}
	}
	fields["component"] = "performance"
	fields["operation"] = operation
	fields["duration"] = duration.String()

	// Log as warning if operation took too long
	level := logrus.InfoLevel
	if duration > 30*time.Second {
		level = logrus.WarnLevel
	}

	l.WithFields(fields).Log(level, "Performance metric")
}

// Error helper methods
func (l *Logger) LogFatal(msg string, fields Fields) {
	if fields == nil {
		fields = Fields{}
	}
	l.WithFields(fields).Fatal(msg)
}

func (l *Logger) LogFatalError(msg string, err error, fields Fields) {
	if fields == nil {
		fields = Fields{}
	}
	l.WithFields(fields).WithError(err).Fatal(msg)
}

// Audit logging methods
func (l *Logger) LogAudit(action string, fields Fields) {
	if fields == nil {
		fields = Fields{}
	}
	fields["component"] = "audit"
	fields["action"] = action
	fields["timestamp"] = time.Now().UTC().Format(time.RFC3339)
	l.WithFields(fields).Info("Audit log")
}

// Network logging methods
func (l *Logger) LogNetworkEvent(event string, fields Fields) {
	if fields == nil {
		fields = Fields{}
	}
	fields["component"] = "network"
	fields["event"] = event
	l.WithFields(fields).Debug("Network event")
}

func (l *Logger) LogNetworkError(event string, err error, fields Fields) {
	if fields == nil {
		fields = Fields{}
	}
	fields["component"] = "network"
	fields["event"] = event
	l.WithFields(fields).WithError(err).Error("Network error")
}

// GetLevel returns the current log level
func (l *Logger) GetLevel() logrus.Level {
	return l.Logger.GetLevel()
}

// SetLevel changes the log level
func (l *Logger) SetLevel(level string) error {
	lvl, err := logrus.ParseLevel(strings.ToLower(level))
	if err != nil {
		return fmt.Errorf("invalid log level '%s': %w", level, err)
	}
	l.Logger.SetLevel(lvl)
	return nil
}

// Close closes any open file handles
func (l *Logger) Close() error {
	if l.config.File != "" && l.config.Rotation.Enabled {
		if closer, ok := l.Logger.Out.(io.Closer); ok {
			return closer.Close()
		}
	}
	return nil
}

// IsDebugEnabled returns true if debug logging is enabled
func (l *Logger) IsDebugEnabled() bool {
	return l.Logger.GetLevel() >= logrus.DebugLevel
}

// IsTraceEnabled returns true if trace logging is enabled
func (l *Logger) IsTraceEnabled() bool {
	return l.Logger.GetLevel() >= logrus.TraceLevel
}

// GetConfig returns the logger configuration
func (l *Logger) GetConfig() LogConfig {
	return l.config
}
