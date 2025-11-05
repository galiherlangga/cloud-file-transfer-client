.PHONY: build test clean docker-build docker-run help

build:
	go build -o client cmd/client/main.go


build-release:
	go build -ldflags="-X main.version=1.0.0 -X main.buildTime=$$(date -u +%Y-%m-%dT%H:%M:%SZ)" -o client cmd/client/main.go


test:
	go test ./internal/config ./internal/websocket ./internal/uploader


clean:
	rm -f client
	rm -rf dist/


docker-build:
	docker build -t file-transfer-client .


docker-run:
	docker-compose up -d


docker-test:
	docker-compose --profile dev up


help:
	@echo "Available targets:"
	@echo "  build         - Build the application"
	@echo "  build-release - Build with version info"
	@echo "  test          - Run tests"
	@echo "  clean         - Clean build artifacts"
	@echo "  docker-build  - Build Docker image"
	@echo "  docker-run    - Run Docker container"
	@echo "  docker-test   - Run with test data generation"
	@echo "  help          - Show this help"
