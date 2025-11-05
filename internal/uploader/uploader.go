package uploader

import (
	"bytes"
	"crypto/md5"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/galiherlangga/cloud-file-transfer-client/internal/config"
	"github.com/galiherlangga/cloud-file-transfer-client/internal/logger"
)

type Uploader struct {
	config          *config.Config
	logger          *logger.Logger
	httpClient      *http.Client
	chunkedUploader *SimpleChunkedUploader
}

type UploadProgress struct {
	FileName      string    `json:"file_name"`
	TotalBytes    int64     `json:"total_bytes"`
	UploadedBytes int64     `json:"uploaded_bytes"`
	Percentage    float64   `json:"percentage"`
	Speed         int64     `json:"speed"` // bytes per second
	ETA           int64     `json:"eta"`   // estimated time remaining in seconds
	StartTime     time.Time `json:"start_time"`
}

type ProgressCallback func(progress UploadProgress)

type FileInfo struct {
	Path     string    `json:"path"`
	Name     string    `json:"name"`
	Size     int64     `json:"size"`
	ModTime  time.Time `json:"mod_time"`
	Checksum string    `json:"checksum"`
}

type UploadResult struct {
	Success        bool          `json:"success"`
	FileInfo       FileInfo      `json:"file_info"`
	UploadTime     time.Duration `json:"upload_time"`
	BytesUploaded  int64         `json:"bytes_uploaded"`
	ServerFileID   string        `json:"server_file_id"`
	ServerResponse string        `json:"server_response"`
	UploadSpeed    float64       `json:"upload_speed"`
	Error          string        `json:"error,omitempty"`
}

func NewUploader(cfg *config.Config, log *logger.Logger) *Uploader {
	client := &http.Client{
		Timeout: time.Duration(cfg.Upload.Timeout) * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:       10,
			MaxConnsPerHost:    5,
			IdleConnTimeout:    30 * time.Second,
			DisableKeepAlives:  false,
			DisableCompression: false,
		},
	}

	uploader := &Uploader{
		config:     cfg,
		logger:     log,
		httpClient: client,
	}

	if cfg.Upload.ChunkedUpload.Threshold > 0 {
		chunkedUploader := NewSimpleChunkedUploader(cfg, log, cfg.Server.APIURL, cfg.Client.ID)
		uploader.chunkedUploader = chunkedUploader
		log.Info("Simple chunked uploader initialized successfully")
	}

	return uploader
}

func (u *Uploader) UploadFile(filePath string) error {
	result, err := u.UploadFileWithProgress(filePath, nil)
	if err != nil {
		return err
	}

	if !result.Success {
		return fmt.Errorf("upload failed: %s", result.Error)
	}

	return nil
}

func (u *Uploader) UploadFileWithProgress(filePath string, progressCallback ProgressCallback) (*UploadResult, error) {
	startTime := time.Now()

	fileInfo, err := u.getFileInfo(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to get file info: %w", err)
	}

	u.logger.LogUploadStart(fileInfo.Name, fileInfo.Size)

	// Validate file size
	if fileInfo.Size > u.config.Upload.MaxFileSize {
		return &UploadResult{
			Success:  false,
			FileInfo: fileInfo,
			Error:    fmt.Sprintf("file size %d exceeds maximum allowed size %d", fileInfo.Size, u.config.Upload.MaxFileSize),
		}, fmt.Errorf("file too large")
	}

	// Check if we should use chunked upload
	u.logger.WithFields(logger.Fields{
		"filename":             fileInfo.Name,
		"file_size":            fileInfo.Size,
		"chunked_threshold":    u.config.Upload.ChunkedUpload.Threshold,
		"chunked_uploader_nil": u.chunkedUploader == nil,
		"should_use_chunked":   u.shouldUseChunkedUpload(fileInfo.Size),
	}).Debug("Chunked upload decision")

	if u.shouldUseChunkedUpload(fileInfo.Size) {
		u.logger.WithFields(logger.Fields{
			"filename":  fileInfo.Name,
			"file_size": fileInfo.Size,
			"threshold": u.config.Upload.ChunkedUpload.Threshold,
		}).Info("Using chunked upload for large file")

		return u.uploadFileChunked(fileInfo, progressCallback)
	}

	u.logger.WithFields(logger.Fields{
		"filename":  fileInfo.Name,
		"file_size": fileInfo.Size,
		"threshold": u.config.Upload.ChunkedUpload.Threshold,
	}).Debug("Using regular upload for file")

	// Perform upload with retries
	var lastErr error
	for attempt := 0; attempt <= u.config.Upload.MaxRetries; attempt++ {
		if attempt > 0 {
			u.logger.WithFields(logger.Fields{
				"attempt":  attempt + 1,
				"filename": fileInfo.Name,
			}).Info("Retrying upload")

			// Wait before retry (fixed 5 second delay)
			time.Sleep(5 * time.Second)
		}

		result, err := u.performUpload(fileInfo, progressCallback)
		if err == nil {
			result.UploadTime = time.Since(startTime)
			u.logger.LogUploadComplete(fileInfo.Name, fileInfo.Size, result.UploadTime)
			return result, nil
		}

		lastErr = err
		u.logger.LogUploadError(fileInfo.Name, err, attempt+1)
	}

	// Return final error
	return &UploadResult{
		Success:      false,
		FileInfo:     fileInfo,
		UploadTime:   time.Since(startTime),
		ServerFileID: "",
		Error:        lastErr.Error(),
	}, lastErr
}

// shouldUseChunkedUpload determines if chunked upload should be used
func (u *Uploader) shouldUseChunkedUpload(fileSize int64) bool {
	if u.chunkedUploader == nil {
		return false
	}

	threshold := u.config.Upload.ChunkedUpload.Threshold
	if threshold <= 0 {
		threshold = 52428800 // Default 50MB if not configured
	}

	u.logger.WithFields(logger.Fields{
		"file_size":          fileSize,
		"threshold":          threshold,
		"should_use_chunked": fileSize >= threshold,
	}).Debug("Chunked upload threshold check")

	return fileSize >= threshold
}

func (u *Uploader) uploadFileChunked(fileInfo FileInfo, progressCallback ProgressCallback) (*UploadResult, error) {
	if u.chunkedUploader == nil {
		return nil, fmt.Errorf("chunked uploader not initialized")
	}

	startTime := time.Now()

	// Convert progress callback
	var chunkedCallback SimpleProgressCallback
	if progressCallback != nil {
		chunkedCallback = func(progress SimpleChunkedProgress) {
			regularProgress := UploadProgress{
				FileName:      progress.FileName,
				TotalBytes:    progress.TotalBytes,
				UploadedBytes: progress.UploadedBytes,
				Percentage:    progress.Percentage,
				Speed:         progress.Speed,
				ETA:           progress.ETA,
				StartTime:     progress.StartTime,
			}
			progressCallback(regularProgress)
		}
	}

	// Upload using simple chunked uploader
	chunkedResult, err := u.chunkedUploader.UploadFile(fileInfo.Path, chunkedCallback)
	if err != nil {
		return &UploadResult{
			Success:      false,
			FileInfo:     fileInfo,
			UploadTime:   time.Since(startTime),
			ServerFileID: "",
			Error:        err.Error(),
		}, err
	}

	// Convert chunked result to regular result
	result := &UploadResult{
		Success:        chunkedResult.Success,
		FileInfo:       chunkedResult.FileInfo,
		UploadTime:     chunkedResult.UploadTime,
		ServerFileID:   chunkedResult.SessionID, // Use session ID as file ID
		ServerResponse: chunkedResult.ServerResponse,
		BytesUploaded:  chunkedResult.TotalBytesUpload,
		UploadSpeed:    float64(chunkedResult.TotalBytesUpload) / chunkedResult.UploadTime.Seconds(),
		Error:          chunkedResult.Error,
	}

	if result.Success {
		u.logger.LogUploadComplete(fileInfo.Name, fileInfo.Size, time.Since(startTime))
	} else {
		u.logger.LogUploadError(fileInfo.Name, err, 0)
	}

	return result, nil
}

// performUpload performs the actual HTTP upload
func (u *Uploader) performUpload(fileInfo FileInfo, progressCallback ProgressCallback) (*UploadResult, error) {
	// Open file
	file, err := os.Open(fileInfo.Path)
	if err != nil {
		return nil, fmt.Errorf("failed to open file: %w", err)
	}
	defer file.Close()

	// Create multipart writer
	var requestBody bytes.Buffer
	writer := multipart.NewWriter(&requestBody)

	// Create form file
	part, err := writer.CreateFormFile("file", fileInfo.Name)
	if err != nil {
		return nil, fmt.Errorf("failed to create form file: %w", err)
	}

	// Create progress reader if callback provided
	var reader io.Reader = file
	if progressCallback != nil {
		reader = &progressReader{
			reader:   file,
			total:    fileInfo.Size,
			callback: progressCallback,
			fileInfo: fileInfo,
		}
	}

	// Copy file content to multipart writer
	_, err = io.Copy(part, reader)
	if err != nil {
		return nil, fmt.Errorf("failed to copy file content: %w", err)
	}

	// Add metadata fields
	if err := writer.WriteField("client_id", u.config.Client.ID); err != nil {
		return nil, fmt.Errorf("failed to write client_id field: %w", err)
	}

	if err := writer.WriteField("file_size", fmt.Sprintf("%d", fileInfo.Size)); err != nil {
		return nil, fmt.Errorf("failed to write file_size field: %w", err)
	}

	if err := writer.WriteField("checksum", fileInfo.Checksum); err != nil {
		return nil, fmt.Errorf("failed to write checksum field: %w", err)
	}

	// Close multipart writer
	err = writer.Close()
	if err != nil {
		return nil, fmt.Errorf("failed to close multipart writer: %w", err)
	}

	// Create upload URL
	uploadURL := fmt.Sprintf("%s/upload?client_id=%s", u.config.Server.APIURL, u.config.Client.ID)

	req, err := http.NewRequest("POST", uploadURL, &requestBody)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("User-Agent", "File-Transfer-Client/1.0.0")

	// Add authentication
	if u.config.Server.APIKey != "" {
		req.Header.Set("X-API-Key", u.config.Server.APIKey)
		req.Header.Set("Authorization", "Bearer "+u.config.Server.APIKey)
	}

	// Set custom headers
	req.Header.Set("X-Client-ID", u.config.Client.ID)
	req.Header.Set("X-File-Name", fileInfo.Name)
	req.Header.Set("X-File-Size", fmt.Sprintf("%d", fileInfo.Size))
	req.Header.Set("X-File-Checksum", fileInfo.Checksum)

	// Perform request
	u.logger.WithFields(logger.Fields{
		"url":      uploadURL,
		"filename": fileInfo.Name,
		"size":     fileInfo.Size,
	}).Debug("Starting HTTP upload")

	resp, err := u.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to perform upload request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}

	// Check response status
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &UploadResult{
			Success:        false,
			FileInfo:       fileInfo,
			BytesUploaded:  int64(requestBody.Len()),
			ServerResponse: string(respBody),
			Error:          fmt.Sprintf("HTTP %d: %s", resp.StatusCode, resp.Status),
		}, fmt.Errorf("upload failed with status %d: %s", resp.StatusCode, string(respBody))
	}

	return &UploadResult{
		Success:        true,
		FileInfo:       fileInfo,
		BytesUploaded:  int64(requestBody.Len()),
		ServerResponse: string(respBody),
	}, nil
}

// getFileInfo gathers information about a file
func (u *Uploader) getFileInfo(filePath string) (FileInfo, error) {
	stat, err := os.Stat(filePath)
	if err != nil {
		return FileInfo{}, fmt.Errorf("failed to stat file: %w", err)
	}

	if stat.IsDir() {
		return FileInfo{}, fmt.Errorf("path is a directory, not a file")
	}

	// Calculate checksum
	checksum, err := u.calculateChecksum(filePath)
	if err != nil {
		u.logger.WithFields(logger.Fields{
			"filename": filepath.Base(filePath),
		}).Warn("Failed to calculate checksum, using empty string")
		checksum = ""
	}

	return FileInfo{
		Path:     filePath,
		Name:     filepath.Base(filePath),
		Size:     stat.Size(),
		ModTime:  stat.ModTime(),
		Checksum: checksum,
	}, nil
}

// calculateChecksum calculates MD5 checksum of a file
func (u *Uploader) calculateChecksum(filePath string) (string, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer file.Close()

	hash := md5.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}

	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

// ValidateFile validates a file before upload
func (u *Uploader) ValidateFile(filePath string) error {
	// Check if file exists
	stat, err := os.Stat(filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("file does not exist: %s", filePath)
		}
		return fmt.Errorf("failed to access file: %w", err)
	}

	// Check if it's a file (not directory)
	if stat.IsDir() {
		return fmt.Errorf("path is a directory: %s", filePath)
	}

	// Check file size
	if stat.Size() > u.config.Upload.MaxFileSize {
		return fmt.Errorf("file size %d exceeds maximum %d", stat.Size(), u.config.Upload.MaxFileSize)
	}

	// Check if file is readable
	file, err := os.Open(filePath)
	if err != nil {
		return fmt.Errorf("file is not readable: %w", err)
	}
	file.Close()

	return nil
}

func (u *Uploader) GetUploadURL() string {
	return fmt.Sprintf("%s/upload?client_id=%s", u.config.Server.APIURL, u.config.Client.ID)
}

// progressReader wraps an io.Reader to track upload progress
type progressReader struct {
	reader   io.Reader
	total    int64
	read     int64
	callback ProgressCallback
	fileInfo FileInfo
	lastTime time.Time
	lastRead int64
}

func (pr *progressReader) Read(p []byte) (int, error) {
	n, err := pr.reader.Read(p)
	pr.read += int64(n)

	if pr.callback != nil {
		now := time.Now()
		if now.Sub(pr.lastTime) >= time.Second || err == io.EOF {
			// Calculate progress
			percentage := float64(pr.read) / float64(pr.total) * 100

			// Calculate speed (bytes per second)
			var speed int64
			if !pr.lastTime.IsZero() {
				duration := now.Sub(pr.lastTime)
				if duration > 0 {
					bytesInPeriod := pr.read - pr.lastRead
					speed = int64(float64(bytesInPeriod) / duration.Seconds())
				}
			}

			// Calculate ETA
			var eta int64
			if speed > 0 {
				remaining := pr.total - pr.read
				eta = remaining / speed
			}

			progress := UploadProgress{
				FileName:      pr.fileInfo.Name,
				TotalBytes:    pr.total,
				UploadedBytes: pr.read,
				Percentage:    percentage,
				Speed:         speed,
				ETA:           eta,
				StartTime:     pr.fileInfo.ModTime,
			}

			pr.callback(progress)
			pr.lastTime = now
			pr.lastRead = pr.read
		}
	}

	return n, err
}

// Close gracefully shuts down the uploader
func (u *Uploader) Close() error {
	// Close HTTP client connections
	u.httpClient.CloseIdleConnections()
	return nil
}
