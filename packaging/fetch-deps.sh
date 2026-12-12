#!/usr/bin/env bash
# Fills packaging/deps/{bin,lib} with arm64 v4l2-ctl, modprobe, etherwake and the shared
# libraries they need, taken from Debian trixie, so the .deb installs offline.
# libc and libm are left out: every Debian system already has them.
#
#   ./packaging/fetch-deps.sh
#   MIRROR=http://ftp.id.debian.org/debian ./packaging/fetch-deps.sh
set -euo pipefail

cd "$(dirname "$0")/.."
MIRROR=${MIRROR:-https://deb.debian.org/debian}
SUITE=${SUITE:-trixie}
PKGS=(v4l-utils kmod etherwake libv4l-0t64 libv4lconvert0t64 libjpeg62-turbo
	libstdc++6 libgcc-s1 libzstd1 zlib1g libssl3t64)
LIBS=(libv4l2.so.0 libv4lconvert.so.0 libjpeg.so.62 libstdc++.so.6
	libgcc_s.so.1 libzstd.so.1 libz.so.1 libcrypto.so.3)

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

echo "==> reading the $SUITE arm64 package index"
curl -fsSL "$MIRROR/dists/$SUITE/main/binary-arm64/Packages.xz" | xz -d > "$work/Packages"

for pkg in "${PKGS[@]}"; do
	file=$(awk -v p="$pkg" '$1=="Package:"{cur=$2} cur==p && $1=="Filename:"{print $2; exit}' "$work/Packages")
	[ -n "$file" ] || { echo "package $pkg not found in $SUITE" >&2; exit 1; }
	echo "==> $pkg"
	curl -fsSL -o "$work/$pkg.deb" "$MIRROR/$file"
	dpkg-deb -x "$work/$pkg.deb" "$work/root"
done

rm -rf packaging/deps
mkdir -p packaging/deps/bin packaging/deps/lib
install -m 0755 "$work/root/usr/bin/v4l2-ctl" packaging/deps/bin/
install -m 0755 "$work/root/usr/bin/kmod" packaging/deps/bin/modprobe
install -m 0755 "$work/root/usr/sbin/etherwake" packaging/deps/bin/
for lib in "${LIBS[@]}"; do
	src=$(find "$work/root" -name "$lib" | head -n1)
	[ -n "$src" ] || { echo "library $lib not found" >&2; exit 1; }
	cp -L "$src" packaging/deps/lib/
done
echo "==> packaging/deps ready"
