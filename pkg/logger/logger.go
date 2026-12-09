package logger

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

type Level int

const (
	LevelNone Level = iota
	LevelInfo
	LevelDebug
)

var (
	currentLevel = LevelInfo
	outWriter    io.Writer = os.Stdout
	mu           sync.Mutex
)

// SetOutput overrides the standard output destination for testing.
func SetOutput(out io.Writer) {
	mu.Lock()
	defer mu.Unlock()
	outWriter = out
}

// ResetOutput restores default standard output destinations.
func ResetOutput() {
	mu.Lock()
	defer mu.Unlock()
	outWriter = os.Stdout
}

// SetLevel sets the global logging level based on string input: "none", "info", "debug".
func SetLevel(levelStr string) {
	mu.Lock()
	defer mu.Unlock()
	switch strings.ToLower(strings.TrimSpace(levelStr)) {
	case "none", "off", "0", "false":
		currentLevel = LevelNone
	case "debug", "2", "verbose":
		currentLevel = LevelDebug
	case "info", "1", "true", "":
		currentLevel = LevelInfo
	default:
		currentLevel = LevelInfo
	}
}

// GetLevel returns the current log level.
func GetLevel() Level {
	mu.Lock()
	defer mu.Unlock()
	return currentLevel
}

// Info logs a message to stdout if the log level is Info or Debug.
func Info(format string, v ...interface{}) {
	mu.Lock()
	defer mu.Unlock()
	if currentLevel >= LevelInfo {
		timestamp := time.Now().UTC().Format("15:04:05")
		msg := fmt.Sprintf(format, v...)
		fmt.Fprintf(outWriter, "%s [INFO] %s\n", timestamp, msg)
	}
}

// Debug logs a message to stdout if the log level is Debug.
func Debug(format string, v ...interface{}) {
	mu.Lock()
	defer mu.Unlock()
	if currentLevel >= LevelDebug {
		timestamp := time.Now().UTC().Format("15:04:05")
		msg := fmt.Sprintf(format, v...)
		fmt.Fprintf(outWriter, "%s [DEBUG] %s\n", timestamp, msg)
	}
}

// Print logs raw messages to stdout regardless of log level, used for outputs.
func Print(format string, v ...interface{}) {
	mu.Lock()
	defer mu.Unlock()
	fmt.Fprintf(outWriter, format+"\n", v...)
}

// StartGroup writes a collapsible group header for GitHub / Forgejo Actions runners.
func StartGroup(name string) {
	mu.Lock()
	defer mu.Unlock()
	if currentLevel >= LevelInfo {
		fmt.Fprintf(outWriter, "::group::%s\n", name)
	}
}

// EndGroup writes a collapsible group terminator for GitHub / Forgejo Actions runners.
func EndGroup() {
	mu.Lock()
	defer mu.Unlock()
	if currentLevel >= LevelInfo {
		fmt.Fprintf(outWriter, "::endgroup::\n")
	}
}
