#!/bin/sh
# Offline fixtures for the packaging claims (run from packaging/: sh checks.sh).
set -e
cd "$(dirname "$0")"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# 1. postinst reasserts 600 on a pre-existing 644 env file.
mkdir -p "$tmp/etc/kvmostb" "$tmp/bin"
: > "$tmp/etc/kvmostb/kvmostb.env.example"
printf 'X=1\n' > "$tmp/etc/kvmostb/kvmostb.env"
chmod 644 "$tmp/etc/kvmostb/kvmostb.env"
sed "s|/etc/kvmostb|$tmp/etc/kvmostb|g; s|/var/lib/kvmostb|$tmp/var/lib/kvmostb|g" postinst > "$tmp/postinst"
sh "$tmp/postinst"
perm=$(stat -c %a "$tmp/etc/kvmostb/kvmostb.env")
[ "$perm" = "600" ] || { echo "FAIL: env perm $perm, want 600"; exit 1; }

# 2. The gadget oneshot fails when every attempt fails, succeeds on the first
#    good one.
loop=$(grep '^ExecStart=' kvmostb-gadget.service | sed 's|^ExecStart=/bin/sh -c "||; s|"$||')
loop=$(printf '%s' "$loop" | sed "s|/usr/bin/kvmostb|$tmp/bin/kvmostb|g")

printf '#!/bin/sh\nexit 1\n' > "$tmp/bin/kvmostb"
chmod +x "$tmp/bin/kvmostb"
if sh -c "$loop"; then
	echo "FAIL: oneshot succeeded despite five failures"
	exit 1
fi

printf '#!/bin/sh\nexit 0\n' > "$tmp/bin/kvmostb"
sh -c "$loop" || { echo "FAIL: oneshot failed on the first good attempt"; exit 1; }

echo "packaging checks: ok"