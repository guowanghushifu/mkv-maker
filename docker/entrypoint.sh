#!/bin/sh
set -eu

CONFIG_DIR=/config
DATA_DIR=/config/data
CONFIG_FILE=/config/settings.conf
CONFIG_LINK=/config/.MakeMKV
DEFAULTS_FILE=/defaults/settings.conf
NOCORE_PROFILE=/config/nocore.mmcp.xml
DATA_NOCORE_PROFILE=/config/data/nocore.mmcp.xml
DEFAULT_NOCORE_PROFILE=/defaults/nocore.mmcp.xml
DATA_GUISERVER_PROFILE=/config/data/guiserver-direct.mmcp.xml
DEFAULT_GUISERVER_PROFILE=/defaults/guiserver-direct.mmcp.xml
CRON_LOG=/var/log/makemkv-beta-key.log

mkdir -p "$CONFIG_DIR" "$DATA_DIR"
if [ -n "${REMUX_TMP_DIR:-}" ]; then
    mkdir -p "$REMUX_TMP_DIR" || echo "WARNING: failed to prepare optional REMUX_TMP_DIR: $REMUX_TMP_DIR" >&2
fi

if [ ! -s "$CONFIG_FILE" ]; then
    cp "$DEFAULTS_FILE" "$CONFIG_FILE"
fi

if [ ! -s "$NOCORE_PROFILE" ]; then
    cp "$DEFAULT_NOCORE_PROFILE" "$NOCORE_PROFILE"
fi

if [ ! -s "$DATA_NOCORE_PROFILE" ]; then
    cp "$DEFAULT_NOCORE_PROFILE" "$DATA_NOCORE_PROFILE"
fi

cp -f "$DEFAULT_GUISERVER_PROFILE" "$DATA_GUISERVER_PROFILE"

if [ -L "$CONFIG_LINK" ]; then
    if [ "$(readlink "$CONFIG_LINK")" != "$CONFIG_DIR" ]; then
        rm -f "$CONFIG_LINK"
        ln -s "$CONFIG_DIR" "$CONFIG_LINK"
    fi
elif [ -e "$CONFIG_LINK" ]; then
    rm -rf "$CONFIG_LINK"
    ln -s "$CONFIG_DIR" "$CONFIG_LINK"
else
    ln -s "$CONFIG_DIR" "$CONFIG_LINK"
fi

touch "$CRON_LOG"

PAID_KEY="$(printf '%s' "${MAKEMKV_PAID_KEY:-}" | tr -d '\r\n' | sed 's/^[[:space:]]*//;s/[[:space:]]*$//')"
if [ -n "$PAID_KEY" ]; then
    echo "Applying MakeMKV paid key..."
    if ! /opt/makemkv/bin/makemkv-update-beta-key "$CONFIG_FILE"; then
        echo "WARNING: failed to apply MakeMKV paid key at startup" >&2
    fi
    echo "MAKEMKV_PAID_KEY is set; skipping MakeMKV beta key cron."
else
    echo "Refreshing MakeMKV beta key..."
    if ! /opt/makemkv/bin/makemkv-update-beta-key "$CONFIG_FILE"; then
        echo "WARNING: failed to refresh MakeMKV beta key at startup" >&2
    fi
    cron
fi

exec /app/server
