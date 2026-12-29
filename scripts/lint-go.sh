#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT=$(git rev-parse --show-toplevel)
cd "$REPO_ROOT"

FIX=0
JOBS="${LINT_JOBS:-8}"
TARGET_PKGS=()

while (($# > 0)); do
  case "$1" in
    --fix)
      FIX=1
      shift
      ;;
    -j|--jobs)
      JOBS="$2"
      shift 2
      ;;
    -j*)
      JOBS="${1#-j}"
      shift
      ;;
    -h|--help)
      echo "Usage: $0 [--fix] [-j N] [package-patterns...]"
      exit 0
      ;;
    *)
      TARGET_PKGS+=("$1")
      shift
      ;;
  esac
done

BIN_DIR="$REPO_ROOT/.gocache/lint-bin"
mkdir -p "$BIN_DIR"

build_tools() {
  go build -C "$REPO_ROOT/tools/lint" -o "$BIN_DIR/bbvet" .
  go build -C "$REPO_ROOT/tools/lint" -o "$BIN_DIR/" \
    golang.org/x/tools/cmd/goimports \
    honnef.co/go/tools/cmd/staticcheck
}

if command -v flock >/dev/null 2>&1; then
  exec 9>"$BIN_DIR/.build.lock"
  flock 9
  build_tools
  flock -u 9
else
  build_tools
fi

is_generated_pkg() {
  [[ "$1" == */backend/generated-go || "$1" == */backend/generated-go/* ]]
}

PKGS=()
GO_FILES=()

if ((${#TARGET_PKGS[@]} == 0)); then
  raw_pkgs=$(go list ./...)
  while IFS= read -r pkg; do
    [[ -z "$pkg" ]] && continue
    is_generated_pkg "$pkg" && continue
    PKGS+=("$pkg")
  done <<< "$raw_pkgs"

  raw_files=$(
    find . -name "*.go" \
      -not -path "./backend/generated-go/*" \
      -not -path "./tools/lint/testdata/*" \
      -not -path "./.git/*" \
      -not -path "./.worktrees/*" \
      | sort
  )
  while IFS= read -r file; do
    [[ -n "$file" ]] && GO_FILES+=("$file")
  done <<< "$raw_files"
else
  raw_pkgs=$(go list "${TARGET_PKGS[@]}")
  while IFS= read -r pkg; do
    [[ -z "$pkg" ]] && continue
    is_generated_pkg "$pkg" && continue
    PKGS+=("$pkg")
  done <<< "$raw_pkgs"

  raw_dirs=$(go list -f "{{.Dir}}" "${TARGET_PKGS[@]}")
  while IFS= read -r dir; do
    [[ -z "$dir" ]] && continue
    is_generated_pkg "$dir" && continue
    dir_files=$(find "$dir" -maxdepth 1 -name "*.go" | sort)
    while IFS= read -r file; do
      [[ -n "$file" ]] && GO_FILES+=("$file")
    done <<< "$dir_files"
  done <<< "$raw_dirs"
fi

if ((${#PKGS[@]} == 0)); then
  exit 0
fi

# Formatting and import grouping (goimports is a superset of gofmt).
if ((${#GO_FILES[@]} > 0)); then
  if ((FIX)); then
    printf "%s\0" "${GO_FILES[@]}" | xargs -0 "$BIN_DIR/goimports" -local github.com/bytebase/bytebase -w
  else
    unformatted=$(printf "%s\0" "${GO_FILES[@]}" | xargs -0 "$BIN_DIR/goimports" -local github.com/bytebase/bytebase -l)
    if [[ -n "$unformatted" ]]; then
      echo "Unformatted Go files (run ./scripts/lint-go.sh --fix):" >&2
      echo "$unformatted" >&2
      exit 1
    fi
  fi
fi

# Standard go vet (cached per package in GOCACHE).
go vet -p "$JOBS" -printf.funcs=common.Errorf "${PKGS[@]}"

# Custom unitchecker analyzers (cached per package in GOCACHE).
go vet -p "$JOBS" \
  -vettool="$BIN_DIR/bbvet" \
  -errcheck.exclude="$REPO_ROOT/tools/lint/errcheck-exclude.txt" \
  -exhaustive.e \
  "${PKGS[@]}"

# staticcheck (single IR pass with on-disk cache, includes U1000 unused).
GOMAXPROCS="$JOBS" GOMEMLIMIT="${STATICCHECK_MEMLIMIT:-3GiB}" \
  "$BIN_DIR/staticcheck" -checks="inherit,-SA1019" "${PKGS[@]}"
