#!/usr/bin/env bash
set -Eeuo pipefail

repository_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repository_root"

required_files=(
  pki/root-ca.crt
  pki/intermediate-ca.crt
  pki/intermediate-ca-key
  pki/intermediate-ca-password
  pki/x5c-root-ca.crt
  step-ca/config/jwk-provisioner-public.json
  step-ca/config/jwk-provisioner-encrypted-key.txt
  step-ca/config/jwk-provisioner-password.txt
)

for file in "${required_files[@]}"; do
  if [[ ! -f "$file" ]]; then
    echo "missing required file: $file" >&2
    exit 1
  fi
done

openssl verify -CAfile pki/root-ca.crt pki/root-ca.crt
openssl verify -CAfile pki/root-ca.crt pki/intermediate-ca.crt
openssl verify -CAfile pki/x5c-root-ca.crt pki/x5c-root-ca.crt

key_public="$(
  openssl pkey \
    -in pki/intermediate-ca-key \
    -passin file:pki/intermediate-ca-password \
    -pubout -outform DER 2>/dev/null |
    openssl dgst -sha256
)"
cert_public="$(
  openssl x509 -in pki/intermediate-ca.crt -pubkey -noout |
    openssl pkey -pubin -outform DER 2>/dev/null |
    openssl dgst -sha256
)"
if [[ "$key_public" != "$cert_public" ]]; then
  echo "intermediate certificate and private key do not match" >&2
  exit 1
fi

jq -e '
  (.kty == "EC") and
  (.crv == "P-256") and
  (.kid | type == "string" and length > 0) and
  (has("d") | not)
' step-ca/config/jwk-provisioner-public.json >/dev/null

awk -F. 'NF != 5 || $1 == "" || $2 == "" || $3 == "" || $4 == "" || $5 == "" { exit 1 }' \
  step-ca/config/jwk-provisioner-encrypted-key.txt
[[ -s step-ca/config/jwk-provisioner-password.txt ]]

echo "PKI artifacts are valid."
