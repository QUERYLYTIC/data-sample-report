#!/bin/sh
# Builds data-sample-report for Windows, macOS and Linux into dist/.
#
#   UPLOAD_URL=https://...  another upload form for the page's button (default: the CODERCOPS form)
#   VERSION=v0.1.0          the version shown by the program (default: git describe)
set -eu
cd "$(dirname "$0")"

VERSION="${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}"
UPLOAD_URL="${UPLOAD_URL:-}"
PKG=github.com/QUERYLYTIC/data-sample-report
LDFLAGS="-s -w -X main.version=$VERSION"
if [ -n "$UPLOAD_URL" ]; then
	LDFLAGS="$LDFLAGS -X $PKG/internal/ui.UploadURL=$UPLOAD_URL"
fi

rm -rf dist
mkdir -p dist
for target in windows/amd64 windows/arm64 darwin/amd64 darwin/arm64 linux/amd64 linux/arm64; do
	os=${target%/*}
	arch=${target#*/}
	ext=""
	[ "$os" = windows ] && ext=.exe
	name="data-sample-report-$VERSION-$os-$arch$ext"
	echo "building $name"
	CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "$LDFLAGS" -o "dist/$name" .
done

cd dist
if command -v sha256sum >/dev/null 2>&1; then
	sha256sum data-sample-report-* > SHA256SUMS.txt
else
	shasum -a 256 data-sample-report-* > SHA256SUMS.txt
fi
echo "done: dist/ (checksums in SHA256SUMS.txt)"
