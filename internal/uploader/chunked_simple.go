package uploader

import (
	"bytes"
	"crypto/md5"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/galiherlangga/cloud-file-transfer-client/internal/config"
	"github.com/galiherlangga/cloud-file-transfer-client/internal/logger"
)

// SimpleChunkedUploader handles chunked uploads for large files
type SimpleChunkedUploader struct {
	config     *config.Config
	logger     *logger.Logger
	httpClient *http.Client
	baseURL    string
	clientID   string
}

// ChunkUploadState tracks individual chunk progress
type ChunkUploadState struct {
	Index     int       `json:"index"`
	Size      int       `json:"size"`
	Offset    int64     `json:"offset"`
	Hash      string    `json:"hash"`
	Completed bool      `json:"completed"`
	Attempts  int       `json:"attempts"`
	LastError string    `json:"last_error,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// SimpleUploadSession tracks upload session state
type SimpleUploadSession struct {
	SessionID       string              `json:"session_id"`
	FileName        string              `json:"file_name"`
	FilePath        string              `json:"file_path"`
	FileSize        int64               `json:"file_size"`
	ChunkSize       int                 `json:"chunk_size"`
	TotalChunks     int                 `json:"total_chunks"`
	CompletedChunks int                 `json:"completed_chunks"`
	Chunks          []*ChunkUploadState `json:"chunks"`
	CreatedAt       time.Time           `json:"created_at"`
	UpdatedAt       time.Time           `json:"updated_at"`
}

// SimpleChunkedProgress represents upload progress
type SimpleChunkedProgress struct {
	FileName         string    `json:"file_name"`
	TotalBytes       int64     `json:"total_bytes"`
	UploadedBytes    int64     `json:"uploaded_bytes"`
	Percentage       float64   `json:"percentage"`
	CurrentChunk     int       `json:"current_chunk"`
	TotalChunks      int       `json:"total_chunks"`
	Speed            int64     `json:"speed"`
	ETA              int64     `json:"eta"`
	StartTime        time.Time `json:"start_time"`
	ConcurrentChunks int       `json:"concurrent_chunks"`
}

// SimpleProgressCallback is called during upload progress
type SimpleProgressCallback func(progress SimpleChunkedProgress)

// NewSimpleChunkedUploader creates a new simple chunked uploader
func NewSimpleChunkedUploader(cfg *config.Config, log *logger.Logger, baseURL, clientID string) *SimpleChunkedUploader {
	return &SimpleChunkedUploader{
		config:   cfg,
		logger:   log,
		baseURL:  baseURL,
		clientID: clientID,
		httpClient: &http.Client{
			Timeout: time.Duration(cfg.Upload.ChunkedUpload.ChunkTimeout) * time.Second,
		},
	}
}

// UploadFile uploads a file using chunked upload
func (cu *SimpleChunkedUploader) UploadFile(filePath string, progressCallback SimpleProgressCallback) (*ChunkedUploadResult, error) {
	startTime := time.Now()

	cu.logger.WithFields(logger.Fields{
		"file_path": filePath,
		"base_url":  cu.baseURL,
		"client_id": cu.clientID,
	}).Info("Starting chunked upload process")

	// Get file info
	fileInfo, err := os.Stat(filePath)
	if err != nil {
		cu.logger.WithFields(logger.Fields{
			"file_path": filePath,
			"error":     err.Error(),
		}).Error("Failed to stat file for chunked upload")
		return nil, fmt.Errorf("failed to stat file: %w", err)
	}

	fileName := filepath.Base(filePath)
	fileSize := fileInfo.Size()
	chunkSize := cu.config.Upload.ChunkedUpload.ChunkSize
	totalChunks := int((fileSize + chunkSize - 1) / chunkSize) // Ceiling division

	cu.logger.WithFields(logger.Fields{
		"file":         fileName,
		"size":         fileSize,
		"chunk_size":   chunkSize,
		"total_chunks": totalChunks,
		"base_url":     cu.baseURL,
	}).Info("📊 Chunked upload parameters calculated")

	// Check for existing session (resume capability)
	cu.logger.Debug("🔄 Loading or creating upload session")
	session, err := cu.loadOrCreateSession(filePath, fileName, fileSize, chunkSize, totalChunks)
	if err != nil {
		cu.logger.WithFields(logger.Fields{
			"error": err.Error(),
		}).Error("Failed to create upload session")
		return nil, fmt.Errorf("failed to create session: %w", err)
	}

	cu.logger.WithFields(logger.Fields{
		"session_id": session.SessionID,
		"file_name":  session.FileName,
		"file_size":  session.FileSize,
	}).Info("📝 Upload session prepared")

	// Initialize session on server
	cu.logger.Info("🌐 Initializing session on server")
	if err := cu.initializeServerSession(session); err != nil {
		cu.logger.WithFields(logger.Fields{
			"session_id": session.SessionID,
			"error":      err.Error(),
		}).Error("Failed to initialize server session")
		return nil, fmt.Errorf("failed to initialize server session: %w", err)
	}

	cu.logger.WithFields(logger.Fields{
		"session_id": session.SessionID,
	}).Info("Server session initialized successfully")

	// Upload chunks
	cu.logger.Info("Starting chunk uploads")
	result, err := cu.uploadChunks(session, progressCallback, startTime)
	if err != nil {
		cu.logger.WithFields(logger.Fields{
			"session_id": session.SessionID,
			"error":      err.Error(),
		}).Error("Chunk upload failed")
		return nil, err
	}

	cu.logger.WithFields(logger.Fields{
		"session_id":       session.SessionID,
		"chunks_completed": result.ChunksCompleted,
		"total_chunks":     session.TotalChunks,
	}).Info("All chunks uploaded successfully")

	// Finalize upload
	cu.logger.Info("Finalizing upload on server")
	if err := cu.finalizeUpload(session); err != nil {
		cu.logger.WithFields(logger.Fields{
			"session_id": session.SessionID,
			"error":      err.Error(),
		}).Error("Failed to finalize upload")
		return nil, fmt.Errorf("failed to finalize upload: %w", err)
	}

	cu.logger.WithFields(logger.Fields{
		"session_id": session.SessionID,
	}).Info("Upload finalized successfully")

	// Clean up session state
	cu.cleanupSession(session.SessionID)

	result.UploadTime = time.Since(startTime)
	cu.logger.WithFields(logger.Fields{
		"file":     fileName,
		"duration": result.UploadTime,
		"session":  session.SessionID,
	}).Info("Chunked upload completed successfully")

	return result, nil
}

// loadOrCreateSession loads existing session or creates new one
func (cu *SimpleChunkedUploader) loadOrCreateSession(filePath, fileName string, fileSize, chunkSize int64, totalChunks int) (*SimpleUploadSession, error) {
	sessionID := cu.generateSessionID(filePath, fileSize)
	stateFile := filepath.Join(cu.config.Upload.ChunkedUpload.StateDir, sessionID+".json")

	// Try to load existing session
	if _, err := os.Stat(stateFile); err == nil {
		session, err := cu.loadSession(stateFile)
		if err == nil && session.FilePath == filePath && session.FileSize == fileSize {
			cu.logger.WithFields(logger.Fields{
				"session":          sessionID,
				"file":             fileName,
				"completed_chunks": session.CompletedChunks,
				"total_chunks":     totalChunks,
			}).Info("Resuming existing upload session")
			return session, nil
		}
	}

	// Create new session
	session := &SimpleUploadSession{
		SessionID:       sessionID,
		FileName:        fileName,
		FilePath:        filePath,
		FileSize:        fileSize,
		ChunkSize:       int(chunkSize),
		TotalChunks:     totalChunks,
		CompletedChunks: 0,
		Chunks:          make([]*ChunkUploadState, totalChunks),
		CreatedAt:       time.Now(),
		UpdatedAt:       time.Now(),
	}

	// Initialize chunk states
	for i := 0; i < totalChunks; i++ {
		offset := int64(i) * chunkSize
		size := int(chunkSize)
		if i == totalChunks-1 {
			// Last chunk might be smaller
			size = int(fileSize - offset)
		}

		session.Chunks[i] = &ChunkUploadState{
			Index:     i,
			Size:      size,
			Offset:    offset,
			Completed: false,
			Attempts:  0,
			UpdatedAt: time.Now(),
		}
	}

	return session, nil
}

// loadSession loads session from state file
func (cu *SimpleChunkedUploader) loadSession(stateFile string) (*SimpleUploadSession, error) {
	data, err := os.ReadFile(stateFile)
	if err != nil {
		return nil, err
	}

	var session SimpleUploadSession
	if err := json.Unmarshal(data, &session); err != nil {
		return nil, err
	}

	return &session, nil
}

// saveSession saves session to state file
func (cu *SimpleChunkedUploader) saveSession(session *SimpleUploadSession) error {
	session.UpdatedAt = time.Now()
	stateFile := filepath.Join(cu.config.Upload.ChunkedUpload.StateDir, session.SessionID+".json")

	data, err := json.MarshalIndent(session, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(stateFile, data, 0644)
}

// generateSessionID generates a unique session ID
func (cu *SimpleChunkedUploader) generateSessionID(filePath string, fileSize int64) string {
	hash := md5.New()
	hash.Write([]byte(fmt.Sprintf("%s-%d-%s", filePath, fileSize, cu.clientID)))
	return fmt.Sprintf("%x", hash.Sum(nil))
}

// initializeServerSession initializes session on server
func (cu *SimpleChunkedUploader) initializeServerSession(session *SimpleUploadSession) error {
	initURL := fmt.Sprintf("%s/upload/init", cu.baseURL)

	cu.logger.WithFields(logger.Fields{
		"init_url":     initURL,
		"session_id":   session.SessionID,
		"file_name":    session.FileName,
		"file_size":    session.FileSize,
		"total_chunks": session.TotalChunks,
	}).Debug("🔗 Preparing server session initialization request")

	reqData := map[string]interface{}{
		"session_id":   session.SessionID,
		"client_id":    cu.clientID,
		"file_name":    session.FileName,
		"file_size":    session.FileSize,
		"chunk_size":   session.ChunkSize,
		"total_chunks": session.TotalChunks,
	}

	reqBody, err := json.Marshal(reqData)
	if err != nil {
		return fmt.Errorf("failed to marshal init request: %w", err)
	}

	req, err := http.NewRequest("POST", initURL, bytes.NewBuffer(reqBody))
	if err != nil {
		return fmt.Errorf("failed to create init request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Client-ID", cu.clientID)
	if cu.config.Server.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cu.config.Server.APIKey)
	}

	cu.logger.WithFields(logger.Fields{
		"url":        initURL,
		"session_id": session.SessionID,
	}).Debug("📡 Sending initialization request")

	resp, err := cu.httpClient.Do(req)
	if err != nil {
		cu.logger.WithFields(logger.Fields{
			"url":        initURL,
			"session_id": session.SessionID,
			"error":      err.Error(),
		}).Error("HTTP request failed for session initialization")
		return fmt.Errorf("failed to initialize session: %w", err)
	}
	defer resp.Body.Close()

	cu.logger.WithFields(logger.Fields{
		"status_code": resp.StatusCode,
		"session_id":  session.SessionID,
	}).Debug("📡 Received response from finalization")

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		cu.logger.WithFields(logger.Fields{
			"status_code":   resp.StatusCode,
			"response_body": string(body),
			"session_id":    session.SessionID,
		}).Error("Server rejected session initialization")
		return fmt.Errorf("session initialization failed with status %d: %s", resp.StatusCode, string(body))
	}

	cu.logger.WithFields(logger.Fields{
		"session_id": session.SessionID,
	}).Debug("Session initialized successfully")

	return nil
}

// uploadChunks uploads all chunks with concurrency control
func (cu *SimpleChunkedUploader) uploadChunks(session *SimpleUploadSession, progressCallback SimpleProgressCallback, startTime time.Time) (*ChunkedUploadResult, error) {
	maxConcurrent := cu.config.Upload.ChunkedUpload.MaxConcurrentChunks
	if maxConcurrent <= 0 {
		maxConcurrent = 3
	}

	// Create semaphore for concurrency control
	semaphore := make(chan struct{}, maxConcurrent)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var uploadErrors []string

	// Progress tracking
	var lastProgressTime time.Time
	var lastUploadedBytes int64

	// Open file once for all chunks
	file, err := os.Open(session.FilePath)
	if err != nil {
		return nil, fmt.Errorf("failed to open file: %w", err)
	}
	defer file.Close()

	// Upload incomplete chunks
	for _, chunk := range session.Chunks {
		if chunk.Completed {
			continue
		}

		wg.Add(1)
		go func(chunkState *ChunkUploadState) {
			defer wg.Done()

			// Acquire semaphore
			semaphore <- struct{}{}
			defer func() { <-semaphore }()

			// Upload chunk with retries
			err := cu.uploadChunkWithRetry(session, chunkState, file)

			mu.Lock()
			if err != nil {
				chunkState.LastError = err.Error()
				uploadErrors = append(uploadErrors, fmt.Sprintf("chunk %d: %v", chunkState.Index, err))
				cu.logger.WithFields(logger.Fields{
					"session": session.SessionID,
					"chunk":   chunkState.Index,
					"error":   err.Error(),
				}).Error("Chunk upload failed")
			} else {
				chunkState.Completed = true
				chunkState.LastError = ""
				session.CompletedChunks++
			}
			chunkState.UpdatedAt = time.Now()

			// Report progress
			if progressCallback != nil {
				now := time.Now()
				if now.Sub(lastProgressTime) >= time.Second || session.CompletedChunks == session.TotalChunks {
					uploadedBytes := int64(session.CompletedChunks) * int64(session.ChunkSize)

					// Calculate speed
					var speed int64
					if !lastProgressTime.IsZero() {
						duration := now.Sub(lastProgressTime)
						if duration > 0 {
							bytesInPeriod := uploadedBytes - lastUploadedBytes
							speed = int64(float64(bytesInPeriod) / duration.Seconds())
						}
					}

					// Calculate ETA
					var eta int64
					if speed > 0 {
						remaining := session.FileSize - uploadedBytes
						eta = remaining / speed
					}

					progress := SimpleChunkedProgress{
						FileName:         session.FileName,
						TotalBytes:       session.FileSize,
						UploadedBytes:    uploadedBytes,
						Percentage:       float64(uploadedBytes) / float64(session.FileSize) * 100,
						CurrentChunk:     session.CompletedChunks,
						TotalChunks:      session.TotalChunks,
						Speed:            speed,
						ETA:              eta,
						StartTime:        startTime,
						ConcurrentChunks: maxConcurrent,
					}

					progressCallback(progress)
					lastProgressTime = now
					lastUploadedBytes = uploadedBytes
				}
			}
			mu.Unlock()

			// Save session state periodically
			if chunkState.Index%10 == 0 || chunkState.Completed {
				cu.saveSession(session)
			}
		}(chunk)
	}

	// Wait for all chunks to complete
	wg.Wait()

	// Final session save
	cu.saveSession(session)

	// Check for errors
	if len(uploadErrors) > 0 {
		return &ChunkedUploadResult{
			Success:         false,
			SessionID:       session.SessionID,
			Error:           fmt.Sprintf("failed to upload %d chunks: %v", len(uploadErrors), uploadErrors),
			ChunksCompleted: session.CompletedChunks,
			ChunksFailed:    len(uploadErrors),
		}, fmt.Errorf("chunk upload errors occurred")
	}

	return &ChunkedUploadResult{
		Success:          true,
		SessionID:        session.SessionID,
		FileInfo:         FileInfo{Path: session.FilePath, Name: session.FileName, Size: session.FileSize},
		TotalBytesUpload: session.FileSize,
		ChunksCompleted:  session.CompletedChunks,
		ChunksFailed:     0,
	}, nil
}

// uploadChunkWithRetry uploads a single chunk with retry logic
func (cu *SimpleChunkedUploader) uploadChunkWithRetry(session *SimpleUploadSession, chunk *ChunkUploadState, file *os.File) error {
	maxRetries := cu.config.Upload.MaxRetries
	if maxRetries <= 0 {
		maxRetries = 3
	}

	var lastErr error
	for attempt := 0; attempt <= maxRetries; attempt++ {
		chunk.Attempts = attempt + 1

		if attempt > 0 {
			// Wait before retry with exponential backoff
			waitTime := time.Duration(attempt*2) * time.Second
			time.Sleep(waitTime)

			cu.logger.WithFields(logger.Fields{
				"session": session.SessionID,
				"chunk":   chunk.Index,
				"attempt": attempt + 1,
			}).Debug("Retrying chunk upload")
		}

		err := cu.uploadSingleChunk(session, chunk, file)
		if err == nil {
			return nil
		}

		lastErr = err
	}

	return fmt.Errorf("chunk failed after %d attempts: %w", maxRetries+1, lastErr)
}

// uploadSingleChunk uploads a single chunk
func (cu *SimpleChunkedUploader) uploadSingleChunk(session *SimpleUploadSession, chunk *ChunkUploadState, file *os.File) error {
	cu.logger.WithFields(logger.Fields{
		"session_id":   session.SessionID,
		"chunk_index":  chunk.Index,
		"chunk_size":   chunk.Size,
		"chunk_offset": chunk.Offset,
		"attempt":      chunk.Attempts,
	}).Debug("Starting chunk upload")

	// Read chunk data
	chunkData := make([]byte, chunk.Size)
	_, err := file.ReadAt(chunkData, chunk.Offset)
	if err != nil {
		cu.logger.WithFields(logger.Fields{
			"session_id":   session.SessionID,
			"chunk_index":  chunk.Index,
			"chunk_offset": chunk.Offset,
			"error":        err.Error(),
		}).Error("Failed to read chunk data from file")
		return fmt.Errorf("failed to read chunk data: %w", err)
	}

	// Calculate chunk hash
	hash := md5.New()
	hash.Write(chunkData)
	chunk.Hash = fmt.Sprintf("%x", hash.Sum(nil))

	// Create multipart form
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)

	// Add form fields
	writer.WriteField("session_id", session.SessionID)
	writer.WriteField("client_id", cu.clientID)
	writer.WriteField("chunk_number", strconv.Itoa(chunk.Index+1))
	writer.WriteField("chunk_size", strconv.Itoa(chunk.Size))
	writer.WriteField("chunk_hash", chunk.Hash)
	writer.WriteField("total_chunks", strconv.Itoa(session.TotalChunks))

	// Add chunk data
	part, err := writer.CreateFormFile("chunk", fmt.Sprintf("chunk-%d", chunk.Index))
	if err != nil {
		return fmt.Errorf("failed to create form file: %w", err)
	}

	if _, err := part.Write(chunkData); err != nil {
		return fmt.Errorf("failed to write chunk data: %w", err)
	}

	writer.Close()

	// Create request
	uploadURL := fmt.Sprintf("%s/upload/chunk", cu.baseURL)
	req, err := http.NewRequest("POST", uploadURL, &body)
	if err != nil {
		return fmt.Errorf("failed to create chunk request: %w", err)
	}

	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("X-Client-ID", cu.clientID)
	if cu.config.Server.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cu.config.Server.APIKey)
	}

	cu.logger.WithFields(logger.Fields{
		"upload_url":   uploadURL,
		"session_id":   session.SessionID,
		"chunk_index":  chunk.Index,
		"chunk_size":   chunk.Size,
		"chunk_hash":   chunk.Hash,
		"content_type": writer.FormDataContentType(),
		"body_size":    body.Len(),
	}).Debug("📡 Sending chunk upload request")

	// Upload chunk
	resp, err := cu.httpClient.Do(req)
	if err != nil {
		cu.logger.WithFields(logger.Fields{
			"upload_url":  uploadURL,
			"session_id":  session.SessionID,
			"chunk_index": chunk.Index,
			"error":       err.Error(),
		}).Error("HTTP request failed for chunk upload")
		return fmt.Errorf("failed to upload chunk: %w", err)
	}
	defer resp.Body.Close()

	cu.logger.WithFields(logger.Fields{
		"status_code": resp.StatusCode,
		"session_id":  session.SessionID,
		"chunk_index": chunk.Index,
	}).Debug("📡 Received response from chunk upload")

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		cu.logger.WithFields(logger.Fields{
			"status_code":   resp.StatusCode,
			"response_body": string(body),
			"session_id":    session.SessionID,
			"chunk_index":   chunk.Index,
		}).Error("Server rejected chunk upload")
		return fmt.Errorf("chunk upload failed with status %d: %s", resp.StatusCode, string(body))
	}

	cu.logger.WithFields(logger.Fields{
		"session_id":  session.SessionID,
		"chunk_index": chunk.Index,
		"chunk_size":  chunk.Size,
	}).Debug("Chunk uploaded successfully")

	return nil
}

// finalizeUpload finalizes the chunked upload
func (cu *SimpleChunkedUploader) finalizeUpload(session *SimpleUploadSession) error {
	finalizeURL := fmt.Sprintf("%s/upload/finalize", cu.baseURL)

	cu.logger.WithFields(logger.Fields{
		"finalize_url": finalizeURL,
		"session_id":   session.SessionID,
		"file_size":    session.FileSize,
		"total_chunks": session.TotalChunks,
	}).Debug("Preparing upload finalization request")

	reqData := map[string]interface{}{
		"session_id":   session.SessionID,
		"client_id":    cu.clientID,
		"total_chunks": session.TotalChunks,
		"file_size":    session.FileSize,
		"file_name":    session.FileName,
	}

	reqBody, err := json.Marshal(reqData)
	if err != nil {
		return fmt.Errorf("failed to marshal finalize request: %w", err)
	}

	req, err := http.NewRequest("POST", finalizeURL, bytes.NewBuffer(reqBody))
	if err != nil {
		return fmt.Errorf("failed to create finalize request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Client-ID", cu.clientID)
	if cu.config.Server.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cu.config.Server.APIKey)
	}

	cu.logger.WithFields(logger.Fields{
		"url":        finalizeURL,
		"session_id": session.SessionID,
		"headers":    req.Header,
	}).Debug("📡 Sending finalization request")

	resp, err := cu.httpClient.Do(req)
	if err != nil {
		cu.logger.WithFields(logger.Fields{
			"url":        finalizeURL,
			"session_id": session.SessionID,
			"error":      err.Error(),
		}).Error("HTTP request failed for finalization")
		return fmt.Errorf("failed to finalize upload: %w", err)
	}
	defer resp.Body.Close()

	cu.logger.WithFields(logger.Fields{
		"status_code": resp.StatusCode,
		"session_id":  session.SessionID,
	}).Debug("📡 Received response from session initialization")

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		cu.logger.WithFields(logger.Fields{
			"status_code":   resp.StatusCode,
			"response_body": string(body),
			"session_id":    session.SessionID,
		}).Error("Server rejected finalization")
		return fmt.Errorf("finalization failed with status %d: %s", resp.StatusCode, string(body))
	}

	return nil
}

// cleanupSession removes session state file
func (cu *SimpleChunkedUploader) cleanupSession(sessionID string) {
	stateFile := filepath.Join(cu.config.Upload.ChunkedUpload.StateDir, sessionID+".json")
	os.Remove(stateFile) // Ignore errors
}

// Close cleans up the uploader
func (cu *SimpleChunkedUploader) Close() error {
	cu.httpClient.CloseIdleConnections()
	return nil
}
