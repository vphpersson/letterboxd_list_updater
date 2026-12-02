package main

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	altshiftErrors "github.com/altshiftab/utils_go/pkg/errors"
)

func TestReadPasswordFile(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		content  string
		expected string
		wantErr  bool
	}{
		{name: "bare", content: "NghD5", expected: "NghD5"},
		{name: "one trailing newline", content: "a b\n", expected: "a b"},
		{name: "crlf", content: "a\r\n", expected: "a"},
		{name: "spaces kept", content: " a \n", expected: " a "},
		{name: "empty", content: "\n", wantErr: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), "letterboxd-password")
			if err := os.WriteFile(path, []byte(testCase.content), 0o600); err != nil {
				t.Fatalf("write file: %v", err)
			}

			password, err := readPasswordFile(path)
			if testCase.wantErr {
				if err == nil {
					t.Fatal("expected an error")
				}
				return
			}
			if err != nil || password != testCase.expected {
				t.Errorf("unexpected: %q %v", password, err)
			}
		})
	}

	if _, err := readPasswordFile(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("expected an error for a missing file")
	}
}

func TestReadPort(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		value    string
		expected int
		wantIs   error
	}{
		{name: "the default", value: "8080", expected: 8080},
		{name: "the highest", value: "65535", expected: 65535},
		{name: "not a number", value: "http", wantIs: altshiftErrors.ErrParseError},
		{name: "past the highest", value: "65536", wantIs: errPortRange},
		{name: "below none", value: "-1", wantIs: errPortRange},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			port, err := readPort(testCase.value)
			if testCase.wantIs != nil {
				if !errors.Is(err, testCase.wantIs) {
					t.Fatalf("err %v, want %v", err, testCase.wantIs)
				}
				return
			}
			if err != nil || port != testCase.expected {
				t.Errorf("port %d, err %v, want %d", port, err, testCase.expected)
			}
		})
	}
}

// TestLogStarting holds the start's line to the shape Elasticsearch's mapping has for a port: server.port, a number,
// as the service's logger writes it.
//
//nolint:paralleltest // The line is written through slog's default logger, which the test sets.
func TestLogStarting(t *testing.T) {
	testCases := []struct {
		name string
		port int
	}{
		{name: "the default", port: 8080},
		{name: "another", port: 8086},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			var buffer bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(newLogger(&buffer).Logger)
			t.Cleanup(func() { slog.SetDefault(previous) })

			logStarting(t.Context(), testCase.port)

			var line map[string]any
			if err := json.Unmarshal(bytes.TrimSpace(buffer.Bytes()), &line); err != nil {
				t.Fatalf("json unmarshal %q: %v", buffer.String(), err)
			}
			if _, ok := line["port"]; ok {
				t.Errorf("a bare port in %v", line)
			}
			server, ok := line["server"].(map[string]any)
			if !ok || server["port"] != float64(testCase.port) {
				t.Errorf("server = %#v, want an object with the port %d as a number", line["server"], testCase.port)
			}
		})
	}
}
