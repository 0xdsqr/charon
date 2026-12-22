# sign.sh APP DIR puts a copy of APP in DIR, signed with a key that belongs to
# this Mac and is made the first time.
#
# macOS remembers what it was told to allow by an app's signature. One from
# the Nix store has none to speak of, so each new build would have to be
# allowed again by someone at the Mac. Signed with the same key every time, it
# is allowed once.
set -eu
umask 022
src=$1
dir=$2
app=$dir/Charon.app
keys=$dir/keys
chain=$keys/charon.keychain-db

if [ "$(cat "$dir/source" 2>/dev/null)" = "$src" ] && /usr/bin/codesign --verify "$app" 2>/dev/null; then
  exit 0
fi
echo "signing Charon for this Mac..." >&2
mkdir -p "$dir"

# The password guards nothing: that only root can read the directory does.
if [ ! -e "$keys/done" ]; then
  rm -rf "$keys"
  mkdir -m 700 "$keys"
  (
    umask 077
    cd "$keys"
    /usr/bin/openssl req -x509 -newkey rsa:2048 -nodes -days 7300 -subj "/CN=Charon on this Mac" \
      -addext "keyUsage=critical,digitalSignature" \
      -addext "extendedKeyUsage=critical,codeSigning" \
      -addext "basicConstraints=critical,CA:false" \
      -keyout key.pem -out cert.pem 2>/dev/null
    /usr/bin/openssl pkcs12 -export -inkey key.pem -in cert.pem -out both.p12 -passout pass:charon
    /usr/bin/security create-keychain -p charon "$chain"
    /usr/bin/security set-keychain-settings "$chain"
    /usr/bin/security unlock-keychain -p charon "$chain"
    /usr/bin/security import both.p12 -k "$chain" -P charon -T /usr/bin/codesign >/dev/null
    /usr/bin/security set-key-partition-list -S apple-tool:,apple: -s -k charon "$chain" >/dev/null
    rm key.pem both.p12
    touch done
  )
fi

new=$dir/new
rm -rf "$new"
mkdir "$new"
cp -R "$src" "$new/Charon.app"
chmod -R u+w "$new"
/usr/bin/security unlock-keychain -p charon "$chain"
hash=$(/usr/bin/openssl x509 -in "$keys/cert.pem" -noout -fingerprint -sha1 | sed 's/.*=//; s/://g')
# Before macOS 27, codesign only finds keys in the keychains on the user's list.
# Give it a home of its own to keep that list in, and leave the real one be.
mkdir -p "$keys/home/Library/Preferences"
export HOME="$keys/home"
/usr/bin/security list-keychains -d user -s "$chain"
if ! said=$(/usr/bin/codesign --force --timestamp=none --sign "$hash" --keychain "$chain" "$new/Charon.app" 2>&1); then
  printf '%s\n' "$said" >&2
  exit 1
fi
/usr/bin/codesign --verify "$new/Charon.app"
rm -rf "$app"
mv "$new/Charon.app" "$app"
rmdir "$new"
printf '%s\n' "$src" >"$dir/source"
