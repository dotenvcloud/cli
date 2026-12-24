#!/usr/bin/env bash
#
# DotEnv CLI Installation Script
#
# This script installs the DotEnv CLI on your system.
# It detects your operating system and architecture, downloads the appropriate binary,
# and installs it to /usr/local/bin.
#
# Usage:
#   curl -fsSL https://dotenv.cloud/install.sh | bash
#   wget -qO- https://dotenv.cloud/install.sh | bash
#   ./install.sh --dry-run       # CI smoke test, no side effects
#   ./install.sh --nightly       # Pull bleeding-edge main HEAD build
#   ./install.sh --prefix DIR    # Install to DIR/bin
#
# The archive is verified against the release's checksums.txt. When cosign is
# installed, checksums.txt is also verified against its Sigstore signature.
# The latest release is resolved without the GitHub API; the API is only a
# fallback, and GITHUB_TOKEN is sent with it when set.
#

set -e

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

# Configuration
GITHUB_REPO="dotenvcloud/cli"
INSTALL_DIR_ROOT="/usr/local/bin"
INSTALL_DIR_USER="$HOME/.local/bin"
BINARY_NAME="dotenv"
DOCS_URL="https://dotenv.cloud/documentation/cli/installation"
SHADOW_DOCS_URL="https://dotenv.cloud/documentation/cli/troubleshooting#content-dotenv-runs-the-ruby-dotenv-gem"
OIDC_ISSUER="https://token.actions.githubusercontent.com"
MAX_ATTEMPTS=3
DRY_RUN=0
NIGHTLY=0
PREFIX=""

# Helper functions
info() {
    echo -e "${GREEN}[INFO]${NC} $1"
}

warn() {
    echo -e "${YELLOW}[WARN]${NC} $1"
}

error() {
    echo -e "${RED}[ERROR]${NC} $1" >&2
    exit 1
}

# Detect OS and architecture
detect_os() {
    OS=$(uname -s | tr '[:upper:]' '[:lower:]')
    case "$OS" in
        linux*) OS="linux" ;;
        darwin*) OS="darwin" ;;
        mingw*|msys*|cygwin*) OS="windows" ;;
        *) error "Unsupported operating system: $OS" ;;
    esac
    echo "$OS"
}

detect_arch() {
    ARCH=$(uname -m)
    case "$ARCH" in
        x86_64|amd64) ARCH="amd64" ;;
        arm64|aarch64) ARCH="arm64" ;;
        i386|i686|x86) ARCH="386" ;;
        *) error "Unsupported architecture: $ARCH" ;;
    esac
    echo "$ARCH"
}

# GET a GitHub API URL into a file and print the HTTP status, or 000 on a
# network failure. Sends GITHUB_TOKEN when set to avoid rate limits.
github_api() {
    local url="$1" out="$2"
    local auth=()
    if [ -n "${GITHUB_TOKEN:-}" ]; then
        auth=(-H "Authorization: Bearer $GITHUB_TOKEN")
    fi
    curl -sS -o "$out" -w '%{http_code}' "${auth[@]}" \
        -H "Accept: application/vnd.github+json" "$url" 2>/dev/null || echo "000"
}

api_warning() {
    case "$1" in
        404) echo "[WARN] GitHub API: release not found for $GITHUB_REPO" >&2 ;;
        403|429) echo "[WARN] GitHub API rate-limited (HTTP $1) — retry later or set GITHUB_TOKEN" >&2 ;;
        000) echo "[WARN] Could not reach api.github.com (network error)" >&2 ;;
        *) echo "[WARN] GitHub API returned unexpected HTTP $1" >&2 ;;
    esac
}

valid_tag() {
    echo "$1" | grep -qE '^v[0-9]+\.[0-9]+\.[0-9]+$'
}

# Print the latest release tag, or nothing on failure. The tag comes from the
# redirect of the releases/latest page, which is not subject to the GitHub
# API rate limit; the API is the fallback.
get_latest_version() {
    local location tag tmp code
    location=$(curl -fsS -o /dev/null -w '%{redirect_url}' --connect-timeout 20 \
        "https://github.com/$GITHUB_REPO/releases/latest" 2>/dev/null || true)
    tag="${location##*/releases/tag/}"
    if [[ "$location" == */releases/tag/* ]] && valid_tag "$tag"; then
        echo "$tag"
        return 0
    fi
    echo "[WARN] Could not resolve the latest release from github.com; trying the GitHub API" >&2

    tmp=$(mktemp)
    code=$(github_api "https://api.github.com/repos/$GITHUB_REPO/releases/latest" "$tmp")
    if [ "$code" = "200" ]; then
        tag=$(grep '"tag_name":' "$tmp" | head -1 | sed -E 's/.*"([^"]+)".*/\1/')
        if valid_tag "$tag"; then
            echo "$tag"
        else
            echo "[WARN] GitHub API returned an unexpected tag: $tag" >&2
        fi
    else
        api_warning "$code"
    fi
    rm -f "$tmp"
}

# Download a URL. An HTTP error fails at once; network errors are retried.
download() {
    local url="$1" out="$2" attempt=1 status
    while :; do
        status=0
        curl -fsSL --connect-timeout 20 --speed-limit 1024 --speed-time 30 \
            -o "$out" "$url" || status=$?
        [ "$status" = 0 ] && return 0
        if [ "$status" = 22 ]; then
            error "Failed to download $url (HTTP error)"
        fi
        if [ "$attempt" -ge "$MAX_ATTEMPTS" ]; then
            error "Failed to download $url after $MAX_ATTEMPTS attempts (curl exit $status)"
        fi
        warn "Download of $url failed (curl exit $status), retrying..."
        sleep $((attempt * 2))
        attempt=$((attempt + 1))
    done
}

# Whether cosign output reports that Sigstore (its TUF trust root or
# transparency log) could not be reached, rather than a failed verification.
sigstore_unreachable() {
    echo "$1" | grep -qiE 'trusted root|from tuf|tuf (refresh|client)|dial tcp|i/o timeout|connection refused|no such host|tls handshake|deadline exceeded'
}

sha256_of() {
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$1" | awk '{print $1}'
    elif command -v shasum >/dev/null 2>&1; then
        shasum -a 256 "$1" | awk '{print $1}'
    else
        error "sha256sum or shasum is required to verify the download"
    fi
}

# Verify checksums.txt against its Sigstore bundle when cosign is available.
verify_signature() {
    local dir="$1" identity
    if ! command -v cosign >/dev/null 2>&1; then
        warn "cosign not found; skipping signature verification of checksums.txt (checksums are still verified)"
        return 0
    fi
    if [ "$NIGHTLY" = "1" ]; then
        identity="https://github.com/$GITHUB_REPO/.github/workflows/nightly.yml@refs/heads/main"
    else
        identity="https://github.com/$GITHUB_REPO/.github/workflows/release.yml@refs/tags/$TAG"
    fi
    download "$BASE_URL/checksums.txt.bundle" "$dir/checksums.txt.bundle"

    local attempt=1 output
    while :; do
        if output=$(cosign verify-blob \
            --bundle "$dir/checksums.txt.bundle" \
            --certificate-identity "$identity" \
            --certificate-oidc-issuer "$OIDC_ISSUER" \
            "$dir/checksums.txt" 2>&1); then
            info "Signature verified"
            return 0
        fi
        if ! sigstore_unreachable "$output"; then
            echo "$output" >&2
            error "checksums.txt does not match its signature (expected signer: $identity)"
        fi
        if [ "$attempt" -ge "$MAX_ATTEMPTS" ]; then
            echo "$output" >&2
            error "Could not reach Sigstore to verify the signature of checksums.txt. Retry later, or run the installer without cosign on PATH to rely on the checksum alone."
        fi
        warn "Could not reach Sigstore, retrying..."
        sleep $((attempt * 2))
        attempt=$((attempt + 1))
    done
}

# Verify the archive against checksums.txt.
verify_checksum() {
    local dir="$1" expected actual
    expected=$(awk -v f="$FILENAME" '$2 == f {print $1}' "$dir/checksums.txt")
    if [ -z "$expected" ]; then
        error "No release asset for $OS/$ARCH ($FILENAME is not listed in checksums.txt)"
    fi
    actual=$(sha256_of "$dir/$FILENAME")
    if [ "$actual" != "$expected" ]; then
        error "Checksum mismatch for $FILENAME (expected $expected, got $actual)"
    fi
    info "Checksum verified"
}

physical_dir() {
    (cd "$1" 2>/dev/null && pwd -P) || echo "$1"
}

# Download and install
install_dotenv() {
    OS=$(detect_os)
    ARCH=$(detect_arch)
    EXT="tar.gz"
    [ "$OS" = "windows" ] && EXT="zip"

    if [ "$NIGHTLY" = "1" ]; then
        # Nightly: rolling pre-release at the `nightly` tag, with
        # versioned asset names like dotenv-cli_0.0.0-nightly-abc1234_linux_amd64.tar.gz.
        # The asset name is read from the nightly checksums.txt once it has
        # been downloaded and verified.
        ASSET_SUFFIX="_${OS}_${ARCH}.${EXT}"
        TAG="nightly"
        FILENAME="<asset>${ASSET_SUFFIX}"

        info "Resolved tag: nightly (rolling main HEAD)"
        info "Installing DotEnv CLI nightly for $OS/$ARCH..."
    else
        TAG=$(get_latest_version)

        if [ -z "$TAG" ]; then
            if [ "$DRY_RUN" = "1" ]; then
                warn "Could not determine latest version; using placeholder for dry-run"
                TAG="v0.0.0"
                RESOLVED_TAG="placeholder"
            else
                error "Failed to get latest version"
            fi
        else
            RESOLVED_TAG="real"
        fi

        info "Resolved tag: $TAG ($RESOLVED_TAG)"
        info "Installing DotEnv CLI $TAG for $OS/$ARCH..."

        FILENAME="dotenv-cli_${TAG#v}_${OS}_${ARCH}.${EXT}"
    fi

    BASE_URL="https://github.com/$GITHUB_REPO/releases/download/$TAG"
    DOWNLOAD_URL="$BASE_URL/$FILENAME"

    if [ -n "$PREFIX" ]; then
        INSTALL_DIR="$PREFIX/bin"
    elif [ -w "$INSTALL_DIR_ROOT" ]; then
        INSTALL_DIR="$INSTALL_DIR_ROOT"
    else
        INSTALL_DIR="$INSTALL_DIR_USER"
    fi

    if [ "$DRY_RUN" = "1" ]; then
        info "Dry-run: would download $DOWNLOAD_URL"
        info "Dry-run: would verify it against $BASE_URL/checksums.txt"
        info "Dry-run: would install to $INSTALL_DIR"
        info "Dry-run: skipping download and install"
        return 0
    fi

    TMP_DIR=$(mktemp -d)
    trap 'rm -rf "$TMP_DIR"' EXIT

    info "Downloading checksums..."
    download "$BASE_URL/checksums.txt" "$TMP_DIR/checksums.txt"
    verify_signature "$TMP_DIR"

    if [ "$NIGHTLY" = "1" ]; then
        FILENAME=$(awk -v s="$ASSET_SUFFIX" \
            'length($2) > length(s) && substr($2, length($2) - length(s) + 1) == s { print $2; exit }' \
            "$TMP_DIR/checksums.txt")
        if ! echo "$FILENAME" | grep -qE '^dotenv-cli_[A-Za-z0-9._-]+$'; then
            error "Failed to find a nightly asset for $OS/$ARCH (suffix: $ASSET_SUFFIX)"
        fi
        DOWNLOAD_URL="$BASE_URL/$FILENAME"
    fi

    info "Downloading from $DOWNLOAD_URL..."
    download "$DOWNLOAD_URL" "$TMP_DIR/$FILENAME"
    verify_checksum "$TMP_DIR"

    # Extract binary
    cd "$TMP_DIR"
    if [ "$OS" = "windows" ]; then
        unzip -q "$FILENAME" || error "Failed to extract $FILENAME"
    else
        tar -xzf "$FILENAME" || error "Failed to extract $FILENAME"
    fi

    # Check if binary exists
    if [ ! -f "$BINARY_NAME" ] && [ ! -f "${BINARY_NAME}.exe" ]; then
        error "Binary not found in archive"
    fi

    # Install binary
    if [ "$OS" = "windows" ]; then
        warn "Please move ${BINARY_NAME}.exe to a directory in your PATH"
    else
        mkdir -p "$INSTALL_DIR" 2>/dev/null || true

        info "Installing to $INSTALL_DIR..."
        if [ -w "$INSTALL_DIR" ]; then
            mv "$BINARY_NAME" "$INSTALL_DIR/"
        else
            info "Requesting sudo access to install to $INSTALL_DIR..."
            sudo mkdir -p "$INSTALL_DIR"
            sudo mv "$BINARY_NAME" "$INSTALL_DIR/"
        fi
        chmod +x "$INSTALL_DIR/$BINARY_NAME" 2>/dev/null || sudo chmod +x "$INSTALL_DIR/$BINARY_NAME"
    fi

    # Verify installation
    local resolved
    resolved=$(command -v "$BINARY_NAME" 2>/dev/null || true)
    if [ -n "$resolved" ] && [ "$OS" != "windows" ] \
        && [ "$(physical_dir "$(dirname "$resolved")")" != "$(physical_dir "$INSTALL_DIR")" ]; then
        warn "Installed $INSTALL_DIR/$BINARY_NAME"
        warn "Another \`dotenv\` ($resolved) comes first on your PATH, so 'dotenv' will not run the DotEnv CLI."
        warn "Put $INSTALL_DIR before $(dirname "$resolved") in your PATH, or run $INSTALL_DIR/$BINARY_NAME directly."
        warn "See $SHADOW_DOCS_URL"
    elif [ -n "$resolved" ]; then
        info "Installation successful!"
        info "Run 'dotenv version' to verify"
    else
        warn "Installation completed but 'dotenv' command not found in PATH"
        warn "You may need to add $INSTALL_DIR to your PATH"
        echo
        info "To add to PATH, run:"
        info "  echo 'export PATH=\"$INSTALL_DIR:\$PATH\"' >> ~/.bashrc"
        info "  source ~/.bashrc"
        info "Or for zsh:"
        info "  echo 'export PATH=\"$INSTALL_DIR:\$PATH\"' >> ~/.zshrc"
        info "  source ~/.zshrc"
    fi
}

# Main
main() {
    # Parse args
    while [ $# -gt 0 ]; do
        case "$1" in
            --dry-run)
                DRY_RUN=1
                shift
                ;;
            --nightly)
                NIGHTLY=1
                shift
                ;;
            --prefix)
                [ $# -ge 2 ] || error "--prefix requires a directory"
                PREFIX="$2"
                shift 2
                ;;
            --prefix=*)
                PREFIX="${1#--prefix=}"
                shift
                ;;
            -h|--help)
                echo "Usage: install.sh [--dry-run] [--nightly] [--prefix DIR] [-h|--help]"
                exit 0
                ;;
            *)
                # Warn-and-ignore so curl-pipe users hitting a future
                # wrapper-passed flag are not killed by an unrecognised
                # arg. CI invokes with known flags only.
                warn "Unknown argument ignored: $1"
                shift
                ;;
        esac
    done

    echo "DotEnv CLI Installer"
    echo "===================="
    echo
    if [ "$DRY_RUN" = "1" ]; then
        info "Running in dry-run mode (no changes will be made)"
    fi
    if [ "$NIGHTLY" = "1" ]; then
        info "Channel: nightly (bleeding-edge main HEAD)"
    fi

    # Check for curl
    if ! command -v curl >/dev/null 2>&1; then
        error "curl is required but not installed"
    fi

    # Install
    install_dotenv
    
    echo
    echo "Next steps:"
    echo "  1. Run 'dotenv init' to set up your configuration"
    echo "  2. Run 'dotenv login' to authenticate"
    echo "  3. Run 'dotenv pull <project>' to pull your secrets"
    echo
    echo "For more information, visit: $DOCS_URL"
}

main "$@"