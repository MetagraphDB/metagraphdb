#!/bin/sh
# Generate credentials once per deployment. Never replace an existing identity.
set -eu
cd "$(dirname "$0")/.."
umask 077
dir=.metagraphdb
if [ -e "$dir" ] || [ -L "$dir" ]; then
    echo "$dir already exists. Reuse its credentials or restore the directory from backup." >&2
    exit 1
fi
command -v openssl >/dev/null || { echo "OpenSSL is required." >&2; exit 1; }
mkdir "$dir"
openssl rand -hex 32 > "$dir/admin-password"
openssl req -x509 -newkey rsa:3072 -nodes -days 365 -sha256 \
    -subj '/CN=metagraphdb' -addext 'subjectAltName=DNS:metagraphdb' \
    -addext 'basicConstraints=critical,CA:FALSE' -addext 'extendedKeyUsage=serverAuth' \
    -keyout "$dir/server.key" -out "$dir/server.crt"
# Compose bind-mounts individual files with their host permissions. Only the
# host owner can traverse the directory. Containers run as UID 65532.
chmod 0444 "$dir/admin-password" "$dir/server.key" "$dir/server.crt"
echo "Created credentials in $dir. Store the initial admin password in a password manager."
