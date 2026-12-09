package logger_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/anoland/reviewbot/pkg/logger"
)

func TestSetLevel(t *testing.T) {
	tests := []struct {
		input    string
		expected logger.Level
	}{
		{"none", logger.LevelNone},
		{"off", logger.LevelNone},
		{"0", logger.LevelNone},
		{"info", logger.LevelInfo},
		{"INFO", logger.LevelInfo},
		{"debug", logger.LevelDebug},
		{"DEBUG", logger.LevelDebug},
		{"unknown", logger.LevelInfo},
	}

	for _, tt := range tests {
		logger.SetLevel(tt.input)
		if logger.GetLevel() != tt.expected {
			t.Errorf("SetLevel(%q) = %v; expected %v", tt.input, logger.GetLevel(), tt.expected)
		}
	}
}

func TestLoggerOutputAndGroups(t *testing.T) {
	var outBuf bytes.Buffer
	logger.SetOutput(&outBuf)
	defer logger.ResetOutput()

	logger.SetLevel("info")
	logger.StartGroup("Test Group")
	logger.Info("Hello %s", "World")
	logger.Debug("Should not appear in info mode")
	logger.EndGroup()

	outStr := outBuf.String()
	if !strings.Contains(outStr, "::group::Test Group") {
		t.Errorf("Expected StartGroup to output ::group::Test Group, got: %s", outStr)
	}
	if !strings.Contains(outStr, "[INFO] Hello World") {
		t.Errorf("Expected Info log to contain [INFO] Hello World, got: %s", outStr)
	}
	if strings.Contains(outStr, "[DEBUG]") {
		t.Errorf("Did not expect debug message in info mode, got: %s", outStr)
	}
	if !strings.Contains(outStr, "::endgroup::") {
		t.Errorf("Expected EndGroup to output ::endgroup::, got: %s", outStr)
	}

	// Test debug mode
	outBuf.Reset()
	logger.SetLevel("debug")
	logger.Debug("Debug visible")
	if !strings.Contains(outBuf.String(), "[DEBUG] Debug visible") {
		t.Errorf("Expected Debug visible, got: %s", outBuf.String())
	}

	// Test none mode
	outBuf.Reset()
	logger.SetLevel("none")
	logger.StartGroup("None Group")
	logger.Info("Hidden")
	logger.EndGroup()
	if outBuf.Len() > 0 {
		t.Errorf("Expected no output in none mode, got: %s", outBuf.String())
	}
}
