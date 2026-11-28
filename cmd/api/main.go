// Command api runs the User Management service.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	mongodriver "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/karncomsci/backend-challenge/internal/adapters/auth"
	"github.com/karncomsci/backend-challenge/internal/adapters/mongo"
	"github.com/karncomsci/backend-challenge/internal/adapters/rest"
	"github.com/karncomsci/backend-challenge/internal/application"
	"github.com/karncomsci/backend-challenge/internal/config"
	"github.com/karncomsci/backend-challenge/internal/worker"
)

const (
	startupTimeout    = 10 * time.Second
	shutdownTimeout   = 10 * time.Second
	userCountInterval = 10 * time.Second
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("service stopped with an error", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	// ctx is cancelled on Ctrl+C or SIGTERM, which starts the graceful shutdown.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	client, err := mongodriver.Connect(options.Client().ApplyURI(cfg.MongoURI))
	if err != nil {
		return fmt.Errorf("configure mongodb client: %w", err)
	}
	// Deferred first, so MongoDB is disconnected last, after everything using it has stopped.
	defer func() {
		disconnectCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := client.Disconnect(disconnectCtx); err != nil {
			logger.Error("disconnect mongodb", "error", err)
		}
	}()

	startupCtx, cancelStartup := context.WithTimeout(ctx, startupTimeout)
	defer cancelStartup()
	if err := client.Ping(startupCtx, nil); err != nil {
		return fmt.Errorf("connect to mongodb: %w", err)
	}
	repo, err := mongo.NewUserRepository(startupCtx, client.Database(cfg.MongoDB))
	if err != nil {
		return err
	}

	hasher := auth.NewBcryptHasher()
	users := application.NewUserService(repo, hasher)
	authService := application.NewAuthService(repo, hasher, auth.NewJWTProvider(cfg.JWTSecret, cfg.JWTTTL))

	server := &http.Server{
		Addr:              ":" + cfg.HTTPPort,
		Handler:           rest.NewRouter(users, authService, logger),
		ReadHeaderTimeout: 5 * time.Second,
	}

	// The worker gets its own context so it keeps running until the HTTP
	// server has finished shutting down.
	workerCtx, stopWorker := context.WithCancel(context.Background())
	var workerDone sync.WaitGroup
	workerDone.Go(func() {
		worker.RunUserCounter(workerCtx, users, userCountInterval, logger)
	})

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("http server listening", "addr", server.Addr)
		if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	var runErr error
	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received")
	case err := <-serverErr:
		runErr = fmt.Errorf("http server: %w", err)
	}

	// Shutdown order: stop accepting requests and drain in-flight ones, stop
	// the worker, then (deferred above) disconnect from MongoDB.
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancelShutdown()
	if err := server.Shutdown(shutdownCtx); err != nil {
		runErr = errors.Join(runErr, fmt.Errorf("shutdown http server: %w", err))
	}
	stopWorker()
	workerDone.Wait()

	logger.Info("service stopped")
	return runErr
}
