#!/bin/sh
set -e

REPO="xeodou/xiaomi-home-cli"
BINARY_NAME="xiaomi-home-cli"

detect_os() {
    os=$(uname -s | tr '[:upper:]' '[:lower:]')
    case "$os" in
        linux)   echo "linux" ;;
        darwin)  echo "darwin" ;;
        mingw*|msys*|cygwin*) echo "windows" ;;
        *)
            echo "Error: unsupported OS: $os" >&2
            exit 1
            ;;
    esac
}

detect_arch() {
    arch=$(uname -m)
    case "$arch" in
        x86_64|amd64)   echo "amd64" ;;
        aarch64|arm64)  echo "arm64" ;;
        *)
            echo "Error: unsupported architecture: $arch" >&2
            echo "This tool supports amd64 and arm64 only." >&2
            exit 1
            ;;
    esac
}

get_latest_version() {
    if command -v curl >/dev/null 2>&1; then
        curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" | grep '"tag_name"' | sed -E 's/.*"tag_name": *"([^"]+)".*/\1/'
    elif command -v wget >/dev/null 2>&1; then
        wget -qO- "https://api.github.com/repos/${REPO}/releases/latest" | grep '"tag_name"' | sed -E 's/.*"tag_name": *"([^"]+)".*/\1/'
    else
        echo "Error: curl or wget is required" >&2
        exit 1
    fi
}

main() {
    os=$(detect_os)
    arch=$(detect_arch)

    echo "Detected platform: ${os}/${arch}"

    echo "Fetching latest release..."
    version=$(get_latest_version)
    if [ -z "$version" ]; then
        echo "Error: could not determine latest release version" >&2
        exit 1
    fi
    echo "Latest version: ${version}"

    suffix=""
    if [ "$os" = "windows" ]; then
        suffix=".exe"
    fi
    asset="${BINARY_NAME}-${os}-${arch}${suffix}"
    url="https://github.com/${REPO}/releases/download/${version}/${asset}"

    tmpdir=$(mktemp -d)
    trap 'rm -rf "$tmpdir"' EXIT

    echo "Downloading ${url}..."
    if command -v curl >/dev/null 2>&1; then
        curl -fsSL -o "${tmpdir}/${BINARY_NAME}" "$url"
    else
        wget -qO "${tmpdir}/${BINARY_NAME}" "$url"
    fi
    chmod +x "${tmpdir}/${BINARY_NAME}"

    # Try /usr/local/bin first, fall back to ~/.local/bin
    if [ -w /usr/local/bin ] || (command -v sudo >/dev/null 2>&1 && sudo -n true 2>/dev/null); then
        install_dir="/usr/local/bin"
        if [ -w /usr/local/bin ]; then
            mv "${tmpdir}/${BINARY_NAME}" "${install_dir}/${BINARY_NAME}"
        else
            sudo mv "${tmpdir}/${BINARY_NAME}" "${install_dir}/${BINARY_NAME}"
        fi
    else
        install_dir="${HOME}/.local/bin"
        mkdir -p "$install_dir"
        mv "${tmpdir}/${BINARY_NAME}" "${install_dir}/${BINARY_NAME}"
        case ":$PATH:" in
            *":${install_dir}:"*) ;;
            *)
                echo ""
                echo "NOTE: ${install_dir} is not in your PATH."
                echo "Add it with:  export PATH=\"${install_dir}:\$PATH\""
                ;;
        esac
    fi

    echo "Installed ${BINARY_NAME} ${version} to ${install_dir}/${BINARY_NAME}"
}

main
