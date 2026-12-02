package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	altshiftEnv "github.com/altshiftab/utils_go/pkg/env"
	altshiftErrors "github.com/altshiftab/utils_go/pkg/errors"
	"github.com/altshiftab/utils_go/pkg/errors/types/empty_error"
	altshiftMux "github.com/altshiftab/utils_go/pkg/http/mux"
	altshiftErrorLogger "github.com/altshiftab/utils_go/pkg/log/error_logger"
	"github.com/vphpersson/letterboxd_list_updater/api"
	letterboxdEndpoint "github.com/vphpersson/letterboxd_list_updater/api/types/endpoint"
)

// readPasswordFile reads the password from the file systemd hands the sealed
// credential over in, rather than from the environment, which any process of
// the same user can read through /proc.
func readPasswordFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", altshiftErrors.NewWithTrace(fmt.Errorf("os read file: %w", err), path)
	}

	password := strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
	if password == "" {
		return "", altshiftErrors.NewWithTrace(empty_error.New("password"), path)
	}
	return password, nil
}

var errPortRange = errors.New("the port is out of range")

// readPort is the port the service listens on, given as PORT.
func readPort(value string) (int, error) {
	port, err := strconv.Atoi(value)
	if err != nil {
		return 0, altshiftErrors.NewWithTrace(fmt.Errorf("%w: strconv atoi: %w", altshiftErrors.ErrParseError, err), value)
	}
	if port < 0 || port > 65535 {
		return 0, altshiftErrors.NewWithTrace(fmt.Errorf("%w: %w", altshiftErrors.ErrValidationError, errPortRange), value)
	}
	return port, nil
}

// newLogger is utils_go's context logger, writing to writer: it writes the error a line's context carries as ECS's
// error object.
func newLogger(writer io.Writer) *altshiftErrorLogger.Logger {
	return altshiftErrorLogger.New(slog.NewJSONHandler(writer, nil))
}

// logStarting says the service is starting, and the port it listens on, as ECS has it: server.port, a number.
func logStarting(ctx context.Context, port int) {
	slog.InfoContext(ctx, "The Letterboxd list updater is starting.", slog.Group("server", slog.Int("port", port)))
}

func main() {
	logger := newLogger(os.Stdout)
	slog.SetDefault(logger.Logger)

	port, err := readPort(altshiftEnv.GetEnvWithDefault("PORT", "8080"))
	if err != nil {
		logger.FatalWithExitingMessage("An error occurred when reading the port.", err)
	}
	username := altshiftEnv.ReadEnvFatal("LETTERBOXD_USERNAME")
	passwordFile := altshiftEnv.ReadEnvFatal("LETTERBOXD_PASSWORD_FILE")

	password, err := readPasswordFile(passwordFile)
	if err != nil {
		logger.FatalWithExitingMessage("An error occurred when reading the Letterboxd password.", err)
	}

	client, err := api.NewClient(
		&api.Options{
			Username:         username,
			Password:         password,
			ChromePath:       altshiftEnv.GetEnvWithDefault("LETTERBOXD_CHROME_EXEC_PATH", ""),
			ProfileDirectory: altshiftEnv.GetEnvWithDefault("LETTERBOXD_CHROME_USER_DATA_DIR", ""),
		},
	)
	if err != nil {
		logger.FatalWithExitingMessage("An error occurred when creating the Letterboxd client.", err)
	}

	overview := letterboxdEndpoint.NewOverview()
	if err := overview.UpdateList.Initialize(client); err != nil {
		logger.FatalWithExitingMessage("An error occurred when initializing the update list endpoint.", err)
	}

	mux := altshiftMux.New()
	for _, endpoint := range overview.Endpoints() {
		if endpoint == nil {
			continue
		}
		if !endpoint.Initialized {
			logger.FatalWithExitingMessage(
				fmt.Sprintf("Endpoint \"%s %s\" is not initialized.", endpoint.Method, endpoint.Path),
				nil,
			)
		}
		mux.Add(endpoint.Endpoint)
	}

	httpServer := &http.Server{
		Addr:              net.JoinHostPort("", strconv.Itoa(port)),
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	logStarting(context.Background(), port)

	if err := httpServer.ListenAndServe(); err != nil {
		logger.FatalWithExitingMessage(
			"An error occurred when listening and serving.",
			altshiftErrors.NewWithTrace(fmt.Errorf("http server listen and serve: %w", err), httpServer),
		)
	}
}
