package websocket

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/galiherlangga/cloud-file-transfer-client/internal/logger"
)

type CommandProcessor struct {
	client   *Client
	logger   *logger.Logger
	uploader FileUploader
}

type FileUploader interface {
	UploadFile(filePath string) error
}

type SendFileCommand struct {
	FilePath       string `json:"file_path,omitempty"`
	FilePattern    string `json:"file_pattern,omitempty"`
	Select         string `json:"select,omitempty"`
	Priority       string `json:"priority,omitempty"`
	Timeout        int    `json:"timeout,omitempty"`
	MaxWorkers     int    `json:"max_workers,omitempty"`
	BatchSize      int    `json:"batch_size,omitempty"`
	ProgressReport bool   `json:"progress_report,omitempty"`
}

type BatchProgress struct {
	BatchID        string    `json:"batch_id"`
	TotalFiles     int       `json:"total_files"`
	CompletedFiles int       `json:"completed_files"`
	FailedFiles    int       `json:"failed_files"`
	TotalBytes     int64     `json:"total_bytes"`
	UploadedBytes  int64     `json:"uploaded_bytes"`
	StartTime      time.Time `json:"start_time"`
	CurrentFile    string    `json:"current_file,omitempty"`
	Status         string    `json:"status"`
}

type FileUploadResult struct {
	FilePath string
	Success  bool
	Error    error
	Duration time.Duration
	FileSize int64
}

type CommandResponse struct {
	Success   bool        `json:"success"`
	Message   string      `json:"message,omitempty"`
	Error     string      `json:"error,omitempty"`
	Data      interface{} `json:"data,omitempty"`
	Timestamp time.Time   `json:"timestamp"`
}

func NewCommandProcessor(client *Client, logger *logger.Logger, uploader FileUploader) *CommandProcessor {
	processor := &CommandProcessor{
		client:   client,
		logger:   logger,
		uploader: uploader,
	}

	client.RegisterHandler(MessageTypeSendFile, processor.handleSendFileCommand)
	client.RegisterHandler(MessageTypeListFiles, processor.handleListFilesCommand)

	return processor
}

// handleSendFileCommand processes send_file commands from the server
func (cp *CommandProcessor) handleSendFileCommand(message *Message) error {
	startTime := time.Now()

	cp.logger.LogCommandReceived("send_file", logger.Fields{
		"message_id": message.ID,
		"timestamp":  message.Timestamp,
	})

	// Parse command data
	var command SendFileCommand
	if message.Data != nil {
		if data, err := json.Marshal(message.Data); err == nil {
			if err := json.Unmarshal(data, &command); err != nil {
				cp.logger.LogCommandProcessed("send_file", false, time.Since(startTime))
				return fmt.Errorf("failed to parse send_file command: %w", err)
			}
		}
	}

	// Set default values if not provided
	if command.FilePath == "" && command.FilePattern == "" {
		command.FilePath = "clientfile.bin" // Fixed default file name
	}
	if command.Select == "" {
		command.Select = "latest"
	}
	if command.MaxWorkers <= 0 {
		command.MaxWorkers = cp.client.config.GetMaxBatchWorkers()
	}
	if command.BatchSize <= 0 {
		command.BatchSize = cp.client.config.GetMaxBatchSize()
	}

	// Find files to upload
	files, err := cp.findFilesToUpload(&command)
	if err != nil {
		cp.logger.LogCommandProcessed("send_file", false, time.Since(startTime))
		return fmt.Errorf("failed to find files: %w", err)
	}

	if len(files) == 0 {
		cp.logger.LogCommandProcessed("send_file", false, time.Since(startTime))
		return fmt.Errorf("no files found matching criteria")
	}

	// Upload files with parallel processing
	results := cp.uploadFilesParallel(files, &command, message.ID)

	// Process results
	var uploadErrors []string
	successCount := 0
	var totalBytes int64

	for _, result := range results {
		if result.Success {
			successCount++
			totalBytes += result.FileSize
		} else {
			errorMsg := fmt.Sprintf("failed to upload %s: %v", result.FilePath, result.Error)
			uploadErrors = append(uploadErrors, errorMsg)
		}
	}

	// Determine overall success
	success := successCount > 0 && len(uploadErrors) == 0
	duration := time.Since(startTime)

	cp.logger.LogCommandProcessed("send_file", success, duration)

	// Log results
	cp.logger.WithFields(logger.Fields{
		"command_id":    message.ID,
		"files_found":   len(files),
		"files_success": successCount,
		"files_failed":  len(uploadErrors),
		"total_bytes":   totalBytes,
		"duration":      duration.String(),
	}).Info("Send file command completed")

	// Return error if any uploads failed
	if len(uploadErrors) > 0 {
		return fmt.Errorf("upload errors: %s", strings.Join(uploadErrors, "; "))
	}

	return nil
}

// findFilesToUpload finds files matching the command criteria
func (cp *CommandProcessor) findFilesToUpload(command *SendFileCommand) ([]string, error) {
	var files []string

	if command.FilePath != "" {
		// Specific file path
		filePath := cp.resolveFilePath(command.FilePath)
		if cp.isFileValid(filePath) {
			files = append(files, filePath)
		}
	} else if command.FilePattern != "" {
		// Pattern matching
		matchedFiles, err := cp.findFilesByPattern(command.FilePattern)
		if err != nil {
			return nil, fmt.Errorf("pattern matching failed: %w", err)
		}

		// Apply selection criteria
		files = cp.selectFiles(matchedFiles, command.Select)
	}

	// Filter files based on configuration
	files = cp.filterFiles(files)

	return files, nil
}

// resolveFilePath resolves a file path relative to the data directory
func (cp *CommandProcessor) resolveFilePath(filePath string) string {
	if filepath.IsAbs(filePath) {
		return filePath
	}
	return filepath.Join(cp.client.config.Client.DataDir, filePath)
}

// isFileValid checks if a file exists and is accessible
func (cp *CommandProcessor) isFileValid(filePath string) bool {
	info, err := os.Stat(filePath)
	if err != nil {
		return false
	}
	// Check if it's a regular file (not a directory)
	return info.Mode().IsRegular()
}

// getFileSize returns the size of a file in bytes
func (cp *CommandProcessor) getFileSize(filePath string) (int64, error) {
	info, err := os.Stat(filePath)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

// getFileModTime returns the modification time of a file
func (cp *CommandProcessor) getFileModTime(filePath string) (time.Time, error) {
	info, err := os.Stat(filePath)
	if err != nil {
		return time.Time{}, err
	}
	return info.ModTime(), nil
}

// findFilesByPattern finds files matching a glob pattern
func (cp *CommandProcessor) findFilesByPattern(pattern string) ([]string, error) {
	// Resolve pattern relative to data directory
	fullPattern := filepath.Join(cp.client.config.Client.DataDir, pattern)

	// Use filepath.Glob to find matching files
	matches, err := filepath.Glob(fullPattern)
	if err != nil {
		return nil, fmt.Errorf("glob pattern error: %w", err)
	}

	var validFiles []string
	for _, match := range matches {
		if cp.isFileValid(match) {
			validFiles = append(validFiles, match)
		}
	}

	return validFiles, nil
}

// selectFiles applies selection criteria to a list of files
func (cp *CommandProcessor) selectFiles(files []string, selectType string) []string {
	if len(files) == 0 {
		return files
	}

	switch selectType {
	case "all":
		return files
	case "latest":
		return cp.selectLatestFile(files)
	case "oldest":
		return cp.selectOldestFile(files)
	default:
		// Default to latest
		return cp.selectLatestFile(files)
	}
}

// selectLatestFile returns the most recently modified file
func (cp *CommandProcessor) selectLatestFile(files []string) []string {
	if len(files) == 0 {
		return files
	}

	var latestFile string
	var latestTime time.Time

	for _, file := range files {
		modTime, err := cp.getFileModTime(file)
		if err != nil {
			continue
		}
		if latestFile == "" || modTime.After(latestTime) {
			latestFile = file
			latestTime = modTime
		}
	}

	if latestFile != "" {
		return []string{latestFile}
	}
	return files[:1] // Fallback to first file
}

// selectOldestFile returns the oldest modified file
func (cp *CommandProcessor) selectOldestFile(files []string) []string {
	if len(files) == 0 {
		return files
	}

	var oldestFile string
	var oldestTime time.Time

	for _, file := range files {
		modTime, err := cp.getFileModTime(file)
		if err != nil {
			continue
		}
		if oldestFile == "" || modTime.Before(oldestTime) {
			oldestFile = file
			oldestTime = modTime
		}
	}

	if oldestFile != "" {
		return []string{oldestFile}
	}
	return files[len(files)-1:] // Fallback to last file
}

// filterFiles applies configuration-based filtering to files
func (cp *CommandProcessor) filterFiles(files []string) []string {
	if len(files) == 0 {
		return files
	}

	var filteredFiles []string

	for _, filePath := range files {
		if cp.shouldIncludeFile(filePath) {
			filteredFiles = append(filteredFiles, filePath)
		}
	}

	return filteredFiles
}

// shouldIncludeFile checks if a file should be included with size and type validation
func (cp *CommandProcessor) shouldIncludeFile(filePath string) bool {
	fileName := filepath.Base(filePath)

	// Simple exclusion rules - skip hidden files and system files
	if strings.HasPrefix(fileName, ".") {
		return false
	}

	// Skip common system files
	systemFiles := []string{"Thumbs.db", "desktop.ini", ".DS_Store"}
	for _, sysFile := range systemFiles {
		if fileName == sysFile {
			return false
		}
	}

	// Check file size limits
	if size, err := cp.getFileSize(filePath); err == nil {
		if size > cp.client.config.Upload.MaxFileSize {
			cp.logger.WithFields(logger.Fields{
				"file_path": filePath,
				"file_size": size,
				"max_size":  cp.client.config.Upload.MaxFileSize,
			}).Warn("File exceeds maximum size limit, skipping")
			return false
		}
	}

	// Include all other files
	return true
}

// SendCommandResponse sends a response back to the server for a command
func (cp *CommandProcessor) SendCommandResponse(commandID string, response *CommandResponse) error {
	response.Timestamp = time.Now()

	responseMessage := &Message{
		Action: "command_response",
		Type:   MessageTypeAck,
		Data: map[string]interface{}{
			"command_id": commandID,
			"response":   response,
		},
		Timestamp: time.Now(),
	}

	return cp.client.SendMessage(responseMessage)
}

// GetSupportedCommands returns a list of supported commands
func (cp *CommandProcessor) GetSupportedCommands() []string {
	return []string{
		"send_file",
	}
}

// HandleCustomCommand allows for handling custom commands
func (cp *CommandProcessor) HandleCustomCommand(commandType string, handler MessageHandler) {
	cp.client.RegisterHandler(MessageType(commandType), handler)
}

// handleListFilesCommand processes list_files commands from the server
func (cp *CommandProcessor) handleListFilesCommand(message *Message) error {
	startTime := time.Now()

	cp.logger.LogCommandReceived("list_files", logger.Fields{
		"message_id": message.ID,
		"timestamp":  message.Timestamp,
	})

	// Extract request_id from message data for response correlation
	var requestID string
	if message.Data != nil {
		if id, ok := message.Data["request_id"].(string); ok {
			requestID = id
		}
	}

	// Get data directory path
	dataDir := cp.client.config.Client.DataDir

	// Find all uploadable files
	var fileList []map[string]interface{}

	err := filepath.Walk(dataDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		// Skip directories and hidden files
		if info.IsDir() || strings.HasPrefix(info.Name(), ".") {
			return nil
		}

		// Get relative path from data directory
		relPath, err := filepath.Rel(dataDir, path)
		if err != nil {
			return err
		}

		// Create file info
		fileInfo := map[string]interface{}{
			"name":       info.Name(),
			"path":       relPath,
			"size":       info.Size(),
			"size_human": cp.formatFileSize(info.Size()),
			"modified":   info.ModTime().UTC().Format(time.RFC3339),
			"is_chunked": info.Size() > cp.client.config.Upload.ChunkedUpload.Threshold,
		}

		fileList = append(fileList, fileInfo)
		return nil
	})

	if err != nil {
		cp.logger.LogCommandProcessed("list_files", false, time.Since(startTime))
		return fmt.Errorf("failed to scan directory: %w", err)
	}

	// Sort files by modification time (newest first)
	sort.Slice(fileList, func(i, j int) bool {
		timeI, _ := time.Parse(time.RFC3339, fileList[i]["modified"].(string))
		timeJ, _ := time.Parse(time.RFC3339, fileList[j]["modified"].(string))
		return timeI.After(timeJ)
	})

	// Create response
	response := map[string]interface{}{
		"files":             fileList,
		"count":             len(fileList),
		"data_dir":          dataDir,
		"chunked_threshold": cp.client.config.Upload.ChunkedUpload.Threshold,
		"request_id":        requestID, // Include for response correlation
	}

	// Log the file list (truncated for safety)
	cp.logger.WithFields(logger.Fields{
		"component":  "command",
		"event":      "files_listed",
		"file_count": len(fileList),
		"data_dir":   dataDir,
	}).Info("File list generated")

	// Send response back to server
	responseMessage := &Message{
		ID:        generateMessageID(),
		Type:      MessageTypeAck,
		Action:    "list_files_response",
		Command:   "list_files_response",
		Data:      response,
		Timestamp: time.Now().UTC(),
	}

	if err := cp.client.SendMessage(responseMessage); err != nil {
		cp.logger.LogCommandProcessed("list_files", false, time.Since(startTime))
		return fmt.Errorf("failed to send response: %w", err)
	}

	cp.logger.LogCommandProcessed("list_files", true, time.Since(startTime))
	return nil
}

// formatFileSize converts bytes to human readable format
func (cp *CommandProcessor) formatFileSize(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(bytes)/float64(div), "KMGTPE"[exp])
}

// generateMessageID generates a unique message ID
func generateMessageID() string {
	return time.Now().Format("20060102150405") + "-" + randomString(8)
}

// randomString generates a random string of specified length
func randomString(length int) string {
	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, length)
	for i := range b {
		b[i] = charset[time.Now().UnixNano()%int64(len(charset))]
	}
	return string(b)
}

// ValidateCommand validates a command before processing
func (cp *CommandProcessor) ValidateCommand(command *SendFileCommand) error {
	// Validate file path security
	if command.FilePath != "" {
		if err := cp.validateFilePath(command.FilePath); err != nil {
			return fmt.Errorf("invalid file path: %w", err)
		}
	}

	// Validate pattern security
	if command.FilePattern != "" {
		if err := cp.validateFilePattern(command.FilePattern); err != nil {
			return fmt.Errorf("invalid file pattern: %w", err)
		}
	}

	// Validate selection type
	validSelections := []string{"all", "latest", "oldest"}
	if command.Select != "" {
		found := false
		for _, valid := range validSelections {
			if command.Select == valid {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("invalid selection type: %s", command.Select)
		}
	}

	return nil
}

// uploadFilesParallel uploads multiple files in parallel with progress tracking
func (cp *CommandProcessor) uploadFilesParallel(files []string, command *SendFileCommand, commandID string) []FileUploadResult {
	if len(files) == 0 {
		return []FileUploadResult{}
	}

	// Calculate total size for progress tracking
	var totalSize int64
	for _, file := range files {
		if size, err := cp.getFileSize(file); err == nil {
			totalSize += size
		}
	}

	// Initialize batch progress
	batchID := fmt.Sprintf("%s-%d", commandID, time.Now().Unix())
	progress := &BatchProgress{
		BatchID:    batchID,
		TotalFiles: len(files),
		TotalBytes: totalSize,
		StartTime:  time.Now(),
		Status:     "uploading",
	}

	// Create worker pool
	maxWorkers := command.MaxWorkers
	if maxWorkers > len(files) {
		maxWorkers = len(files)
	}

	// Limit workers based on configuration
	configMaxWorkers := cp.client.config.GetMaxBatchWorkers()
	if maxWorkers > configMaxWorkers {
		maxWorkers = configMaxWorkers
	}

	filesChan := make(chan string, len(files))
	resultsChan := make(chan FileUploadResult, len(files))
	var wg sync.WaitGroup

	// Send progress update if enabled (use config default if not specified)
	enableProgress := command.ProgressReport || cp.client.config.IsBatchProgressEnabled()
	if enableProgress {
		cp.sendProgressUpdate(progress)
	}

	// Start workers
	for i := 0; i < maxWorkers; i++ {
		wg.Add(1)
		go cp.uploadWorker(filesChan, resultsChan, &wg, progress, enableProgress)
	}

	// Send files to workers
	for _, file := range files {
		filesChan <- file
	}
	close(filesChan)

	// Wait for all uploads to complete
	wg.Wait()
	close(resultsChan)

	// Collect results
	results := make([]FileUploadResult, 0, len(files))
	for result := range resultsChan {
		results = append(results, result)
		if result.Success {
			progress.CompletedFiles++
			progress.UploadedBytes += result.FileSize
		} else {
			progress.FailedFiles++
		}
	}

	// Final progress update
	progress.Status = "completed"
	if progress.FailedFiles > 0 && progress.CompletedFiles == 0 {
		progress.Status = "failed"
	} else if progress.FailedFiles > 0 {
		progress.Status = "partial"
	}

	if enableProgress {
		cp.sendProgressUpdate(progress)
	}

	return results
}

// uploadWorker handles individual file uploads in the worker pool
func (cp *CommandProcessor) uploadWorker(filesChan <-chan string, resultsChan chan<- FileUploadResult, wg *sync.WaitGroup, progress *BatchProgress, reportProgress bool) {
	defer wg.Done()

	for filePath := range filesChan {
		startTime := time.Now()

		// Update current file in progress
		if reportProgress {
			progress.CurrentFile = filepath.Base(filePath)
			cp.sendProgressUpdate(progress)
		}

		cp.logger.LogFileOperation("upload_start", filePath, logger.Fields{
			"batch_id": progress.BatchID,
		})

		// Get file size
		fileSize, _ := cp.getFileSize(filePath)

		// Attempt upload
		err := cp.uploader.UploadFile(filePath)
		duration := time.Since(startTime)

		result := FileUploadResult{
			FilePath: filePath,
			Success:  err == nil,
			Error:    err,
			Duration: duration,
			FileSize: fileSize,
		}

		if err != nil {
			cp.logger.LogFileError("upload", filePath, err)
		} else {
			cp.logger.LogFileOperation("upload_success", filePath, logger.Fields{
				"batch_id": progress.BatchID,
				"duration": duration.String(),
				"size":     fileSize,
			})
		}

		resultsChan <- result
	}
}

// sendProgressUpdate sends a progress update to the server
func (cp *CommandProcessor) sendProgressUpdate(progress *BatchProgress) {
	progressMessage := &Message{
		Action: "progress_update",
		Type:   MessageTypeProgress,
		Data: map[string]interface{}{
			"batch_id":        progress.BatchID,
			"total_files":     progress.TotalFiles,
			"completed_files": progress.CompletedFiles,
			"failed_files":    progress.FailedFiles,
			"total_bytes":     progress.TotalBytes,
			"uploaded_bytes":  progress.UploadedBytes,
			"start_time":      progress.StartTime,
			"current_file":    progress.CurrentFile,
			"status":          progress.Status,
		},
		Timestamp: time.Now(),
	}

	if err := cp.client.SendMessage(progressMessage); err != nil {
		cp.logger.WithFields(logger.Fields{
			"batch_id": progress.BatchID,
			"error":    err.Error(),
		}).Error("Failed to send progress update")
	}
}

// validateFilePath ensures the file path is safe and within allowed directories
func (cp *CommandProcessor) validateFilePath(filePath string) error {
	// Prevent directory traversal
	if strings.Contains(filePath, "..") {
		return fmt.Errorf("directory traversal not allowed")
	}

	// Ensure path is within data directory when not absolute
	if !filepath.IsAbs(filePath) {
		resolvedPath := filepath.Join(cp.client.config.Client.DataDir, filePath)
		cleanPath := filepath.Clean(resolvedPath)

		// Check if the clean path is still within the data directory
		if !strings.HasPrefix(cleanPath, filepath.Clean(cp.client.config.Client.DataDir)) {
			return fmt.Errorf("path outside allowed directory")
		}
	}

	return nil
}

// validateFilePattern ensures the file pattern is safe
func (cp *CommandProcessor) validateFilePattern(pattern string) error {
	// Prevent directory traversal in patterns
	if strings.Contains(pattern, "..") {
		return fmt.Errorf("directory traversal in pattern not allowed")
	}

	// Validate the pattern syntax
	_, err := filepath.Match(pattern, "test")
	if err != nil {
		return fmt.Errorf("invalid pattern syntax: %w", err)
	}

	return nil
}
