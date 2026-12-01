package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/chip-in-v2/step-ca-cloud-run/internal/stepconfig"
)

const (
	defaultListenAddress     = ":8080"
	defaultUpstreamURL       = "https://127.0.0.1:9000"
	defaultConfigPath        = "/tmp/step-ca/ca.json"
	defaultStepCABinary      = "/usr/local/bin/step-ca"
	defaultRootCertificate   = "/opt/step-ca/certs/root_ca.crt"
	defaultIntermediateCert  = "/opt/step-ca/certs/intermediate_ca.crt"
	defaultJWKPublicKey      = "/opt/step-ca/config/jwk-provisioner-public.json"
	defaultJWKEncryptedKey   = "/opt/step-ca/config/jwk-provisioner-encrypted-key.txt"
	defaultX5CRoot           = "/opt/step-ca/certs/x5c_root_ca.crt"
	defaultIntermediateKey   = "/run/secrets/step-ca-key/value"
	defaultIntermediatePass  = "/run/secrets/step-ca-password/value"
	defaultShutdownWait      = 20 * time.Second
	defaultReadHeaderTimeout = 10 * time.Second
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("step-ca gateway stopped", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	options := stepconfig.Options{
		RootCertificatePath:         envOrDefault("ROOT_CERTIFICATE_PATH", defaultRootCertificate),
		IntermediateCertificatePath: envOrDefault("INTERMEDIATE_CERTIFICATE_PATH", defaultIntermediateCert),
		IntermediateKeyPath:         envOrDefault("INTERMEDIATE_KEY_PATH", defaultIntermediateKey),
		JWKPublicKeyPath:            envOrDefault("JWK_PUBLIC_KEY_PATH", defaultJWKPublicKey),
		JWKEncryptedKeyPath:         envOrDefault("JWK_ENCRYPTED_KEY_PATH", defaultJWKEncryptedKey),
		X5CRootCertificatePath:      envOrDefault("X5C_ROOT_CERTIFICATE_PATH", defaultX5CRoot),
		DatabaseDataSource:          os.Getenv("DB_DATA_SOURCE"),
		DatabaseName:                os.Getenv("DB_NAME"),
		DNSSuffix:                   os.Getenv("CERTIFICATE_DNS_SUFFIX"),
		ACMEName:                    envOrDefault("ACME_PROVISIONER_NAME", "acme"),
		JWKName:                     envOrDefault("JWK_PROVISIONER_NAME", "cert-manager"),
		X5CName:                     envOrDefault("X5C_PROVISIONER_NAME", "x5c"),
	}

	config, err := stepconfig.Build(options)
	if err != nil {
		return fmt.Errorf("build step-ca configuration: %w", err)
	}
	configPath := envOrDefault("STEP_CA_CONFIG_PATH", defaultConfigPath)
	if err := writeConfig(configPath, config); err != nil {
		return err
	}

	passwordPath := envOrDefault("INTERMEDIATE_PASSWORD_PATH", defaultIntermediatePass)
	command := envOrDefault("STEP_CA_BINARY", defaultStepCABinary)
	stepCA := exec.Command(command, "--password-file", passwordPath, configPath)
	stepCA.Stdout = os.Stdout
	stepCA.Stderr = os.Stderr
	if err := stepCA.Start(); err != nil {
		return fmt.Errorf("start step-ca: %w", err)
	}

	upstream, err := url.Parse(envOrDefault("STEP_CA_UPSTREAM_URL", defaultUpstreamURL))
	if err != nil {
		_ = stopProcess(stepCA)
		return fmt.Errorf("parse upstream URL: %w", err)
	}
	handler, err := stepconfig.ReverseProxy(upstream)
	if err != nil {
		_ = stopProcess(stepCA)
		return fmt.Errorf("create reverse proxy: %w", err)
	}
	handler = logRequests(logger, handler)

	server := &http.Server{
		Addr:              envOrDefault("LISTEN_ADDRESS", defaultListenAddress),
		Handler:           handler,
		ReadHeaderTimeout: defaultReadHeaderTimeout,
	}

	serverErrors := make(chan error, 1)
	go func() {
		logger.Info("HTTP gateway listening", "address", server.Addr, "upstream", upstream.String())
		serverErrors <- server.ListenAndServe()
	}()

	stepCAErrors := make(chan error, 1)
	go func() {
		stepCAErrors <- stepCA.Wait()
	}()

	var runErr error
	select {
	case <-ctx.Done():
		logger.Info("shutdown requested")
	case err := <-serverErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			runErr = fmt.Errorf("HTTP server: %w", err)
		}
	case err := <-stepCAErrors:
		if err != nil {
			runErr = fmt.Errorf("step-ca exited: %w", err)
		} else {
			runErr = errors.New("step-ca exited unexpectedly")
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), defaultShutdownWait)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("HTTP shutdown failed", "error", err)
	}
	if stepCA.Process != nil {
		if err := stopProcess(stepCA); err != nil && runErr == nil {
			runErr = fmt.Errorf("stop step-ca: %w", err)
		}
	}
	return runErr
}

func writeConfig(path string, config stepconfig.Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create configuration directory: %w", err)
	}
	data, err := json.Marshal(config)
	if err != nil {
		return fmt.Errorf("marshal step-ca configuration: %w", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write step-ca configuration: %w", err)
	}
	return nil
}

func stopProcess(command *exec.Cmd) error {
	if command.Process == nil {
		return nil
	}
	if err := command.Process.Signal(syscall.SIGTERM); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	return nil
}

func logRequests(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		start := time.Now()
		recorder := &statusRecorder{ResponseWriter: writer, status: http.StatusOK}
		next.ServeHTTP(recorder, request)
		logger.Info("request",
			"method", request.Method,
			"path", request.URL.EscapedPath(),
			"status", recorder.status,
			"duration", time.Since(start).String(),
		)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

func envOrDefault(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
