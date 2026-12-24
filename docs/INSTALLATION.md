# Installation Guide

This guide covers all installation methods for the DotEnv CLI across different platforms.

## Table of Contents
- [System Requirements](#system-requirements)
- [Release Channels](#release-channels)
- [Recommended Installation](#recommended-installation)
- [Platform-Specific Instructions](#platform-specific-instructions)
- [Installation from Source](#installation-from-source)
- [Verifying Installation](#verifying-installation)
- [Updating](#updating)
- [Uninstalling](#uninstalling)

## System Requirements

- **Operating System**: macOS 10.15+, Linux (64-bit), Windows 10+
- **Architecture**: x86_64 (Intel/AMD) or ARM64 (Apple Silicon, ARM)
- **Disk Space**: ~50MB
- **Network**: Internet connection for API access

## Release Channels

The CLI publishes two install channels.

### Stable

Tagged releases (`v0.1.0`, `v0.2.0`, …). Published by `release.yml` on every `v*` tag push. Available via every install method below — Homebrew, Scoop, deb/rpm/apk, Docker (`:v0.1.0`, `:latest`), and the install script's default behavior.

```bash
curl -fsSL https://dotenv.cloud/install.sh | bash
```

The script verifies the download against the release's `checksums.txt` and, when [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) is installed, the Sigstore signature of `checksums.txt`. Use `--prefix DIR` to install into `DIR/bin`.

### Nightly (bleeding-edge `main` HEAD)

For staging/dev environments that want the latest unreleased commits. A single `nightly` GitHub pre-release is **rebuilt on every successful CI on `main`** and pinned to that commit's SHA. Replaces the previous nightly in place — no Release-page churn.

```bash
curl -fsSL https://dotenv.cloud/install.sh | bash -s -- --nightly
```

Direct asset URL pattern (versioned filename — the installer's `--nightly` flag handles the lookup for you):

```
https://github.com/dotenvcloud/cli/releases/download/nightly/dotenv-cli_<version>-next_<os>_<arch>.<ext>
```

Or pull the rolling main image from Docker Hub / GHCR (published by `docker-publish.yml`):

```bash
docker pull dotenvcloud/cli:main
# or
docker pull ghcr.io/dotenvcloud/cli:main
```

**Caveats**:
- Nightly artifacts are **not** published to the Homebrew tap or Scoop bucket. Those carry stable releases only.
- Nightly versions look like `0.1.1-next` — the next patch after the most recent stable, with `-next` suffix.
- No stability or back-compat guarantees. Use stable for production.

## Recommended Installation

We recommend using your platform's package manager for easy updates.

### macOS (Homebrew)

```bash
brew install dotenvcloud/tap/dotenv-cli
```

If `dotenv version` does not print `DotEnv CLI …`, see [`dotenv` runs the Ruby dotenv gem](TROUBLESHOOTING.md#dotenv-runs-the-ruby-dotenv-gem).

### Linux (Debian/Ubuntu)

Each release publishes `.deb`, `.rpm` and `.apk` packages. Download the package for your architecture, check it against `checksums.txt`, and install it:

```bash
version=$(curl -fsSL -o /dev/null -w '%{url_effective}' https://github.com/dotenvcloud/cli/releases/latest | sed 's#.*/v##')
base="https://github.com/dotenvcloud/cli/releases/download/v${version}"
curl -fsSLO "${base}/dotenv-cli_${version}_linux_amd64.deb"
curl -fsSLO "${base}/checksums.txt"
grep -F "  dotenv-cli_${version}_linux_amd64.deb" checksums.txt | sha256sum -c -
sudo dpkg -i "dotenv-cli_${version}_linux_amd64.deb"
```

Use `arm64` or `386` instead of `amd64` for other architectures.

### Linux (RHEL/Fedora)

```bash
version=$(curl -fsSL -o /dev/null -w '%{url_effective}' https://github.com/dotenvcloud/cli/releases/latest | sed 's#.*/v##')
base="https://github.com/dotenvcloud/cli/releases/download/v${version}"
curl -fsSLO "${base}/dotenv-cli_${version}_linux_amd64.rpm"
curl -fsSLO "${base}/checksums.txt"
grep -F "  dotenv-cli_${version}_linux_amd64.rpm" checksums.txt | sha256sum -c -
sudo rpm -i "dotenv-cli_${version}_linux_amd64.rpm"
```

Use `arm64` or `386` instead of `amd64` for other architectures.

### Windows (Scoop)

```powershell
scoop bucket add dotenv https://github.com/dotenvcloud/scoop-bucket
scoop install dotenv-cli
```

## Platform-Specific Instructions

### macOS

#### Using the Install Script

```bash
curl -fsSL https://dotenv.cloud/install.sh | bash
```

This script will:
1. Detect your system architecture (Intel or Apple Silicon)
2. Download the appropriate binary
3. Install to `/usr/local/bin` (requires sudo)
4. Verify the installation

#### Manual Installation

1. Download the latest release:
   - Intel Mac: `dotenv-darwin-amd64`
   - Apple Silicon: `dotenv-darwin-arm64`

2. Make it executable:
   ```bash
   chmod +x dotenv-darwin-*
   ```

3. Move to your PATH:
   ```bash
   sudo mv dotenv-darwin-* /usr/local/bin/dotenv
   ```

### Linux

#### Using the Install Script

```bash
curl -fsSL https://dotenv.cloud/install.sh | bash
```

#### Manual Installation

1. Download the appropriate binary:
   ```bash
   # For x86_64
   wget https://github.com/dotenv/cli/releases/latest/download/dotenv-linux-amd64
   
   # For ARM64
   wget https://github.com/dotenv/cli/releases/latest/download/dotenv-linux-arm64
   ```

2. Make executable and install:
   ```bash
   chmod +x dotenv-linux-*
   sudo mv dotenv-linux-* /usr/local/bin/dotenv
   ```

#### Snap Package

```bash
sudo snap install dotenv-cli
```

### Windows

#### Manual Installation

1. Download `dotenv-windows-amd64.exe` from [releases](https://github.com/dotenv/cli/releases)
2. Rename to `dotenv.exe`
3. Add to PATH:
   - Create directory: `C:\Program Files\DotEnv`
   - Move `dotenv.exe` to this directory
   - Add `C:\Program Files\DotEnv` to your PATH environment variable

### Docker

Use the official image — no install step needed. Pass the API key as an env var
and mount the working directory so the output lands on the host:

```bash
docker run --rm \
  -e DOTENV_API_KEY="$DOTENV_API_KEY" \
  -v "$PWD":/work -w /work \
  dotenvcloud/cli:latest pull myproject/production/web --output=.env
```

- Registries: `dotenvcloud/cli` (Docker Hub) and `ghcr.io/dotenvcloud/cli` (GHCR).
- Multi-arch: `:latest`/`:{version}` cover amd64/arm64; the rolling `:main` tag
  also includes arm/v7. The right image is selected automatically by the
  manifest, so only the runner's architecture matters.
- The container runs as the non-root user `dotenv` (UID 1000); any host path you
  mount must be writable by it.
- `:latest` and `:{version}` tags ship with the first **stable** release. Until
  then, use the rolling `:main` tag (rebuilt on every successful CI on `main`).

For full `docker run` recipes and container-native CI usage, see
[Docker Integration](examples/docker.md).

## Installation from Source

### Prerequisites
- Go 1.26 or higher
- Git

### Steps

1. Clone the repository:
   ```bash
   git clone https://github.com/dotenv/cli.git
   cd cli
   ```

2. Build:
   ```bash
   make build
   ```

3. Install:
   ```bash
   make install
   ```

Or using `go install`:

```bash
go install github.com/dotenvcloud/cli/cmd/dotenv@latest
```

This installs to `$GOPATH/bin` (usually `~/go/bin`).

## Verifying Installation

After installation, verify it works:

```bash
dotenv version
```

Expected output:
```
DotEnv CLI v1.0.0 (commit: abc123, built: 2024-01-01, go: 1.27.5)
```

Check installation location:
```bash
which dotenv
```

## Shell Completions

### Bash

```bash
echo 'source <(dotenv completion bash)' >> ~/.bashrc
source ~/.bashrc
```

### Zsh

```bash
echo 'source <(dotenv completion zsh)' >> ~/.zshrc
source ~/.zshrc
```

### Fish

```bash
dotenv completion fish > ~/.config/fish/completions/dotenv.fish
```

### PowerShell

```powershell
dotenv completion powershell | Out-String | Invoke-Expression
```

To make permanent:
```powershell
dotenv completion powershell > $PROFILE
```

## Updating

### Using Package Managers

#### Homebrew
```bash
brew upgrade dotenv-cli
```

#### Debian/Ubuntu and RHEL/Fedora packages
Download and install the newer package as in the installation steps above.

#### Scoop
```powershell
scoop update dotenv-cli
```

### Using Built-in Command

The CLI can update itself:

```bash
# Check for updates
dotenv update --check

# Update to latest
dotenv update
```

### Manual Update

Download the latest binary and replace the existing one.

## Uninstalling

### Package Managers

#### Homebrew
```bash
brew uninstall dotenv-cli
brew untap dotenvcloud/tap
```

#### Debian/Ubuntu
```bash
sudo dpkg -r dotenv-cli
```

#### RHEL/Fedora
```bash
sudo rpm -e dotenv-cli
```

#### Scoop
```powershell
scoop uninstall dotenv-cli
```

### Manual Uninstall

1. Remove the binary:
   ```bash
   sudo rm /usr/local/bin/dotenv
   ```

2. Remove configuration:
   ```bash
   rm -rf ~/.dotenv
   ```

3. Remove from PATH if manually added

## Troubleshooting Installation

### Permission Denied

If you get permission errors:

```bash
# Option 1: Use sudo
curl -fsSL https://dotenv.cloud/install.sh | sudo bash

# Option 2: Install to user directory
curl -fsSL https://dotenv.cloud/install.sh | bash -s -- --prefix=$HOME/.local
```

Then add to PATH:
```bash
echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.bashrc
```

### SSL Certificate Errors

For self-signed certificates in development:

```bash
export DOTENV_TLS_SKIP_VERIFY=true
dotenv init
```

### Proxy Configuration

If behind a corporate proxy:

```bash
export HTTP_PROXY=http://proxy.company.com:8080
export HTTPS_PROXY=http://proxy.company.com:8080
curl -fsSL https://dotenv.cloud/install.sh | bash
```

### Architecture Mismatch

If you download the wrong architecture:

```bash
# Check your architecture
uname -m

# x86_64 = amd64
# aarch64 = arm64
```

## Next Steps

After installation:

1. Run `dotenv init` to set up configuration
2. Run `dotenv login` to authenticate
3. See [Getting Started Guide](guides/getting-started.md)