#!/bin/bash

# Build script for Cloud-Client File Transfer System - Client
# Builds the client application for multiple platforms

set -e  # Exit on any error

# Configuration
APP_NAME="file-transfer-client"
VERSION=${VERSION:-"1.0.0"}
BUILD_TIME=$(date -u +%Y-%m-%dT%H:%M:%SZ)
GIT_COMMIT=${GIT_COMMIT:-$(git rev-parse --short HEAD 2>/dev/null || echo "unknown")}

# Build directory
BUILD_DIR="dist"
SRC_DIR="cmd/client"

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

# Functions
log_info() {
    echo -e "${BLUE}[INFO]${NC} $1"
}

log_success() {
    echo -e "${GREEN}[SUCCESS]${NC} $1"
}

log_warn() {
    echo -e "${YELLOW}[WARN]${NC} $1"
}

log_error() {
    echo -e "${RED}[ERROR]${NC} $1"
}

# Print build information
print_build_info() {
    log_info "Building ${APP_NAME}"
    log_info "Version: ${VERSION}"
    log_info "Build Time: ${BUILD_TIME}"
    log_info "Git Commit: ${GIT_COMMIT}"
    echo
}

# Clean previous builds
clean_build_dir() {
    log_info "Cleaning build directory..."
    rm -rf ${BUILD_DIR}
    mkdir -p ${BUILD_DIR}
}

# Build for a specific platform
build_platform() {
    local os=$1
    local arch=$2
    local output_name=$3

    log_info "Building for ${os}/${arch}..."

    # Set build flags
    local ldflags="-w -s"
    ldflags="${ldflags} -X main.version=${VERSION}"
    ldflags="${ldflags} -X main.buildTime=${BUILD_TIME}"
    ldflags="${ldflags} -X main.gitCommit=${GIT_COMMIT}"

    # Build the binary
    GOOS=${os} GOARCH=${arch} CGO_ENABLED=0 go build \
        -ldflags="${ldflags}" \
        -o "${BUILD_DIR}/${output_name}" \
        ${SRC_DIR}/main.go

    # Check if build was successful
    if [ $? -eq 0 ]; then
        local file_size=$(du -h "${BUILD_DIR}/${output_name}" | cut -f1)
        log_success "Built ${output_name} (${file_size})"

        # Create platform-specific package
        create_package ${os} ${arch} ${output_name}
    else
        log_error "Failed to build for ${os}/${arch}"
        return 1
    fi
}

# Create platform-specific package
create_package() {
    local os=$1
    local arch=$2
    local binary_name=$3

    local package_dir="${BUILD_DIR}/${APP_NAME}-${VERSION}-${os}-${arch}"
    local package_name="${package_dir}"

    # Create package directory
    mkdir -p ${package_dir}

    # Copy binary
    cp "${BUILD_DIR}/${binary_name}" ${package_dir}/

    # Copy configuration files
    cp -r configs/ ${package_dir}/

    # Copy documentation
    cp README.md ${package_dir}/ 2>/dev/null || true

    # Create directory structure
    mkdir -p ${package_dir}/{data,logs}

    # Copy sample data file placeholder
    echo "# Place your files to be uploaded in this directory" > ${package_dir}/data/README.txt
    echo "# Example: clientfile.bin" >> ${package_dir}/data/README.txt

    # Create platform-specific scripts
    if [ "${os}" = "windows" ]; then
        # Windows batch files
        cat > ${package_dir}/start.bat << 'EOF'
@echo off
echo Starting File Transfer Client...
%~dp0file-transfer-client.exe --config %~dp0configs\config.yaml
pause
EOF

        cat > ${package_dir}/install.bat << 'EOF'
@echo off
echo Installing File Transfer Client as Windows Service...
echo Please run this as Administrator
%~dp0file-transfer-client.exe install --config %~dp0configs\config.yaml
echo Service installed successfully
pause
EOF

        # Create archive
        if command -v zip >/dev/null 2>&1; then
            cd ${BUILD_DIR}
            zip -r "${APP_NAME}-${VERSION}-${os}-${arch}.zip" "${APP_NAME}-${VERSION}-${os}-${arch}/"
            cd ..
            log_info "Created ${APP_NAME}-${VERSION}-${os}-${arch}.zip"
        fi
    else
        # Linux/macOS shell scripts
        cat > ${package_dir}/start.sh << 'EOF'
#!/bin/bash
echo "Starting File Transfer Client..."
SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" &> /dev/null && pwd )"
${SCRIPT_DIR}/file-transfer-client --config ${SCRIPT_DIR}/configs/config.yaml
EOF
        chmod +x ${package_dir}/start.sh

        cat > ${package_dir}/install.sh << 'EOF'
#!/bin/bash
# Installation script for File Transfer Client
SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" &> /dev/null && pwd )"
INSTALL_DIR="/opt/file-transfer-client"
SERVICE_NAME="file-transfer-client"

echo "Installing File Transfer Client..."

# Check if running as root
if [ "$EUID" -ne 0 ]; then
    echo "Please run as root (use sudo)"
    exit 1
fi

# Create installation directory
mkdir -p ${INSTALL_DIR}

# Copy files
cp -r ${SCRIPT_DIR}/* ${INSTALL_DIR}/
chmod +x ${INSTALL_DIR}/file-transfer-client

# Create systemd service (Linux)
if command -v systemctl >/dev/null 2>&1; then
    cat > /etc/systemd/system/${SERVICE_NAME}.service << EOL
[Unit]
Description=File Transfer Client
After=network.target

[Service]
Type=simple
User=nobody
ExecStart=${INSTALL_DIR}/file-transfer-client --config ${INSTALL_DIR}/configs/config.yaml
Restart=always
RestartSec=5
StandardOutput=journal
StandardError=journal

[Install]
WantedBy=multi-user.target
EOL

    systemctl daemon-reload
    systemctl enable ${SERVICE_NAME}
    echo "Service installed and enabled"
    echo "Start with: sudo systemctl start ${SERVICE_NAME}"
    echo "Check status: sudo systemctl status ${SERVICE_NAME}"
fi

echo "Installation completed in ${INSTALL_DIR}"
EOF
        chmod +x ${package_dir}/install.sh

        # Create archive
        if command -v tar >/dev/null 2>&1; then
            cd ${BUILD_DIR}
            tar -czf "${APP_NAME}-${VERSION}-${os}-${arch}.tar.gz" "${APP_NAME}-${VERSION}-${os}-${arch}/"
            cd ..
            log_info "Created ${APP_NAME}-${VERSION}-${os}-${arch}.tar.gz"
        fi
    fi
}

# Build all platforms
build_all() {
    local platforms=(
        "linux amd64 file-transfer-client"
        "linux arm64 file-transfer-client"
        "windows amd64 file-transfer-client.exe"
        "darwin amd64 file-transfer-client"
        "darwin arm64 file-transfer-client"
    )

    for platform in "${platforms[@]}"; do
        IFS=' ' read -r os arch binary <<< "$platform"
        build_platform $os $arch $binary
    done
}

# Build for current platform only
build_current() {
    local current_os=$(go env GOOS)
    local current_arch=$(go env GOARCH)
    local binary_name="${APP_NAME}"

    if [ "${current_os}" = "windows" ]; then
        binary_name="${APP_NAME}.exe"
    fi

    build_platform $current_os $current_arch $binary_name
}

# Generate checksums
generate_checksums() {
    log_info "Generating checksums..."
    cd ${BUILD_DIR}

    # Generate SHA256 checksums for all files
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum * > checksums.txt
        log_success "Generated checksums.txt"
    elif command -v shasum >/dev/null 2>&1; then
        shasum -a 256 * > checksums.txt
        log_success "Generated checksums.txt"
    else
        log_warn "No checksum utility found (sha256sum or shasum)"
    fi

    cd ..
}

# Show usage
show_usage() {
    echo "Usage: $0 [OPTIONS]"
    echo
    echo "Options:"
    echo "  -h, --help      Show this help message"
    echo "  -c, --current   Build for current platform only"
    echo "  -a, --all       Build for all supported platforms (default)"
    echo "  -v, --version   Set version (default: 1.0.0)"
    echo "  --clean         Clean build directory before building"
    echo "  --no-package    Build binaries only, skip packaging"
    echo
    echo "Examples:"
    echo "  $0                          # Build for all platforms"
    echo "  $0 --current                # Build for current platform only"
    echo "  $0 --version 1.2.0         # Build with specific version"
    echo "  $0 --clean --all            # Clean and build all"
}

# Main function
main() {
    local build_all_platforms=true
    local clean_before_build=false
    local create_packages=true

    # Parse command line arguments
    while [[ $# -gt 0 ]]; do
        case $1 in
            -h|--help)
                show_usage
                exit 0
                ;;
            -c|--current)
                build_all_platforms=false
                shift
                ;;
            -a|--all)
                build_all_platforms=true
                shift
                ;;
            -v|--version)
                VERSION="$2"
                shift 2
                ;;
            --clean)
                clean_before_build=true
                shift
                ;;
            --no-package)
                create_packages=false
                shift
                ;;
            *)
                log_error "Unknown option: $1"
                show_usage
                exit 1
                ;;
        esac
    done

    # Validate environment
    if ! command -v go >/dev/null 2>&1; then
        log_error "Go is not installed or not in PATH"
        exit 1
    fi

    # Check if we're in the right directory
    if [ ! -f "go.mod" ] || [ ! -d "${SRC_DIR}" ]; then
        log_error "Please run this script from the project root directory"
        exit 1
    fi

    # Print build information
    print_build_info

    # Clean build directory if requested
    if [ "${clean_before_build}" = true ]; then
        clean_build_dir
    else
        mkdir -p ${BUILD_DIR}
    fi

    # Download dependencies
    log_info "Downloading dependencies..."
    go mod download

    # Run tests
    log_info "Running tests..."
    go test ./... || log_warn "Some tests failed"

    # Build binaries
    if [ "${build_all_platforms}" = true ]; then
        build_all
    else
        build_current
    fi

    # Generate checksums
    generate_checksums

    # Show build summary
    echo
    log_success "Build completed successfully!"
    log_info "Build artifacts are in the '${BUILD_DIR}' directory:"
    ls -la ${BUILD_DIR}/
}

# Run main function with all arguments
main "$@"
