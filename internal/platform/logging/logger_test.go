package logging

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestNew(t *testing.T) {
	t.Run("uses default options", func(t *testing.T) {
		var output bytes.Buffer

		logger, err := New(&output, Options{})
		if err != nil {
			t.Fatal(err)
		}

		logger.Debug("debug message")
		logger.Info("info message")

		result := output.String()

		if strings.Contains(result, "debug message") {
			t.Error("debug message should be filtered")
		}

		if !strings.Contains(result, "info message") {
			t.Error("info message is missing")
		}
	})

	t.Run("supports debug level", func(t *testing.T) {
		var output bytes.Buffer

		logger, err := New(&output, Options{
			Level:  "debug",
			Format: "text",
		})
		if err != nil {
			t.Fatal(err)
		}

		logger.Debug("debug message")

		if !strings.Contains(output.String(), "debug message") {
			t.Error("debug message is missing")
		}
	})

	t.Run("filters lower severity messages", func(t *testing.T) {
		var output bytes.Buffer

		logger, err := New(&output, Options{
			Level:  "warn",
			Format: "text",
		})
		if err != nil {
			t.Fatal(err)
		}

		logger.Debug("debug message")
		logger.Info("info message")
		logger.Warn("warn message")
		logger.Error("error message")

		result := output.String()

		if strings.Contains(result, "debug message") ||
			strings.Contains(result, "info message") {
			t.Error("lower severity messages should be filtered")
		}

		if !strings.Contains(result, "warn message") ||
			!strings.Contains(result, "error message") {
			t.Error("expected log messages are missing")
		}
	})

	t.Run("writes structured JSON", func(t *testing.T) {
		var output bytes.Buffer

		logger, err := New(&output, Options{
			Level:  "info",
			Format: "json",
		})
		if err != nil {
			t.Fatal(err)
		}

		logger.Info(
			"server started",
			"component", "server",
		)

		var result struct {
			Level     string `json:"level"`
			Message   string `json:"msg"`
			Component string `json:"component"`
		}

		if err := json.Unmarshal(output.Bytes(), &result); err != nil {
			t.Fatal(err)
		}

		if result.Level != "INFO" ||
			result.Message != "server started" ||
			result.Component != "server" {
			t.Errorf("unexpected log output: %+v", result)
		}
	})

	t.Run("rejects invalid level", func(t *testing.T) {
		var output bytes.Buffer

		_, err := New(&output, Options{
			Level: "invalid",
		})

		if err == nil {
			t.Error("expected invalid log level error")
		}
	})

	t.Run("rejects invalid format", func(t *testing.T) {
		var output bytes.Buffer

		_, err := New(&output, Options{
			Format: "invalid",
		})

		if err == nil {
			t.Error("expected invalid log format error")
		}
	})
}
