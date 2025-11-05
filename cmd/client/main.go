package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/galiherlangga/cloud-file-transfer-client/internal/config"
	"github.com/galiherlangga/cloud-file-transfer-client/internal/logger"
	"github.com/galiherlangga/cloud-file-transfer-client/internal/uploader"
	"github.com/galiherlangga/cloud-file-transfer-client/internal/websocket"
)

var (
	version   = "dev"
	buildTime = "unknown"
	gitCommit = "unknown"
)

type Application struct {
	config    *config.Config
	logger    *logger.Logger
	ctx       context.Context
	cancel    context.CancelFunc
	wsClient  *websocket.Client
	uploader  *uploader.Uploader
	processor *websocket.CommandProcessor
}

func main() {
	var (
		configPath     = flag.String("config", "", "Path to configuration file")
		showVersion    = flag.Bool("version", false, "Show version information")
		showHelp       = flag.Bool("help", false, "Show help information")
		logLevel       = flag.String("log-level", "", "Override log level (debug, info, warn, error)")
		clientID       = flag.String("client-id", "", "Override client ID")
		serverURL      = flag.String("server-url", "", "Override server URL")
		apiKey         = flag.String("api-key", "", "Override API key")
		dataDir        = flag.String("data-dir", "", "Override data directory")
		validateConfig = flag.Bool("validate-config", false, "Validate configuration and exit")
	)
	flag.Parse()

	if *showVersion {
		showVersionInfo()
		return
	}

	if *showHelp {
		showHelpInfo()
		return
	}

	cfg, err := loadConfiguration(*configPath, *logLevel, *clientID, *serverURL, *apiKey, *dataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading configuration: %v\n", err)
		os.Exit(1)
	}

	if *validateConfig {
		fmt.Printf("Configuration validation successful\n")
		fmt.Printf("Client ID: %s\n", cfg.Client.ID)
		fmt.Printf("Server URL: %s\n", cfg.Server.URL)
		fmt.Printf("API URL: %s\n", cfg.Server.APIURL)
		fmt.Printf("Data Directory: %s\n", cfg.Client.DataDir)
		fmt.Printf("Log Level: %s\n", cfg.Logging.Level)
		fmt.Printf("Chunked Upload Threshold: %d bytes (%.1f MB)\n",
			cfg.Upload.ChunkedUpload.Threshold,
			float64(cfg.Upload.ChunkedUpload.Threshold)/1024/1024)
		fmt.Printf("Chunk Size: %d bytes (%.1f MB)\n",
			cfg.Upload.ChunkedUpload.ChunkSize,
			float64(cfg.Upload.ChunkedUpload.ChunkSize)/1024/1024)
		fmt.Printf("Resume Enabled: %t\n", cfg.Upload.ChunkedUpload.EnableResume)
		return
	}

	log, err := initializeLogger(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error initializing logger: %v\n", err)
		os.Exit(1)
	}
	defer log.Close()

	log.WithFields(logger.Fields{
		"version":                version,
		"build_time":             buildTime,
		"git_commit":             gitCommit,
		"client_id":              cfg.Client.ID,
		"server_url":             cfg.Server.URL,
		"chunked_upload_enabled": cfg.Upload.ChunkedUpload.EnableResume,
		"chunk_threshold":        cfg.Upload.ChunkedUpload.Threshold,
	}).Info("File Transfer Client starting")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	app := &Application{
		config: cfg,
		logger: log,
		ctx:    ctx,
		cancel: cancel,
	}

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	if err := app.initialize(); err != nil {
		log.WithError(err).Error("Failed to initialize application")
		os.Exit(1)
	}

	errChan := make(chan error, 1)
	go func() {
		if err := app.startWebSocketClient(); err != nil {
			errChan <- fmt.Errorf("websocket client error: %w", err)
		}
	}()

	log.Info("Application started successfully - ready for file transfer commands")

	select {
	case sig := <-sigChan:
		log.WithFields(logger.Fields{
			"signal": sig.String(),
		}).Info("Received shutdown signal")
		app.shutdown("signal")
	case err := <-errChan:
		log.WithError(err).Error("Application error occurred")
		app.shutdown("error")
		os.Exit(1)
	}

	log.Info("Application shutdown complete")
}

func loadConfiguration(configPath, logLevel, clientID, serverURL, apiKey, dataDir string) (*config.Config, error) {
	cfg, err := config.Load(configPath)
	if err != nil {
		return nil, fmt.Errorf("failed to load config: %w", err)
	}

	if logLevel != "" {
		cfg.Logging.Level = logLevel
	}
	if clientID != "" {
		cfg.Client.ID = clientID
	}
	if serverURL != "" {
		cfg.Server.URL = serverURL
	}
	if apiKey != "" {
		cfg.Server.APIKey = apiKey
	}
	if dataDir != "" {
		cfg.Client.DataDir = dataDir
	}

	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("config validation failed: %w", err)
	}

	if err := cfg.ProcessPaths(); err != nil {
		return nil, fmt.Errorf("path processing failed: %w", err)
	}

	return cfg, nil
}

func initializeLogger(cfg *config.Config) (*logger.Logger, error) {
	logConfig := logger.LogConfig{
		Level:         cfg.Logging.Level,
		Format:        cfg.Logging.Format,
		File:          cfg.Logging.File,
		IncludeCaller: false,
		Rotation: logger.RotationConfig{
			Enabled: false,
		},
	}

	return logger.New(logConfig)
}

func (a *Application) initialize() error {
	a.logger.Info("Initializing application components")

	a.uploader = uploader.NewUploader(a.config, a.logger)
	a.logger.WithFields(logger.Fields{
		"upload_url":               a.uploader.GetUploadURL(),
		"chunked_upload_threshold": a.config.Upload.ChunkedUpload.Threshold,
		"chunk_size":               a.config.Upload.ChunkedUpload.ChunkSize,
		"concurrent_chunks":        a.config.Upload.ChunkedUpload.MaxConcurrentChunks,
		"resume_enabled":           a.config.Upload.ChunkedUpload.EnableResume,
	}).Info("Uploader initialized with chunked upload support")

	a.wsClient = websocket.New(websocket.ClientOptions{
		Config:           a.config,
		Logger:           a.logger,
		MessageQueueSize: 50,
	})

	a.processor = websocket.NewCommandProcessor(a.wsClient, a.logger, a.uploader)

	a.logger.WithFields(logger.Fields{
		"server_url":         a.config.Server.URL,
		"client_id":          a.config.Client.ID,
		"data_dir":           a.config.Client.DataDir,
		"reconnect_attempts": a.config.Connection.ReconnectAttempts,
	}).Info("WebSocket components initialized")

	return nil
}

func (a *Application) startWebSocketClient() error {
	a.logger.Info("Starting WebSocket client connection")

	if a.config.Connection.ReconnectAttempts > 0 {
		a.wsClient.StartReconnectLoop()
	}

	if err := a.wsClient.Connect(); err != nil {
		a.logger.WithError(err).Error("Initial WebSocket connection failed")

		if a.config.Connection.ReconnectAttempts == 0 {
			return fmt.Errorf("websocket connection failed: %w", err)
		}

		a.logger.Warn("Will attempt to reconnect automatically")
	} else {
		a.logger.Info("Initial WebSocket connection successful")
	}

	go a.monitorConnection()

	<-a.ctx.Done()

	a.logger.Info("Shutting down WebSocket client")
	return a.wsClient.Close()
}

func (a *Application) monitorConnection() {
	ticker := time.NewTicker(60 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-a.ctx.Done():
			return
		case <-ticker.C:
			if a.wsClient.IsConnected() {
				stats := a.wsClient.GetStats()
				a.logger.WithFields(logger.Fields{
					"connected":         true,
					"messages_sent":     stats.MessagesSent,
					"messages_received": stats.MessagesReceived,
					"uptime":            stats.Uptime,
				}).Debug("WebSocket connection healthy")
			} else {
				a.logger.WithFields(logger.Fields{
					"connected": false,
					"state":     a.wsClient.GetState().String(),
				}).Warn("WebSocket disconnected")
			}
		}
	}
}

func (a *Application) shutdown(reason string) {
	a.logger.WithFields(logger.Fields{
		"reason": reason,
	}).Info("Starting graceful shutdown")

	a.cancel()

	shutdownTimeout := 15 * time.Second
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer shutdownCancel()

	done := make(chan struct{})
	go func() {
		defer close(done)

		if a.wsClient != nil {
			a.logger.Debug("Closing WebSocket client")
			if err := a.wsClient.Close(); err != nil {
				a.logger.WithError(err).Error("Error closing WebSocket client")
			}
		}

		if a.uploader != nil {
			a.logger.Debug("Closing uploader")
			if err := a.uploader.Close(); err != nil {
				a.logger.WithError(err).Error("Error closing uploader")
			}
		}

		a.logger.Debug("All components shut down")
	}()

	select {
	case <-shutdownCtx.Done():
		a.logger.Warn("Shutdown timeout exceeded, forcing exit")
	case <-done:
		a.logger.Info("Graceful shutdown completed")
	}
}

func showVersionInfo() {
	fmt.Printf("File Transfer Client (Simplified)\n")
	fmt.Printf("Version:     %s\n", version)
	fmt.Printf("Build Time:  %s\n", buildTime)
	fmt.Printf("Git Commit:  %s\n", gitCommit)
	fmt.Printf("Features:    Chunked Upload, Resume Capability, NAT Traversal\n")
}

func showHelpInfo() {
	fmt.Printf("File Transfer Client - Simplified Large File Transfer System\n")
	fmt.Printf("Specialized for reliable file transfer from clients behind NAT/firewalls\n\n")

	fmt.Printf("CORE FEATURES:\n")
	fmt.Printf("  • WebSocket connection for NAT traversal\n")
	fmt.Printf("  • Chunked upload for large files (GB+ capable)\n")
	fmt.Printf("  • Resume capability for interrupted transfers\n")
	fmt.Printf("  • Automatic reconnection with backoff\n\n")

	fmt.Printf("Usage:\n")
	fmt.Printf("  %s [OPTIONS]\n\n", os.Args[0])

	fmt.Printf("Options:\n")
	flag.PrintDefaults()

	fmt.Printf("\nExamples:\n")
	fmt.Printf("  %s --config /etc/client/config.yaml\n", os.Args[0])
	fmt.Printf("  %s --client-id restaurant-001 --server-url wss://server.com/ws\n", os.Args[0])
	fmt.Printf("  %s --validate-config\n", os.Args[0])
	fmt.Printf("  %s --log-level debug\n", os.Args[0])

	fmt.Printf("\nEnvironment Variables:\n")
	fmt.Printf("  CLIENT_SERVER_URL      - WebSocket server URL\n")
	fmt.Printf("  CLIENT_SERVER_API_KEY  - Authentication key\n")
	fmt.Printf("  CLIENT_CLIENT_ID       - Unique client identifier\n")
	fmt.Printf("  CLIENT_CLIENT_DATA_DIR - Directory containing files to upload\n")
	fmt.Printf("  CLIENT_LOGGING_LEVEL   - Log level (debug, info, warn, error)\n")

	fmt.Printf("\nConfiguration:\n")
	fmt.Printf("  Default config locations:\n")
	fmt.Printf("    ./configs/config.yaml\n")
	fmt.Printf("    ./config.yaml\n")
	fmt.Printf("    /etc/file-transfer-client/config.yaml\n")

	fmt.Printf("\nChunked Upload:\n")
	fmt.Printf("  Files larger than threshold (default: 50MB) automatically use\n")
	fmt.Printf("  chunked upload with resume capability for reliable large file transfers.\n")
}
