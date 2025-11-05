package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/viper"
)

type Config struct {
	Server     ServerConfig     `mapstructure:"server" yaml:"server"`
	Client     ClientConfig     `mapstructure:"client" yaml:"client"`
	Upload     UploadConfig     `mapstructure:"upload" yaml:"upload"`
	Connection ConnectionConfig `mapstructure:"connection" yaml:"connection"`
	Logging    LoggingConfig    `mapstructure:"logging" yaml:"logging"`
}

type ServerConfig struct {
	URL    string `mapstructure:"url" yaml:"url"`
	APIURL string `mapstructure:"api_url" yaml:"api_url"`
	APIKey string `mapstructure:"api_key" yaml:"api_key"`
}

type ClientConfig struct {
	ID      string `mapstructure:"id" yaml:"id"`
	DataDir string `mapstructure:"data_dir" yaml:"data_dir"`
}

type UploadConfig struct {
	MaxFileSize   int64               `mapstructure:"max_file_size" yaml:"max_file_size"`
	Timeout       int                 `mapstructure:"timeout" yaml:"timeout"`
	MaxRetries    int                 `mapstructure:"max_retries" yaml:"max_retries"`
	ChunkedUpload ChunkedUploadConfig `mapstructure:"chunked_upload" yaml:"chunked_upload"`
	BatchUpload   BatchUploadConfig   `mapstructure:"batch_upload" yaml:"batch_upload"`
}

type ChunkedUploadConfig struct {
	Threshold           int64  `mapstructure:"threshold" yaml:"threshold"`
	ChunkSize           int64  `mapstructure:"chunk_size" yaml:"chunk_size"`
	MaxConcurrentChunks int    `mapstructure:"max_concurrent_chunks" yaml:"max_concurrent_chunks"`
	EnableResume        bool   `mapstructure:"enable_resume" yaml:"enable_resume"`
	ChunkTimeout        int    `mapstructure:"chunk_timeout" yaml:"chunk_timeout"`
	StateDir            string `mapstructure:"state_dir" yaml:"state_dir"`
}

type BatchUploadConfig struct {
	MaxWorkers        int   `mapstructure:"max_workers" yaml:"max_workers"`
	MaxBatchSize      int   `mapstructure:"max_batch_size" yaml:"max_batch_size"`
	EnableProgress    bool  `mapstructure:"enable_progress" yaml:"enable_progress"`
	MaxTotalSize      int64 `mapstructure:"max_total_size" yaml:"max_total_size"`
	WorkerTimeout     int   `mapstructure:"worker_timeout" yaml:"worker_timeout"`
	EnableRetryFailed bool  `mapstructure:"enable_retry_failed" yaml:"enable_retry_failed"`
}

type ConnectionConfig struct {
	ReconnectAttempts int `mapstructure:"reconnect_attempts" yaml:"reconnect_attempts"`
	ReconnectInterval int `mapstructure:"reconnect_interval" yaml:"reconnect_interval"`
	ConnectionTimeout int `mapstructure:"connection_timeout" yaml:"connection_timeout"`
	HeartbeatInterval int `mapstructure:"heartbeat_interval" yaml:"heartbeat_interval"`
}

type LoggingConfig struct {
	Level  string `mapstructure:"level" yaml:"level"`
	Format string `mapstructure:"format" yaml:"format"`
	File   string `mapstructure:"file" yaml:"file"`
}

var defaultConfig = Config{
	Server: ServerConfig{
		URL:    "ws://localhost:8080/ws",
		APIURL: "http://localhost:8080/api/v1",
		APIKey: "",
	},
	Client: ClientConfig{
		ID:      "client-001",
		DataDir: "./data",
	},
	Upload: UploadConfig{
		MaxFileSize: 5368709120, // 5GB default max
		Timeout:     300,        // 5 minutes
		MaxRetries:  3,
		ChunkedUpload: ChunkedUploadConfig{
			Threshold:           52428800,  // 50MB - when to start chunking
			ChunkSize:           5242880,   // 5MB per chunk
			MaxConcurrentChunks: 3,         // 3 concurrent chunks
			EnableResume:        true,      // Enable resume capability
			ChunkTimeout:        60,        // 1 minute per chunk
			StateDir:            "./state", // Progress state directory
		},
		BatchUpload: BatchUploadConfig{
			MaxWorkers:        3,           // 3 parallel workers for batch uploads
			MaxBatchSize:      50,          // Max 50 files per batch
			EnableProgress:    true,        // Enable progress reporting
			MaxTotalSize:      10737418240, // 10GB max total batch size
			WorkerTimeout:     600,         // 10 minutes per worker
			EnableRetryFailed: true,        // Retry failed uploads
		},
	},
	Connection: ConnectionConfig{
		ReconnectAttempts: 5,
		ReconnectInterval: 10, // 10 seconds
		ConnectionTimeout: 30, // 30 seconds
		HeartbeatInterval: 30, // 30 seconds
	},
	Logging: LoggingConfig{
		Level:  "info",
		Format: "json",
		File:   "./logs/client.log",
	},
}

// Load loads configuration from file and environment variables
func Load(configPath string) (*Config, error) {
	// Initialize viper
	v := viper.New()

	// Set config type
	v.SetConfigType("yaml")
	v.SetConfigName("config")

	// Add search paths
	if configPath != "" {
		v.SetConfigFile(configPath)
	} else {
		v.AddConfigPath("./configs")
		v.AddConfigPath("./")
		v.AddConfigPath("/etc/file-transfer-client")
	}

	// Set environment variable prefix and automatic env
	v.SetEnvPrefix("CLIENT")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	// Set defaults
	setDefaults(v)

	// Read config file
	if err := v.ReadInConfig(); err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			return nil, fmt.Errorf("error reading config file: %w", err)
		}
		// Config file not found is OK, we'll use defaults and env vars
	}

	// Unmarshal into config struct
	cfg := &Config{}
	if err := v.Unmarshal(cfg); err != nil {
		return nil, fmt.Errorf("error unmarshaling config: %w", err)
	}

	// Validate and process paths
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("config validation failed: %w", err)
	}

	if err := cfg.ProcessPaths(); err != nil {
		return nil, fmt.Errorf("error processing paths: %w", err)
	}

	return cfg, nil
}

// setDefaults sets default configuration values
func setDefaults(v *viper.Viper) {
	// Server defaults
	v.SetDefault("server.url", defaultConfig.Server.URL)
	v.SetDefault("server.api_url", defaultConfig.Server.APIURL)
	v.SetDefault("server.api_key", defaultConfig.Server.APIKey)

	// Client defaults
	v.SetDefault("client.id", defaultConfig.Client.ID)
	v.SetDefault("client.data_dir", defaultConfig.Client.DataDir)

	// Upload defaults
	v.SetDefault("upload.max_file_size", defaultConfig.Upload.MaxFileSize)
	v.SetDefault("upload.timeout", defaultConfig.Upload.Timeout)
	v.SetDefault("upload.max_retries", defaultConfig.Upload.MaxRetries)

	// Chunked upload defaults - ESSENTIAL FOR LARGE FILES
	v.SetDefault("upload.chunked_upload.threshold", defaultConfig.Upload.ChunkedUpload.Threshold)
	v.SetDefault("upload.chunked_upload.chunk_size", defaultConfig.Upload.ChunkedUpload.ChunkSize)
	v.SetDefault("upload.chunked_upload.max_concurrent_chunks", defaultConfig.Upload.ChunkedUpload.MaxConcurrentChunks)
	v.SetDefault("upload.chunked_upload.enable_resume", defaultConfig.Upload.ChunkedUpload.EnableResume)
	v.SetDefault("upload.chunked_upload.chunk_timeout", defaultConfig.Upload.ChunkedUpload.ChunkTimeout)
	v.SetDefault("upload.chunked_upload.state_dir", defaultConfig.Upload.ChunkedUpload.StateDir)

	// Batch upload defaults
	v.SetDefault("upload.batch_upload.max_workers", defaultConfig.Upload.BatchUpload.MaxWorkers)
	v.SetDefault("upload.batch_upload.max_batch_size", defaultConfig.Upload.BatchUpload.MaxBatchSize)
	v.SetDefault("upload.batch_upload.enable_progress", defaultConfig.Upload.BatchUpload.EnableProgress)
	v.SetDefault("upload.batch_upload.max_total_size", defaultConfig.Upload.BatchUpload.MaxTotalSize)
	v.SetDefault("upload.batch_upload.worker_timeout", defaultConfig.Upload.BatchUpload.WorkerTimeout)
	v.SetDefault("upload.batch_upload.enable_retry_failed", defaultConfig.Upload.BatchUpload.EnableRetryFailed)

	// Connection defaults
	v.SetDefault("connection.reconnect_attempts", defaultConfig.Connection.ReconnectAttempts)
	v.SetDefault("connection.reconnect_interval", defaultConfig.Connection.ReconnectInterval)
	v.SetDefault("connection.connection_timeout", defaultConfig.Connection.ConnectionTimeout)
	v.SetDefault("connection.heartbeat_interval", defaultConfig.Connection.HeartbeatInterval)

	// Logging defaults
	v.SetDefault("logging.level", defaultConfig.Logging.Level)
	v.SetDefault("logging.format", defaultConfig.Logging.Format)
	v.SetDefault("logging.file", defaultConfig.Logging.File)
}

// Validate validates the configuration
func (c *Config) Validate() error {
	// Validate server configuration
	if c.Server.URL == "" {
		return fmt.Errorf("server.url is required")
	}
	if c.Server.APIURL == "" {
		return fmt.Errorf("server.api_url is required")
	}

	// Validate client configuration
	if c.Client.ID == "" {
		return fmt.Errorf("client.id is required")
	}
	if c.Client.DataDir == "" {
		return fmt.Errorf("client.data_dir is required")
	}

	// Validate upload configuration
	if c.Upload.MaxFileSize <= 0 {
		return fmt.Errorf("upload.max_file_size must be positive")
	}
	if c.Upload.Timeout <= 0 {
		return fmt.Errorf("upload.timeout must be positive")
	}

	// Validate chunked upload configuration - ESSENTIAL VALIDATION
	if c.Upload.ChunkedUpload.Threshold <= 0 {
		return fmt.Errorf("upload.chunked_upload.threshold must be positive")
	}
	if c.Upload.ChunkedUpload.ChunkSize <= 0 {
		return fmt.Errorf("upload.chunked_upload.chunk_size must be positive")
	}
	if c.Upload.ChunkedUpload.MaxConcurrentChunks <= 0 {
		return fmt.Errorf("upload.chunked_upload.max_concurrent_chunks must be positive")
	}

	// Validate batch upload configuration
	if c.Upload.BatchUpload.MaxWorkers <= 0 {
		return fmt.Errorf("upload.batch_upload.max_workers must be positive")
	}
	if c.Upload.BatchUpload.MaxBatchSize <= 0 {
		return fmt.Errorf("upload.batch_upload.max_batch_size must be positive")
	}
	if c.Upload.BatchUpload.MaxTotalSize <= 0 {
		return fmt.Errorf("upload.batch_upload.max_total_size must be positive")
	}
	if c.Upload.BatchUpload.WorkerTimeout <= 0 {
		return fmt.Errorf("upload.batch_upload.worker_timeout must be positive")
	}

	// Validate connection configuration
	if c.Connection.ReconnectAttempts < 0 {
		return fmt.Errorf("connection.reconnect_attempts cannot be negative")
	}
	if c.Connection.ReconnectInterval <= 0 {
		return fmt.Errorf("connection.reconnect_interval must be positive")
	}

	// Validate logging configuration
	validLevels := []string{"debug", "info", "warn", "error"}
	levelValid := false
	for _, level := range validLevels {
		if c.Logging.Level == level {
			levelValid = true
			break
		}
	}
	if !levelValid {
		return fmt.Errorf("logging.level must be one of: %s", strings.Join(validLevels, ", "))
	}

	return nil
}

// ProcessPaths processes and creates necessary directories
func (c *Config) ProcessPaths() error {
	// Expand and create data directory
	dataDir, err := expandPath(c.Client.DataDir)
	if err != nil {
		return fmt.Errorf("invalid data directory path: %w", err)
	}
	c.Client.DataDir = dataDir

	if err := os.MkdirAll(c.Client.DataDir, 0755); err != nil {
		return fmt.Errorf("failed to create data directory: %w", err)
	}

	// Expand and create state directory for chunked uploads
	stateDir, err := expandPath(c.Upload.ChunkedUpload.StateDir)
	if err != nil {
		return fmt.Errorf("invalid state directory path: %w", err)
	}
	c.Upload.ChunkedUpload.StateDir = stateDir

	if err := os.MkdirAll(c.Upload.ChunkedUpload.StateDir, 0755); err != nil {
		return fmt.Errorf("failed to create state directory: %w", err)
	}

	// Expand log file path and create directory
	if c.Logging.File != "" {
		logFile, err := expandPath(c.Logging.File)
		if err != nil {
			return fmt.Errorf("invalid log file path: %w", err)
		}
		c.Logging.File = logFile

		logDir := filepath.Dir(c.Logging.File)
		if err := os.MkdirAll(logDir, 0755); err != nil {
			return fmt.Errorf("failed to create log directory: %w", err)
		}
	}

	return nil
}

// expandPath expands ~ and environment variables in paths
func expandPath(path string) (string, error) {
	if path == "" {
		return path, nil
	}

	// Expand environment variables
	path = os.ExpandEnv(path)

	// Expand home directory
	if strings.HasPrefix(path, "~/") {
		homeDir, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("cannot get user home directory: %w", err)
		}
		path = filepath.Join(homeDir, path[2:])
	}

	// Convert to absolute path
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("cannot convert to absolute path: %w", err)
	}

	return absPath, nil
}

// GetChunkedUploadThreshold returns the threshold for when to use chunked upload
func (c *Config) GetChunkedUploadThreshold() int64 {
	return c.Upload.ChunkedUpload.Threshold
}

// IsChunkedUploadEnabled returns whether chunked upload should be used for a file size
func (c *Config) IsChunkedUploadEnabled(fileSize int64) bool {
	return fileSize >= c.Upload.ChunkedUpload.Threshold
}

// GetConnectionTimeout returns connection timeout as duration
func (c *Config) GetConnectionTimeout() time.Duration {
	return time.Duration(c.Connection.ConnectionTimeout) * time.Second
}

// GetReconnectInterval returns reconnect interval as duration
func (c *Config) GetReconnectInterval() time.Duration {
	return time.Duration(c.Connection.ReconnectInterval) * time.Second
}

// GetHeartbeatInterval returns heartbeat interval as duration
func (c *Config) GetHeartbeatInterval() time.Duration {
	return time.Duration(c.Connection.HeartbeatInterval) * time.Second
}

// GetUploadTimeout returns upload timeout as duration
func (c *Config) GetUploadTimeout() time.Duration {
	return time.Duration(c.Upload.Timeout) * time.Second
}

// GetChunkTimeout returns chunk timeout as duration
func (c *Config) GetChunkTimeout() time.Duration {
	return time.Duration(c.Upload.ChunkedUpload.ChunkTimeout) * time.Second
}

// GetWorkerTimeout returns worker timeout as duration
func (c *Config) GetWorkerTimeout() time.Duration {
	return time.Duration(c.Upload.BatchUpload.WorkerTimeout) * time.Second
}

// GetMaxBatchWorkers returns the maximum number of batch upload workers
func (c *Config) GetMaxBatchWorkers() int {
	return c.Upload.BatchUpload.MaxWorkers
}

// IsBatchProgressEnabled returns whether batch progress reporting is enabled
func (c *Config) IsBatchProgressEnabled() bool {
	return c.Upload.BatchUpload.EnableProgress
}

// GetMaxBatchSize returns the maximum number of files per batch
func (c *Config) GetMaxBatchSize() int {
	return c.Upload.BatchUpload.MaxBatchSize
}

// String returns a string representation of the config (safe - no secrets)
func (c *Config) String() string {
	return fmt.Sprintf("Config{Server: %s, Client: %s, DataDir: %s, ChunkedUpload: enabled=%t, threshold=%d}",
		c.Server.URL, c.Client.ID, c.Client.DataDir,
		c.Upload.ChunkedUpload.EnableResume, c.Upload.ChunkedUpload.Threshold)
}
