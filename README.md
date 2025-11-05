# File Transfer Client - Cloud-Client File Transfer System

## Overview

A specialized file transfer client designed to work behind NAT/firewalls by establishing outbound WebSocket connections to a cloud-hosted server. The server can then trigger file uploads on-demand, solving the NAT traversal problem for remote file collection.

### Key Capabilities

- **NAT Traversal**: Works from behind firewalls using outbound WebSocket connections
- **Chunked Upload**: Efficiently handles large files (100MB+) with resumable uploads
- **Auto-Reconnection**: Automatically reconnects on connection loss with exponential backoff
- **Resume Support**: Interrupted uploads can resume from the last completed chunk
- **Production Ready**: Docker containerized with comprehensive logging and monitoring

## Quick Start

### Method 1: Docker Compose (Recommended)

1. **Create environment file**:
```bash
cp .env.example .env
```

2. **Edit the environment variables**:
```bash
# Required settings
CLIENT_SERVER_URL=ws://your-server:8080/ws
CLIENT_CLIENT_ID=unique-client-identifier
CLIENT_CLIENT_DATA_DIR=/app/data

# Optional settings
CLIENT_SERVER_API_KEY=your-api-key
CLIENT_LOGGING_LEVEL=info
```

3. **Start the client**:
```bash
docker-compose up -d
```

### Method 2: Native Go Build

1. **Build the application**:
```bash
go mod download
go build -o client ./cmd/client
```

2. **Create configuration**:
```bash
cp configs/config.example.yaml configs/config.yaml
# Edit configs/config.yaml with your settings
```

3. **Run the client**:
```bash
./client --config configs/config.yaml
```

### Method 3: Development Mode

```bash
go run ./cmd/client --server-url ws://localhost:8080/ws --client-id dev-client
```

## Configuration

### Docker Environment Variables

```bash
# Server Connection (Required)
CLIENT_SERVER_URL=ws://server:8080/ws          # WebSocket server URL
CLIENT_SERVER_API_URL=http://server:8080/api/v1 # REST API base URL
CLIENT_SERVER_API_KEY=your-secret-key           # Authentication key (optional)

# Client Settings (Required)
CLIENT_CLIENT_ID=restaurant-001                 # Unique client identifier
CLIENT_CLIENT_DATA_DIR=/app/data                # Directory containing files to upload

# Upload Configuration
CLIENT_UPLOAD_MAX_FILE_SIZE=1073741824         # Max file size (1GB default)
CLIENT_UPLOAD_TIMEOUT=300                      # Upload timeout in seconds
CLIENT_UPLOAD_MAX_RETRIES=3                    # Max retry attempts

# Chunked Upload Settings
CLIENT_UPLOAD_CHUNKED_UPLOAD_THRESHOLD=52428800    # 50MB - when to start chunking
CLIENT_UPLOAD_CHUNKED_UPLOAD_CHUNK_SIZE=5242880    # 5MB per chunk
CLIENT_UPLOAD_CHUNKED_UPLOAD_MAX_CONCURRENT_CHUNKS=3 # Concurrent chunk uploads
CLIENT_UPLOAD_CHUNKED_UPLOAD_ENABLE_RESUME=true    # Enable resume capability
CLIENT_UPLOAD_CHUNKED_UPLOAD_CHUNK_TIMEOUT=60      # Chunk timeout in seconds
CLIENT_UPLOAD_CHUNKED_UPLOAD_STATE_DIR=/app/state  # Resume state directory

# Connection Settings
CLIENT_CONNECTION_RECONNECT_ATTEMPTS=10         # Max reconnection attempts (0 = disabled)
CLIENT_CONNECTION_RECONNECT_INTERVAL=30         # Reconnect interval in seconds
CLIENT_CONNECTION_CONNECTION_TIMEOUT=30         # Connection timeout in seconds
CLIENT_CONNECTION_HEARTBEAT_INTERVAL=30         # Heartbeat ping interval

# Logging
CLIENT_LOGGING_LEVEL=info                       # debug, info, warn, error
CLIENT_LOGGING_FORMAT=text                      # text or json
CLIENT_LOGGING_FILE=/app/logs/client.log        # Log file path (optional)
```

### Configuration File (config.yaml)

```yaml
server:
  url: "ws://server:8080/ws"
  api_url: "http://server:8080/api/v1"
  api_key: "your-secret-key"

client:
  id: "restaurant-001"
  data_dir: "./data"

upload:
  max_file_size: 1073741824
  timeout: 300
  max_retries: 3
  chunked_upload:
    threshold: 52428800
    chunk_size: 5242880
    max_concurrent_chunks: 3
    enable_resume: true
    chunk_timeout: 60
    state_dir: "./state"

connection:
  reconnect_attempts: 10
  reconnect_interval: 30
  connection_timeout: 30
  heartbeat_interval: 30

logging:
  level: "info"
  format: "text"
  file: "client.log"
```

## How To Use

### 1. Starting the Client

#### Docker Method (Production)
```bash
# Start the client container
docker-compose up -d

# Check if client is running
docker-compose ps

# View logs
docker-compose logs -f client
```

Expected startup logs:
```
level=info msg="File Transfer Client starting" client_id=restaurant-001 version=1.0.0
level=info msg="Uploader initialized with chunked upload support" chunk_size=5242880
level=info msg="Starting WebSocket client connection"
level=info msg="WebSocket connected successfully" server_url="ws://server:8080/ws"
level=info msg="Application started successfully - ready for file transfer commands"
```

#### Native Method (Development)
```bash
# Run with configuration file
./client --config configs/config.yaml

# Run with command line overrides
./client --client-id restaurant-001 --server-url ws://localhost:8080/ws --log-level debug

# Validate configuration without starting
./client --validate-config --config configs/config.yaml
```

### 2. Monitoring Client Status

#### Check Connection Status
```bash
# Docker method
docker-compose exec client ps aux | grep client

# Check client container health
docker inspect file-transfer-client --format='{{.State.Health.Status}}'

# Native method - check process
ps aux | grep client
```

The client should maintain a persistent WebSocket connection to the server. Connection status is logged regularly:
```
level=debug msg="WebSocket connection healthy" connected=true messages_sent=45 uptime="2h30m"
```

#### View Client Logs
```bash
# Docker method - real-time logs
docker-compose logs -f client

# Docker method - recent logs
docker-compose logs --tail=100 client

# Native method (if file logging enabled)
tail -f client.log

# Filter for important events only
docker-compose logs client | grep -E "(error|warn|File upload|WebSocket)"
```

Key log patterns to monitor:
- `WebSocket connected successfully` - Initial connection
- `File upload command received` - Server triggered upload
- `Upload completed successfully` - File transfer finished
- `WebSocket disconnected` - Connection lost
- `Reconnection attempt` - Auto-reconnect in progress

### 3. Triggering File Uploads

File uploads are triggered by the server via WebSocket commands. The server exposes REST API endpoints for this purpose.

#### Basic File Upload Trigger
```bash
# Trigger upload from any client file
curl -X POST http://server:8080/api/v1/trigger/restaurant-001 \
  -H "Content-Type: application/json" \
  -d '{}'
```

Response:
```json
{
  "client_id": "restaurant-001",
  "command": "send_file", 
  "message": "Command sent successfully",
  "status": "sent"
}
```

#### Monitor Upload Progress
Client logs will show upload progress:

For regular uploads (< 50MB):
```
level=info msg="File upload command received" action=send_file
level=info msg="Starting regular upload" file=sales-report.pdf size=15728640
level=info msg="Upload completed successfully" file=sales-report.pdf duration=5.2s
```

For chunked uploads (>= 50MB):
```
level=info msg="File upload command received" action=send_file  
level=info msg="Using chunked upload" file=large-backup.zip size=104857600 threshold=52428800
level=info msg="Upload session prepared" session_id=a1b2c3d4 total_chunks=20 chunk_size=5242880
level=info msg="Starting chunk upload" session_id=a1b2c3d4 chunk_index=1 chunk_size=5242880
level=info msg="Chunk uploaded successfully" session_id=a1b2c3d4 chunk_index=1
level=info msg="All chunks uploaded successfully" session_id=a1b2c3d4 chunks_completed=20
level=info msg="Upload finalized successfully" session_id=a1b2c3d4
level=info msg="Upload completed successfully" file=large-backup.zip duration=45.8s
```

### 4. Understanding Chunked Uploads

Files larger than the configured threshold (default: 50MB) automatically use chunked upload for better reliability and resumability.

#### Chunked Upload Process

1. **File Analysis**: Client checks file size against threshold
2. **Session Creation**: Creates upload session with unique ID
3. **Chunk Upload**: Uploads file in chunks (default: 5MB each)
4. **Progress Tracking**: Saves progress to state files for resume capability
5. **Finalization**: Server reconstructs file from chunks

#### Example Log Flow (Chunked Upload)

```
level=info msg="Using chunked upload" file_size=104857600 threshold=52428800
level=info msg="Upload session prepared" size=104857600 total_chunks=20 chunk_size=5242880
level=info msg="Server session initialized successfully" session_id=abc123def456
level=debug msg="Starting chunk upload" session_id=abc123def456 chunk_index=1 chunk_size=5242880
level=debug msg="Chunk uploaded successfully" session_id=abc123def456 chunk_index=1 chunk_size=5242880
...
level=info msg="All chunks uploaded successfully" session_id=abc123def456 chunks_completed=20
level=info msg="Upload finalized successfully" session_id=abc123def456
level=info msg="Upload completed successfully" duration=45.8s
```

### 5. Testing with Sample Files

#### Generate Test Data
```bash
# Create test files in data directory
mkdir -p data

# Small file (regular upload)
dd if=/dev/zero of=data/small-file.bin bs=1M count=10

# Large file (chunked upload) 
dd if=/dev/zero of=data/large-file.bin bs=1M count=100

# List files ready for upload
ls -lh data/
```

#### Test Different File Sizes
```bash
# Test small file upload (should use regular upload)
curl -X POST http://server:8080/api/v1/trigger/your-client-id

# Monitor logs to see upload method
docker-compose logs -f client | grep -E "(regular|chunked)"

# Test large file upload (should use chunked upload)
# Rename the large file to trigger a new upload
mv data/large-file.bin data/test-large.bin
curl -X POST http://server:8080/api/v1/trigger/your-client-id
```

#### Verify Upload Results
```bash
# Check server uploads directory
curl http://server:8080/api/v1/status

# List uploaded files on server
ls -la server_uploads/your-client-id/
```

### 6. Advanced Configuration

#### Optimize for Large Files (>1GB)
```yaml
upload:
  chunked_upload:
    threshold: 52428800      # 50MB threshold
    chunk_size: 10485760     # 10MB chunks for faster upload  
    max_concurrent_chunks: 5 # More concurrent chunks
    chunk_timeout: 120       # Longer timeout per chunk
```

#### Optimize for Slow/Unstable Networks
```yaml
upload:
  chunked_upload:
    chunk_size: 2097152      # 2MB chunks (smaller for reliability)
    max_concurrent_chunks: 1 # Sequential upload
    chunk_timeout: 180       # Longer timeout

connection:
  reconnect_attempts: 20     # More reconnection attempts
  reconnect_interval: 60     # Longer wait between attempts
```

#### Debug Configuration
```yaml
logging:
  level: "debug"
  format: "json"

upload:
  chunked_upload:
    threshold: 1048576       # 1MB threshold (chunk small files for testing)
```

## Docker Deployment Guide

### Production Docker Compose

```yaml
version: '3.8'
services:
  client:
    build:
      context: .
      dockerfile: Dockerfile
    container_name: file-transfer-client
    restart: unless-stopped
    environment:
      - CLIENT_SERVER_URL=ws://your-server:8080/ws
      - CLIENT_SERVER_API_URL=http://your-server:8080/api/v1
      - CLIENT_SERVER_API_KEY=${API_KEY}
      - CLIENT_CLIENT_ID=${CLIENT_ID}
      - CLIENT_CLIENT_DATA_DIR=/app/data
      - CLIENT_LOGGING_LEVEL=info
      - CLIENT_UPLOAD_CHUNKED_UPLOAD_THRESHOLD=52428800
      - CLIENT_UPLOAD_CHUNKED_UPLOAD_CHUNK_SIZE=5242880
      - CLIENT_UPLOAD_CHUNKED_UPLOAD_MAX_CONCURRENT_CHUNKS=3
      - CLIENT_CONNECTION_RECONNECT_ATTEMPTS=10
    volumes:
      - ./data:/app/data:ro
      - client-logs:/app/logs
      - client-state:/app/state
    networks:
      - file-transfer
    healthcheck:
      test: ["CMD", "pgrep", "-f", "client"]
      interval: 30s
      timeout: 10s
      retries: 3

volumes:
  client-logs:
  client-state:

networks:
  file-transfer:
    external: true
    name: file-transfer-network
```

### Docker Commands Reference

```bash
# Build and start
docker-compose up --build -d

# View logs
docker-compose logs -f client

# Restart client
docker-compose restart client

# Stop client
docker-compose down

# Check client health
docker-compose ps

# Execute commands in client container
docker-compose exec client /bin/sh

# View client resource usage
docker stats file-transfer-client
```

## Monitoring & Debugging

### Log Analysis

#### Key Log Messages to Monitor

**Connection Events:**
```
level=info msg="WebSocket connected successfully"
level=warn msg="WebSocket disconnected" client_id=restaurant-001
```

**Upload Events:**
```
level=info msg="File upload command received" file_size=104857600
level=info msg="Upload session prepared" total_chunks=20
level=debug msg="Starting chunk upload" chunk_index=1
level=info msg="Upload completed successfully"
```

**Error Events:**
```
level=error msg="Upload failed" error="connection timeout"
level=warn msg="Reconnection attempt" from=1 to=2
```

**API Responses:**
```
level=error msg="Chunk upload failed" status_code=400 response_body="Invalid session"
level=warn msg="Rate limit exceeded" status_code=429
```

#### Log Filtering Commands

```bash
# Show only errors and warnings
docker-compose logs client | grep -E "(level=error|level=warn)"

# Show upload-related logs
docker-compose logs client | grep -E "(upload|chunk|session)"

# Show connection events
docker-compose logs client | grep -E "(WebSocket|connected|disconnect)"

# Show recent errors with timestamp
docker-compose logs --since="1h" client | grep "level=error" | tail -20

# Monitor real-time for specific patterns
docker-compose logs -f client | grep -E "(error|completed|failed)"
```

### Health Monitoring

#### Container Health Checks
```bash
# Check container health status
docker inspect file-transfer-client --format='{{.State.Health.Status}}'

# View health check history
docker inspect file-transfer-client --format='{{json .State.Health}}' | jq

# Check if client process is running
docker-compose exec client pgrep -f client
```

#### Application Health
```bash
# Check WebSocket connection via logs
docker-compose logs --tail=50 client | grep "WebSocket connected"

# Monitor connection heartbeat
docker-compose logs -f client | grep "heartbeat"

# Check recent activity
docker-compose logs --since="10m" client | grep -E "(received|sent|upload)"
```

### Troubleshooting Common Issues

#### 1. Client Not Connecting

**Symptoms:**
```
level=error msg="WebSocket connection failed" error="connection refused"
```

**Solutions:**
1. Verify server URL and port accessibility
2. Check network connectivity: `docker-compose exec client ping server-host`
3. Verify server is running: `curl http://server:8080/health`
4. Check firewall rules on client network
5. Verify WebSocket endpoint: `curl -I http://server:8080/ws`

**Debug commands:**
```bash
# Test connectivity to server
docker-compose exec client nc -zv server-host 8080

# Check DNS resolution
docker-compose exec client nslookup server-host

# Test HTTP connectivity
docker-compose exec client curl -I http://server:8080/health
```

#### 2. Chunked Upload Failures

**Symptoms:**
```
level=error msg="Chunk upload failed" status_code=400
level=error msg="Session initialization failed"
```

**Solutions:**
1. Check server chunked upload configuration
2. Verify session state directory permissions: `ls -la /app/state`
3. Clear stuck sessions: `rm /app/state/*.json`
4. Reduce chunk size for unstable connections
5. Check server disk space

**Debug commands:**
```bash
# Check state directory
docker-compose exec client ls -la /app/state/

# View session state
docker-compose exec client cat /app/state/*.json | jq

# Clear stuck sessions
docker-compose exec client rm /app/state/*.json

# Monitor chunk upload in real-time
docker-compose logs -f client | grep "chunk_index"
```

#### 3. Rate Limiting Issues

**Symptoms:**
```
level=warn msg="Rate limit exceeded" status_code=429 response_body="Rate limit exceeded"
```

**Solutions:**
1. Reduce concurrent chunks: Set `max_concurrent_chunks` to 1
2. Increase chunk timeout: Set `chunk_timeout` to higher value
3. Add delays between uploads
4. Contact server admin to adjust rate limits

#### 4. Resume Not Working

**Symptoms:**
- Uploads restart from beginning after interruption
- State files not being created

**Solutions:**
1. Verify `enable_resume: true` in configuration
2. Check state directory is writable: `docker-compose exec client touch /app/state/test`
3. Ensure state directory is properly mounted in Docker
4. Check for sufficient disk space for state files

```bash
# Test state directory write permissions
docker-compose exec client touch /app/state/test-write
docker-compose exec client rm /app/state/test-write

# Check volume mount
docker inspect file-transfer-client | grep -A 10 Mounts
```

#### 5. Memory/Performance Issues

**Symptoms:**
- High memory usage during uploads
- Slow upload speeds
- Container OOM kills

**Solutions:**
1. Reduce chunk size: `chunk_size: 2097152` (2MB)
2. Reduce concurrent chunks: `max_concurrent_chunks: 1`
3. Increase container memory limits
4. Enable file streaming instead of loading chunks into memory

**Monitor resource usage:**
```bash
# Monitor container resources
docker stats file-transfer-client --no-stream

# Check memory usage inside container
docker-compose exec client free -h

# Monitor disk I/O
docker-compose exec client iostat -x 1

# Check for memory leaks
docker-compose logs client | grep -i "memory\|oom"
```

## Security Considerations

### Authentication
```yaml
server:
  api_key: "your-secure-api-key-here"
```

### File Access
- Ensure `data_dir` contains only files intended for upload
- Use read-only volume mounts: `./data:/app/data:ro`
- Regularly audit uploaded files

### Network Security
- Use TLS/WSS in production: `wss://server:443/ws`
- Implement network segmentation
- Consider VPN for additional security

### Container Security
- Run container as non-root user (already implemented)
- Keep base images updated
- Use minimal container images
- Scan images for vulnerabilities

## Performance Tuning

### Network Optimization

**High-Speed Networks (>100 Mbps):**
```yaml
upload:
  chunked_upload:
    chunk_size: 10485760      # 10MB chunks
    max_concurrent_chunks: 5  # More parallelism
    threshold: 52428800       # 50MB threshold
```

**Slow Networks (<10 Mbps):**
```yaml
upload:
  chunked_upload:
    chunk_size: 1048576       # 1MB chunks
    max_concurrent_chunks: 1  # Sequential upload
    chunk_timeout: 300        # Longer timeout
connection:
  reconnect_attempts: 20      # More retry attempts  
  reconnect_interval: 60      # Longer backoff
```

**Unstable Networks:**
```yaml
upload:
  chunked_upload:
    chunk_size: 524288        # 512KB chunks
    max_concurrent_chunks: 1  # No parallelism
    enable_resume: true       # Essential for resume
connection:
  reconnect_attempts: 50      # Many retries
  reconnect_interval: 30      # Frequent retry
```

### File Size Recommendations

- **< 10MB**: Regular upload (fastest)
- **10MB - 100MB**: Chunked upload with 5MB chunks
- **100MB - 1GB**: Chunked upload with 10MB chunks  
- **> 1GB**: Chunked upload with 10MB+ chunks, consider multiple concurrent streams

## Testing & Validation

### Unit Tests
```bash
# Run all tests
go test ./...

# Run tests with coverage
go test -cover ./...

# Run specific package tests
go test ./internal/uploader -v

# Benchmark tests
go test -bench=. ./internal/uploader
```

### Integration Testing
```bash
# Test client-server integration
./scripts/test-integration.sh

# Test chunked upload with large files
./scripts/test-large-file.sh

# Test reconnection behavior
./scripts/test-reconnect.sh
```

### Manual Testing
```bash
# Test basic connectivity
./client --validate-config

# Test with debug logging
./client --log-level debug --client-id test-client

# Test specific file upload
mv data/test-file.bin data/trigger-upload.bin
curl -X POST http://server:8080/api/v1/trigger/test-client
```

## Project Structure

```
client/
├── cmd/client/main.go              # Application entry point
├── internal/
│   ├── config/config.go            # Configuration management
│   ├── logger/logger.go            # Logging utilities
│   ├── uploader/                   # Upload handling
│   │   ├── uploader.go             # Main uploader
│   │   ├── chunked_simple.go       # Chunked upload implementation
│   │   └── chunked_types.go        # Type definitions
│   └── websocket/                  # WebSocket client
│       ├── client.go               # WebSocket connection
│       └── commands.go             # Command processing
├── configs/
│   ├── config.yaml                 # Main configuration
│   ├── config.example.yaml         # Configuration template
│   └── config.docker.yaml          # Docker-specific config
├── data/                           # Files to upload (mounted volume)
├── logs/                           # Log files (mounted volume)  
├── state/                          # Upload resume state (mounted volume)
├── Dockerfile                      # Container definition
├── docker-compose.yml              # Docker orchestration
├── .env.example                    # Environment template
└── README.md                       # This documentation
```

## Contributing

Pull requests are welcome. For major changes, please open an issue first to discuss what you would like to change.

### Development Guidelines

1. Follow Go conventions and best practices
2. Add tests for new functionality
3. Update documentation for API changes
4. Test with both regular and chunked uploads
5. Verify Docker deployment works
6. Test reconnection scenarios

## License

[Add your license information here]

## Support & Troubleshooting

For support, please check the troubleshooting section above or review the logs for specific error messages.

### Quick Support Checklist

1. **Connection Issues**: Check server URL, network connectivity, firewall rules
2. **Upload Failures**: Verify file permissions, disk space, chunk configuration  
3. **Performance Issues**: Adjust chunk size, concurrency settings, timeout values
4. **Resume Problems**: Check state directory permissions, enable_resume setting
5. **Memory Issues**: Reduce chunk size and concurrency, increase container limits

**Log Analysis**: Always check logs first - they contain detailed error information and upload progress details.