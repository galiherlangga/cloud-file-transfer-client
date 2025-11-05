package uploader

import (
	"fmt"
	"time"
)

// UploadSession represents an active chunked upload session
type UploadSession struct {
	SessionID    string    `json:"session_id"`
	FileName     string    `json:"file_name"`
	FilePath     string    `json:"file_path"`
	FileSize     int64     `json:"file_size"`
	FileChecksum string    `json:"file_checksum"`
	ChunkSize    int       `json:"chunk_size"`
	TotalChunks  int       `json:"total_chunks"`
	ClientID     string    `json:"client_id"`
	CreatedAt    time.Time `json:"created_at"`
	ExpiresAt    time.Time `json:"expires_at"`
	Status       string    `json:"status"` // "initializing", "uploading", "completed", "failed", "expired"
}

// ChunkInfo represents information about an individual chunk
type ChunkInfo struct {
	SessionID   string `json:"session_id"`
	ChunkIndex  int    `json:"chunk_index"`
	ChunkSize   int    `json:"chunk_size"`
	Checksum    string `json:"checksum"`
	ChunkHash   string `json:"chunk_hash"`
	StartOffset int64  `json:"start_offset"`
	EndOffset   int64  `json:"end_offset"`
	Status      string `json:"status"` // "pending", "uploading", "completed", "failed"
	Attempts    int    `json:"attempts"`
	LastError   string `json:"last_error,omitempty"`
}

// ChunkJob represents a chunk upload job for the worker pool
type ChunkJob struct {
	SessionID   string `json:"session_id"`
	ChunkIndex  int    `json:"chunk_index"`
	StartOffset int64  `json:"start_offset"`
	EndOffset   int64  `json:"end_offset"`
	ChunkSize   int    `json:"chunk_size"`
	MaxRetries  int    `json:"max_retries"`
	Attempt     int    `json:"attempt"`
}

// ChunkResult represents the result of a chunk upload operation
type ChunkResult struct {
	SessionID    string        `json:"session_id"`
	ChunkIndex   int           `json:"chunk_index"`
	ChunkSize    int           `json:"chunk_size"`
	Success      bool          `json:"success"`
	Duration     time.Duration `json:"duration"`
	BytesWritten int64         `json:"bytes_written"`
	Checksum     string        `json:"checksum"`
	ChunkHash    string        `json:"chunk_hash"`
	Error        string        `json:"error,omitempty"`
	StatusCode   int           `json:"status_code,omitempty"`
	Attempt      int           `json:"attempt"`
}

// ChunkedUploadProgress tracks chunked upload progress
type ChunkedUploadProgress struct {
	SessionID         string             `json:"session_id"`
	FileName          string             `json:"file_name"`
	TotalChunks       int                `json:"total_chunks"`
	CompletedChunks   int                `json:"completed_chunks"`
	FailedChunks      []int              `json:"failed_chunks"`
	ActiveChunks      map[int]bool       `json:"active_chunks"`
	BytesUploaded     int64              `json:"bytes_uploaded"`
	TotalBytes        int64              `json:"total_bytes"`
	Percentage        float64            `json:"percentage"`
	Speed             int64              `json:"speed"` // bytes per second
	ETA               int64              `json:"eta"`   // estimated time remaining in seconds
	ConcurrentUploads int                `json:"concurrent_uploads"`
	StartTime         time.Time          `json:"start_time"`
	LastUpdateTime    time.Time          `json:"last_update_time"`
	ChunkProgress     map[int]*ChunkInfo `json:"chunk_progress"`
}

// ChunkedUploadResult contains the result of a chunked upload operation
type ChunkedUploadResult struct {
	Success          bool                   `json:"success"`
	SessionID        string                 `json:"session_id"`
	FileInfo         FileInfo               `json:"file_info"`
	UploadTime       time.Duration          `json:"upload_time"`
	TotalBytesUpload int64                  `json:"total_bytes_uploaded"`
	ChunksCompleted  int                    `json:"chunks_completed"`
	ChunksFailed     int                    `json:"chunks_failed"`
	ServerResponse   string                 `json:"server_response"`
	Error            string                 `json:"error,omitempty"`
	ChunkResults     map[int]*ChunkResult   `json:"chunk_results"`
	Progress         *ChunkedUploadProgress `json:"progress"`
}

// ChunkedProgressCallback is a function called during chunked upload progress
type ChunkedProgressCallback func(progress ChunkedUploadProgress)

// UploadStatus represents the current status of an upload session
type UploadStatus struct {
	SessionID       string      `json:"session_id"`
	FileName        string      `json:"file_name"`
	FileSize        int64       `json:"file_size"`
	TotalChunks     int         `json:"total_chunks"`
	CompletedChunks []int       `json:"completed_chunks"`
	FailedChunks    []int       `json:"failed_chunks"`
	MissingChunks   []int       `json:"missing_chunks"`
	Status          string      `json:"status"`
	Completed       bool        `json:"completed"`
	CreatedAt       time.Time   `json:"created_at"`
	LastActivity    time.Time   `json:"last_activity"`
	ExpiresAt       time.Time   `json:"expires_at"`
	ChunkDetails    []ChunkInfo `json:"chunk_details"`
}

// UploadSessionState represents the local state of an upload session for persistence
type UploadSessionState struct {
	Session     *UploadSession         `json:"session"`
	ChunkStates map[int]*ChunkInfo     `json:"chunk_states"`
	Progress    *ChunkedUploadProgress `json:"progress"`
	LastSaved   time.Time              `json:"last_saved"`
	Version     int                    `json:"version"`
	Checksum    string                 `json:"checksum"` // State file integrity check
}

// API Request/Response Types

// UploadSessionRequest initializes a new upload session
type UploadSessionRequest struct {
	ClientID     string                 `json:"client_id"`
	FileName     string                 `json:"file_name"`
	FilePath     string                 `json:"file_path"`
	FileSize     int64                  `json:"file_size"`
	FileChecksum string                 `json:"file_checksum"`
	ChunkSize    int                    `json:"chunk_size"`
	TotalChunks  int                    `json:"total_chunks"`
	Metadata     map[string]interface{} `json:"metadata,omitempty"`
}

// UploadSessionResponse contains session details from server
type UploadSessionResponse struct {
	SessionID   string    `json:"session_id"`
	ChunkSize   int       `json:"chunk_size"`
	TotalChunks int       `json:"total_chunks"`
	ExpiresAt   time.Time `json:"expires_at"`
	UploadURL   string    `json:"upload_url"`
	Status      string    `json:"status"`
	Message     string    `json:"message,omitempty"`
}

// UploadCompletionResponse represents the completion response
type UploadCompletionResponse struct {
	SessionID    string `json:"session_id"`
	Success      bool   `json:"success"`
	FileChecksum string `json:"file_checksum"`
	FileSize     int64  `json:"file_size"`
	FileURL      string `json:"file_url,omitempty"`
	Message      string `json:"message,omitempty"`
	Error        string `json:"error,omitempty"`
}

// InitSessionRequest initializes a new upload session (legacy alias)
type InitSessionRequest struct {
	ClientID     string                 `json:"client_id"`
	FileName     string                 `json:"file_name"`
	FileSize     int64                  `json:"file_size"`
	FileChecksum string                 `json:"file_checksum"`
	ChunkSize    int                    `json:"chunk_size"`
	Metadata     map[string]interface{} `json:"metadata,omitempty"`
}

// InitSessionResponse contains session details from server (legacy alias)
type InitSessionResponse struct {
	SessionID   string    `json:"session_id"`
	ChunkSize   int       `json:"chunk_size"`
	TotalChunks int       `json:"total_chunks"`
	ExpiresAt   time.Time `json:"expires_at"`
	UploadURL   string    `json:"upload_url"`
	Status      string    `json:"status"`
	Message     string    `json:"message,omitempty"`
}

// ChunkUploadRequest represents a chunk upload request
type ChunkUploadRequest struct {
	SessionID   string `json:"session_id"`
	ChunkIndex  int    `json:"chunk_index"`
	ChunkSize   int    `json:"chunk_size"`
	Checksum    string `json:"checksum"`
	ChunkHash   string `json:"chunk_hash"`
	StartOffset int64  `json:"start_offset"`
	EndOffset   int64  `json:"end_offset"`
	IsLastChunk bool   `json:"is_last_chunk"`
}

// ChunkUploadResponse represents a chunk upload response
type ChunkUploadResponse struct {
	SessionID  string `json:"session_id"`
	ChunkIndex int    `json:"chunk_index"`
	Success    bool   `json:"success"`
	ChunkHash  string `json:"chunk_hash"`
	Message    string `json:"message,omitempty"`
	Error      string `json:"error,omitempty"`
}

// FinalizeUploadRequest finalizes a chunked upload
type FinalizeUploadRequest struct {
	SessionID    string `json:"session_id"`
	FileChecksum string `json:"file_checksum"`
	TotalChunks  int    `json:"total_chunks"`
}

// FinalizeUploadResponse represents the finalization response
type FinalizeUploadResponse struct {
	SessionID     string `json:"session_id"`
	Success       bool   `json:"success"`
	FileChecksum  string `json:"file_checksum"`
	FileSize      int64  `json:"file_size"`
	ServerFileURL string `json:"server_file_url,omitempty"`
	Message       string `json:"message,omitempty"`
	Error         string `json:"error,omitempty"`
}

// UploadStatusRequest queries upload status
type UploadStatusRequest struct {
	SessionID string `json:"session_id"`
	ClientID  string `json:"client_id"`
}

// ResumeUploadRequest resumes an interrupted upload
type ResumeUploadRequest struct {
	SessionID string `json:"session_id"`
	ClientID  string `json:"client_id"`
}

// ChunkedUploadError represents errors specific to chunked uploads
type ChunkedUploadError struct {
	Type       string `json:"type"`    // "session", "chunk", "network", "server", "validation"
	Code       string `json:"code"`    // Specific error code
	Message    string `json:"message"` // Human readable message
	SessionID  string `json:"session_id,omitempty"`
	ChunkIndex *int   `json:"chunk_index,omitempty"`
	Retryable  bool   `json:"retryable"` // Whether the operation can be retried
	Temporary  bool   `json:"temporary"` // Whether the error is temporary
}

// Error implements the error interface
func (e *ChunkedUploadError) Error() string {
	if e.ChunkIndex != nil {
		return fmt.Sprintf("chunked upload error [%s:%s] chunk %d: %s", e.Type, e.Code, *e.ChunkIndex, e.Message)
	}
	return fmt.Sprintf("chunked upload error [%s:%s]: %s", e.Type, e.Code, e.Message)
}

// Constants for upload states and error types
const (
	// Session Status
	SessionStatusInitializing = "initializing"
	SessionStatusUploading    = "uploading"
	SessionStatusCompleted    = "completed"
	SessionStatusFailed       = "failed"
	SessionStatusExpired      = "expired"
	SessionStatusPaused       = "paused"

	// Chunk Status
	ChunkStatusPending   = "pending"
	ChunkStatusUploading = "uploading"
	ChunkStatusCompleted = "completed"
	ChunkStatusFailed    = "failed"

	// Error Types
	ErrorTypeSession    = "session"
	ErrorTypeChunk      = "chunk"
	ErrorTypeNetwork    = "network"
	ErrorTypeServer     = "server"
	ErrorTypeValidation = "validation"
	ErrorTypeTimeout    = "timeout"
	ErrorTypeAuth       = "auth"

	// Error Codes
	ErrorCodeSessionNotFound    = "session_not_found"
	ErrorCodeSessionExpired     = "session_expired"
	ErrorCodeChunkNotFound      = "chunk_not_found"
	ErrorCodeChunkAlreadyExists = "chunk_already_exists"
	ErrorCodeInvalidChunkSize   = "invalid_chunk_size"
	ErrorCodeInvalidChunkIndex  = "invalid_chunk_index"
	ErrorCodeChecksumMismatch   = "checksum_mismatch"
	ErrorCodeNetworkTimeout     = "network_timeout"
	ErrorCodeConnectionFailed   = "connection_failed"
	ErrorCodeServerError        = "server_error"
	ErrorCodeUnauthorized       = "unauthorized"
	ErrorCodeInvalidRequest     = "invalid_request"
)
