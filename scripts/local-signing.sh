#!/bin/bash
set -euo pipefail
umask 077
name='Shihen Local Code Signing'
keychain=$(security login-keychain | sed 's/^[[:space:]]*"//;s/"$//')
identity() {
    security find-identity -v -p codesigning "$keychain" |
        awk -F '"' -v name="$name" '$2 == name {split($1, fields, " "); print fields[2]}'
}
hash=$(identity)
if [[ -z "$hash" ]]; then
    dir=$(mktemp -d .tmp/signing.XXXXXX)
    # Never retain a second copy of the signing key outside the keychain.
    trap 'rm -f "$dir/key.pem" "$dir/key.p12"; mv "$dir" .tmp/trash/' EXIT
    mkdir -p .tmp/trash
    if ! security find-certificate -c "$name" -p "$keychain" > "$dir/cert.pem" 2>/dev/null; then
        /usr/bin/openssl req -x509 -newkey rsa:3072 -sha256 -days 3650 -nodes \
            -subj "/CN=$name/" -addext 'keyUsage=critical,digitalSignature' \
            -addext 'extendedKeyUsage=codeSigning' -addext 'basicConstraints=critical,CA:FALSE' \
            -keyout "$dir/key.pem" -out "$dir/cert.pem" >&2
        password=$(/usr/bin/openssl rand -hex 32)
        /usr/bin/openssl pkcs12 -export -inkey "$dir/key.pem" -in "$dir/cert.pem" \
            -name "$name" -out "$dir/key.p12" -passout "pass:$password"
        security import "$dir/key.p12" -k "$keychain" -P "$password" -T /usr/bin/codesign >&2
        unset password
        rm -f "$dir/key.pem" "$dir/key.p12"
    fi
    security add-trusted-cert -r trustRoot -p codeSign -k "$keychain" "$dir/cert.pem" >&2
    hash=$(identity)
fi
if [[ ! "$hash" =~ ^[0-9A-Fa-f]{40}$ ]]; then
    echo "Expected one valid $name identity in the login keychain." >&2
    exit 1
fi
echo "$hash"
