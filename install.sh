#!/bin/sh
# Installs the latest repo-inspector release for this machine.
#
#   curl -fsSL https://raw.githubusercontent.com/wkalt/repo-inspector/main/install.sh | sh
#
# Set INSTALL_DIR to install somewhere other than /usr/local/bin.
set -eu

REPO="wkalt/repo-inspector"
BIN="repo-inspector"
DIR="${INSTALL_DIR:-/usr/local/bin}"

fail() {
	echo "install: $1" >&2
	exit 1
}

case "$(uname -s)" in
Darwin) os=darwin ;;
Linux) os=linux ;;
*) fail "unsupported system $(uname -s)" ;;
esac

case "$(uname -m)" in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*) fail "unsupported processor $(uname -m)" ;;
esac

archive="${BIN}_${os}_${arch}.tar.gz"
base="https://github.com/${REPO}/releases/latest/download"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

echo "Downloading ${archive}"
curl -fsSL -o "$tmp/$archive" "$base/$archive" || fail "failed to download $base/$archive"
curl -fsSL -o "$tmp/checksums.txt" "$base/checksums.txt" || fail "failed to download checksums"

# The download is checked against the release's published checksum before
# anything is installed.
want="$(grep " ${archive}\$" "$tmp/checksums.txt" | cut -d' ' -f1)"
if command -v sha256sum >/dev/null 2>&1; then
	got="$(sha256sum "$tmp/$archive" | cut -d' ' -f1)"
else
	got="$(shasum -a 256 "$tmp/$archive" | cut -d' ' -f1)"
fi
[ -n "$want" ] && [ "$want" = "$got" ] || fail "checksum mismatch for $archive"

tar -xzf "$tmp/$archive" -C "$tmp" "$BIN"

# sudo is used only when the target directory is not writable.
if [ -d "$DIR" ] && [ -w "$DIR" ]; then
	install -m 755 "$tmp/$BIN" "$DIR/$BIN"
else
	echo "Installing to $DIR (needs sudo)"
	sudo mkdir -p "$DIR"
	sudo install -m 755 "$tmp/$BIN" "$DIR/$BIN"
fi

echo "Installed $DIR/$BIN"
echo "Run: $BIN owner/repo"
