#!/bin/sh
# Installs the CISOTK CMDB agent on Linux (with systemd) or macOS.
#
#   sudo ./packaging/install.sh --api https://... --key cmk_...
#   sudo ./packaging/install.sh --remove
#
# --owner ana@example.com   who uses this machine, or answers for it
# --tags "paris, finance"   your own words
# --off "software"          parts never sent: software, addresses, serial
set -eu

REPO=https://github.com/cisotk/CMDB-Agent
BIN=/usr/local/bin/cmdb-agent
CONF=/etc/cisotk-cmdb/agent.conf
PLIST=/Library/LaunchDaemons/com.cisotk.cmdb.plist
API='' KEY='' OWNER='' TAGS='' OFF='' REMOVE=''

die() { echo "cmdb: $*" >&2; exit 1; }

while [ $# -gt 0 ]; do
  case $1 in
    --api) API=${2:?--api needs an address}; shift 2 ;;
    --key) KEY=${2:?--key needs a key}; shift 2 ;;
    --owner) OWNER=${2:?--owner needs a name}; shift 2 ;;
    --tags) TAGS=${2:?--tags needs words}; shift 2 ;;
    --off) OFF=${2:?--off needs a part}; shift 2 ;;
    --remove) REMOVE=yes; shift ;;
    *) die "unknown option $1" ;;
  esac
done
[ "$(id -u)" = 0 ] || die "run it with sudo"
OS=$(uname -s)
case $OS in
  Linux) command -v systemctl >/dev/null || die "systemd is needed (see README, \"Without systemd\")"; STATE=/var/lib/cisotk-cmdb; GROUP=cisotk-cmdb ;;
  Darwin) STATE=/var/db/cisotk-cmdb; GROUP=nobody ;;
  *) die "Linux and macOS only. On Windows, use install.ps1" ;;
esac
cd "$(dirname "$0")/.."

if [ -n "$REMOVE" ]; then
  if [ "$OS" = Linux ]; then
    systemctl disable --now cisotk-cmdb.timer 2>/dev/null || true
    rm -f /etc/systemd/system/cisotk-cmdb.service /etc/systemd/system/cisotk-cmdb.timer
    systemctl daemon-reload
    if id cisotk-cmdb >/dev/null 2>&1; then userdel cisotk-cmdb; fi
  else
    launchctl bootout system "$PLIST" 2>/dev/null || true
    rm -f "$PLIST"
  fi
  rm -rf "$BIN" /etc/cisotk-cmdb "$STATE"
  echo "The agent is gone. The machine stays in your CMDB until you remove it there."
  exit 0
fi

if [ ! -f "$CONF" ]; then
  if [ -z "$API" ] || [ -z "$KEY" ]; then die "--api and --key are needed: copy the command from the CMDB page in CISOTK"; fi
fi

# 1. The program: the one next to this script, or built here, or the release.
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
if [ -x ./cmdb-agent ]; then
  cp ./cmdb-agent "$TMP/cmdb-agent"
elif command -v go >/dev/null && CGO_ENABLED=0 go build -trimpath -o "$TMP/cmdb-agent" . 2>/dev/null; then
  echo "Built from the source in this folder."
else
  case $(uname -m) in
    x86_64) ARCH=amd64 ;;
    aarch64 | arm64) ARCH=arm64 ;;
    *) die "no release for $(uname -m): install Go and run this again" ;;
  esac
  FILE=cmdb-agent-$(echo "$OS" | tr '[:upper:]' '[:lower:]')-$ARCH.tar.gz
  for f in "$FILE" SHA256SUMS; do
    curl -fsSL --proto '=https' -o "$TMP/$f" "$REPO/releases/latest/download/$f" || die "couldn't download $f"
  done
  if command -v sha256sum >/dev/null; then SUM="sha256sum"; else SUM="shasum -a 256"; fi
  (cd "$TMP" && grep " $FILE\$" SHA256SUMS | $SUM -c -) || die "the download doesn't match its checksum"
  tar -xzf "$TMP/$FILE" -C "$TMP" cmdb-agent
fi

# 2. The user, the settings, the hourly start.
if [ "$OS" = Linux ]; then
  id cisotk-cmdb >/dev/null 2>&1 || useradd --system --no-create-home --shell /usr/sbin/nologin cisotk-cmdb
fi
mkdir -p /usr/local/bin
install -m 0755 "$TMP/cmdb-agent" "$BIN"
if [ -n "$API" ]; then
  install -d -m 0750 -g "$GROUP" /etc/cisotk-cmdb
  umask 027
  {
    echo "api = $API"
    echo "key = $KEY"
    [ -z "$OWNER" ] || echo "owner = $OWNER"
    [ -z "$TAGS" ] || echo "tags = $TAGS"
    [ -z "$OFF" ] || echo "off = $OFF"
    # Linux lets only root read the serial number, and the agent isn't root.
    if [ -r /sys/class/dmi/id/product_serial ]; then
      S=$(tr -d '\000\n' </sys/class/dmi/id/product_serial || true)
      [ -z "$S" ] || echo "serial = $S"
    fi
  } >"$CONF"
  chgrp "$GROUP" "$CONF"
  chmod 0640 "$CONF"
fi
# The same for the height in a rack. Also when an older agent is updated.
if [ "$OS" = Linux ] && ! grep -q '^height' "$CONF"; then
  H=$("$BIN" --height 2>/dev/null || true)
  case $H in
    '' | 0 | *[!0-9]*) ;;
    *) echo "height = $H" >>"$CONF" ;;
  esac
fi
if [ "$OS" = Linux ]; then
  install -m 0644 packaging/cisotk-cmdb.service packaging/cisotk-cmdb.timer /etc/systemd/system/
  systemctl daemon-reload
  systemctl enable --now cisotk-cmdb.timer >/dev/null 2>&1
  systemctl start cisotk-cmdb.service || die "the first report failed: journalctl -u cisotk-cmdb"
  LOG="journalctl -u cisotk-cmdb"
else
  install -d -m 0700 -o nobody -g nobody "$STATE"
  install -m 0644 -o root -g wheel packaging/com.cisotk.cmdb.plist "$PLIST"
  launchctl bootout system "$PLIST" 2>/dev/null || true
  launchctl bootstrap system "$PLIST"
  LOG="cat $STATE/agent.log"
fi
echo "Installed. The machine appears on the CMDB page within a few minutes."
echo "What it sends:  sudo cmdb-agent --show"
echo "What it says:   $LOG"
