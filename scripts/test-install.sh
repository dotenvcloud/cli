#!/usr/bin/env bash
#
# Integration tests for scripts/install.sh against the real latest release.
# Needs network access. Set COSIGN_BIN_DIR to a directory containing cosign
# to also exercise signature verification.

set -euo pipefail

SCRIPT="$(cd "$(dirname "$0")" && pwd)/install.sh"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

REAL_CURL="$(command -v curl)"
BASE_PATH="/usr/bin:/bin:/usr/sbin:/sbin"
failures=0

pass() { echo "PASS: $1"; }
fail() {
    echo "FAIL: $1"
    failures=$((failures + 1))
}

# A curl wrapper that can tamper with checksums.txt, break the archive URL,
# fail the first checksums.txt download with a network error, answer GitHub
# API calls with 403 or a fixed tag, break the latest-release redirect, and record GitHub
# API calls and whether an Authorization header was passed. The test token is never sent;
# a real GITHUB_TOKEN is passed through.
make_curl_shim() {
    local dir="$1"
    mkdir -p "$dir"
    cat > "$dir/curl" <<EOF
#!/usr/bin/env bash
args=()
out=""
url=""
prev=""
for a in "\$@"; do
    if [ "\$prev" = "-H" ] && [[ "\$a" == Authorization:* ]]; then
        echo auth >> "$dir/auth.log"
        if [ "\$a" = "Authorization: Bearer test-token" ]; then
            a="Accept: application/json"
        fi
    fi
    if [ "\${SHIM_NO_REDIRECT:-}" = 1 ] && [ "\$a" = "https://github.com/dotenvcloud/cli/releases/latest" ]; then
        a="\${a}-missing"
    fi
    if [ "\${SHIM_BREAK_ARCHIVE:-}" = 1 ] && [[ "\$a" == https://github.com/*.tar.gz ]]; then
        a="\${a%.tar.gz}.missing.tar.gz"
    fi
    [ "\$prev" = "-o" ] && out="\$a"
    [[ "\$a" == https://* ]] && url="\$a"
    args+=("\$a")
    prev="\$a"
done
if [[ "\$url" == https://api.github.com/* ]]; then
    echo "\$url" >> "$dir/api.log"
    if [ "\${SHIM_API_403:-}" = 1 ]; then
        [ -n "\$out" ] && echo '{"message":"API rate limit exceeded"}' > "\$out"
        printf 403
        exit 0
    fi
    if [ -n "\${SHIM_API_TAG:-}" ]; then
        [ -n "\$out" ] && printf '{\n  "tag_name": "%s"\n}\n' "\$SHIM_API_TAG" > "\$out"
        printf 200
        exit 0
    fi
fi
if [ "\${SHIM_FLAKY_CHECKSUMS:-}" = 1 ] && [[ "\$out" == */checksums.txt ]] && [ ! -e "$dir/flaky.done" ]; then
    touch "$dir/flaky.done"
    echo "curl: (35) Recv failure: Operation timed out" >&2
    exit 35
fi
"$REAL_CURL" "\${args[@]}"
status=\$?
if [ "\${SHIM_TAMPER_CHECKSUMS:-}" = 1 ] && [[ "\$out" == */checksums.txt ]]; then
    echo "\$url" >> "$dir/tamper-urls.log"
    awk '{ c = substr(\$0, 1, 1); print (c == "0" ? "1" : "0") substr(\$0, 2) }' "\$out" > "\$out.tmp"
    awk 'NR == FNR { before[FNR] = \$0; next } \$0 != before[FNR] { print \$2 }' "\$out" "\$out.tmp" >> "$dir/tampered-files.log"
    mv "\$out.tmp" "\$out"
fi
exit \$status
EOF
    chmod +x "$dir/curl"
}

# A cosign wrapper that cannot reach Sigstore.
make_offline_cosign_shim() {
    local dir="$1" real="$2"
    mkdir -p "$dir"
    cat > "$dir/cosign" <<EOF
#!/usr/bin/env bash
HTTPS_PROXY=http://127.0.0.1:9 HTTP_PROXY=http://127.0.0.1:9 exec "$real/cosign" "\$@"
EOF
    chmod +x "$dir/cosign"
}

make_uname_shim() {
    local dir="$1" sys="$2" machine="$3"
    mkdir -p "$dir"
    cat > "$dir/uname" <<EOF
#!/usr/bin/env bash
case "\$1" in
    -s) echo "$sys" ;;
    -m) echo "$machine" ;;
    *) /usr/bin/uname "\$@" ;;
esac
EOF
    chmod +x "$dir/uname"
}

run_install() {
    local name="$1" path="$2"
    shift 2
    local home="$WORK/$name/home"
    mkdir -p "$home"
    set +e
    HOME="$home" PATH="$path" bash "$SCRIPT" "$@" > "$WORK/$name/out.log" 2>&1
    echo $? > "$WORK/$name/status"
    set -e
}

status_of() { cat "$WORK/$1/status"; }
log_of() { cat "$WORK/$1/out.log"; }

# Check that the wrapper tampered with the checksums.txt of the tag the
# installer resolved, and, when given, with the line of that archive.
tamper_applied() {
    local name="$1" archive="${2:-}" tag
    tag=$(log_of "$name" | sed -n 's/.*Resolved tag: \([^ ]*\) .*/\1/p' | head -1)
    if [ -z "$tag" ] || ! grep -qF "/releases/download/$tag/checksums.txt" "$shim/tamper-urls.log" 2>/dev/null; then
        echo "tamper not applied: checksums.txt for tag '$tag' was not tampered"
        return 1
    fi
    if [ ! -s "$shim/tampered-files.log" ]; then
        echo "tamper not applied: no checksums.txt line changed"
        return 1
    fi
    if [ -n "$archive" ] && ! grep -qxF "$archive" "$shim/tampered-files.log"; then
        echo "tamper not applied: the line for $archive did not change"
        return 1
    fi
}

downloaded_archive() {
    log_of "$1" | sed -n 's#.*Downloading from .*/\([^/]*\)\.\.\.$#\1#p' | head -1
}

reset_tamper_logs() { rm -f "$shim/tamper-urls.log" "$shim/tampered-files.log"; }

shim="$WORK/shim"
make_curl_shim "$shim"

# 1. A clean install verifies the checksum and installs a working binary.
prefix="$WORK/clean/prefix"
run_install clean "$shim:$BASE_PATH" --prefix "$prefix"
if [ "$(status_of clean)" = 0 ] && "$prefix/bin/dotenv" version | grep -q '^DotEnv CLI '; then
    pass "clean install"
else
    fail "clean install"; log_of clean
fi
if log_of clean | grep -q 'Checksum verified'; then pass "checksum reported"; else fail "checksum reported"; log_of clean; fi
if log_of clean | grep -q 'skipping signature verification'; then
    pass "missing cosign reported"
else
    fail "missing cosign reported"; log_of clean
fi

# 2. A tampered checksums.txt aborts and installs nothing.
prefix="$WORK/tampered/prefix"
reset_tamper_logs
SHIM_TAMPER_CHECKSUMS=1 run_install tampered "$shim:$BASE_PATH" --prefix "$prefix"
if tamper_applied tampered "$(downloaded_archive tampered)" \
    && [ "$(status_of tampered)" != 0 ] && [ ! -e "$prefix/bin/dotenv" ] \
    && log_of tampered | grep -qi 'checksum mismatch'; then
    pass "tampered checksum aborts"
else
    fail "tampered checksum aborts"; log_of tampered
fi

# 3. A missing archive fails with a clear download error.
prefix="$WORK/missing/prefix"
SHIM_BREAK_ARCHIVE=1 run_install missing "$shim:$BASE_PATH" --prefix "$prefix"
if [ "$(status_of missing)" != 0 ] && [ ! -e "$prefix/bin/dotenv" ] && log_of missing | grep -q 'Failed to download'; then
    pass "missing archive reports a download error"
else
    fail "missing archive reports a download error"; log_of missing
fi

# 4. GITHUB_TOKEN is sent when the installer falls back to the GitHub API.
rm -f "$shim/auth.log"
SHIM_NO_REDIRECT=1 GITHUB_TOKEN=test-token run_install token "$shim:$BASE_PATH" --dry-run
if [ "$(status_of token)" = 0 ] && [ -s "$shim/auth.log" ]; then
    pass "GITHUB_TOKEN sent"
else
    fail "GITHUB_TOKEN sent"; log_of token
fi

# 5. 386 machines resolve the 386 asset.
make_uname_shim "$WORK/i686" Linux i686
run_install i686 "$WORK/i686:$shim:$BASE_PATH" --dry-run
if [ "$(status_of i686)" = 0 ] && log_of i686 | grep -q '_linux_386.tar.gz'; then
    pass "386 resolves the 386 asset"
else
    fail "386 resolves the 386 asset"; log_of i686
fi

# 6. A network error on a download is retried.
rm -f "$shim/flaky.done"
prefix="$WORK/flaky/prefix"
SHIM_FLAKY_CHECKSUMS=1 run_install flaky "$shim:$BASE_PATH" --prefix "$prefix"
if [ "$(status_of flaky)" = 0 ] && [ -x "$prefix/bin/dotenv" ] && log_of flaky | grep -q 'retrying'; then
    pass "network error on download is retried"
else
    fail "network error on download is retried"; log_of flaky
fi

# 7. A rate-limited GitHub API does not stop an install.
rm -f "$shim/api.log"
prefix="$WORK/api-403/prefix"
SHIM_API_403=1 run_install api-403 "$shim:$BASE_PATH" --prefix "$prefix"
if [ "$(status_of api-403)" = 0 ] && [ -x "$prefix/bin/dotenv" ] && [ ! -s "$shim/api.log" ]; then
    pass "latest release installs without the GitHub API"
else
    fail "latest release installs without the GitHub API"; log_of api-403; cat "$shim/api.log" 2>/dev/null || true
fi

rm -f "$shim/api.log"
prefix="$WORK/nightly-403/prefix"
SHIM_API_403=1 run_install nightly-403 "$shim:$BASE_PATH" --nightly --prefix "$prefix"
if [ "$(status_of nightly-403)" = 0 ] && "$prefix/bin/dotenv" version | grep -q 'nightly' && [ ! -s "$shim/api.log" ]; then
    pass "nightly installs without the GitHub API"
else
    fail "nightly installs without the GitHub API"; log_of nightly-403; cat "$shim/api.log" 2>/dev/null || true
fi

# 8. When the redirect fails, the GitHub API is the fallback.
rm -f "$shim/api.log"
SHIM_NO_REDIRECT=1 SHIM_API_TAG=v9.9.9 run_install fallback "$shim:$BASE_PATH" --dry-run
if [ "$(status_of fallback)" = 0 ] && [ -s "$shim/api.log" ] && log_of fallback | grep -qF 'Resolved tag: v9.9.9 (real)'; then
    pass "GitHub API fallback resolves the latest release"
else
    fail "GitHub API fallback resolves the latest release"; log_of fallback
fi

prefix="$WORK/no-source/prefix"
SHIM_NO_REDIRECT=1 SHIM_API_403=1 run_install no-source "$shim:$BASE_PATH" --prefix "$prefix"
if [ "$(status_of no-source)" != 0 ] && [ ! -e "$prefix/bin/dotenv" ] \
    && log_of no-source | grep -q 'rate-limited' && log_of no-source | grep -q 'Failed to get latest version'; then
    pass "no release source fails with a clear message"
else
    fail "no release source fails with a clear message"; log_of no-source
fi

# 9. Another dotenv earlier on PATH is reported, and only then.
fakebin="$WORK/fakebin"
mkdir -p "$fakebin"
printf '#!/bin/sh\necho "not the DotEnv CLI"\n' > "$fakebin/dotenv"
chmod +x "$fakebin/dotenv"
prefix="$WORK/shadowed/prefix"
run_install shadowed "$fakebin:$shim:$BASE_PATH:$prefix/bin" --prefix "$prefix"
if [ "$(status_of shadowed)" = 0 ] && [ -x "$prefix/bin/dotenv" ] \
    && log_of shadowed | grep -qF "Another \`dotenv\` ($fakebin/dotenv) comes first on your PATH" \
    && log_of shadowed | grep -qF 'https://dotenv.cloud/documentation/cli/troubleshooting#content-dotenv-runs-the-ruby-dotenv-gem'; then
    pass "shadowing dotenv is reported"
else
    fail "shadowing dotenv is reported"; log_of shadowed
fi

prefix="$WORK/first/prefix"
run_install first "$prefix/bin:$fakebin:$shim:$BASE_PATH" --prefix "$prefix"
if [ "$(status_of first)" = 0 ] && log_of first | grep -q 'Installation successful' \
    && ! log_of first | grep -q 'comes first on your PATH'; then
    pass "no shadow warning when the CLI comes first"
else
    fail "no shadow warning when the CLI comes first"; log_of first
fi

# 10. The footer points at the CLI installation docs.
if log_of clean | grep -q 'https://dotenv.cloud/documentation/cli/installation'; then
    pass "documentation link"
else
    fail "documentation link"; log_of clean
fi

# 11. With cosign available, the signature is verified, tampering fails with
#    cosign's output shown, and an unreachable Sigstore fails closed.
if [ -n "${COSIGN_BIN_DIR:-}" ]; then
    prefix="$WORK/signed/prefix"
    run_install signed "$shim:$COSIGN_BIN_DIR:$BASE_PATH" --prefix "$prefix"
    if [ "$(status_of signed)" = 0 ] && log_of signed | grep -q 'Signature verified' && [ -x "$prefix/bin/dotenv" ]; then
        pass "signature verified"
    else
        fail "signature verified"; log_of signed
    fi

    prefix="$WORK/signed-tampered/prefix"
    reset_tamper_logs
    SHIM_TAMPER_CHECKSUMS=1 run_install signed-tampered "$shim:$COSIGN_BIN_DIR:$BASE_PATH" --prefix "$prefix"
    if tamper_applied signed-tampered \
        && [ "$(status_of signed-tampered)" != 0 ] && [ ! -e "$prefix/bin/dotenv" ] \
        && log_of signed-tampered | grep -q 'does not match its signature' \
        && log_of signed-tampered | grep -q 'invalid signature'; then
        pass "tampered checksums fail signature verification"
    else
        fail "tampered checksums fail signature verification"; log_of signed-tampered
    fi

    make_offline_cosign_shim "$WORK/offline-cosign" "$COSIGN_BIN_DIR"
    prefix="$WORK/sigstore-down/prefix"
    run_install sigstore-down "$shim:$WORK/offline-cosign:$BASE_PATH" --prefix "$prefix"
    if [ "$(status_of sigstore-down)" != 0 ] && [ ! -e "$prefix/bin/dotenv" ] \
        && log_of sigstore-down | grep -q 'Could not reach Sigstore'; then
        pass "unreachable Sigstore fails closed with a clear message"
    else
        fail "unreachable Sigstore fails closed with a clear message"; log_of sigstore-down
    fi
else
    echo "SKIP: cosign cases (COSIGN_BIN_DIR not set)"
fi

if [ "$failures" -gt 0 ]; then
    echo "$failures test(s) failed"
    exit 1
fi
echo "All install script tests passed"
