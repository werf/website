#!/bin/bash

set -euo pipefail

cd "$(dirname "$0")/../.."

tmp_dir="$(mktemp -d)"
trap 'rm -rf "$tmp_dir"' EXIT

fail() {
  echo "FAIL: $1" >&2
  exit 1
}

# install.sh runs main when it is loaded, so load only the functions under test.
for fn in get_free_range get_used_subid_ranges; do
  fn_source="$(sed -n "/^$fn() {\$/,/^}\$/p" install.sh)"
  [[ -n $fn_source ]] || fail "$fn is not found in install.sh"
  eval "$fn_source"
done

# check_free_range <case> <subuid content> <subgid content> <expected range>
check_free_range() {
  printf '%b' "$2" >"$tmp_dir/subuid"
  printf '%b' "$3" >"$tmp_dir/subgid"

  local actual
  actual="$(get_free_range "$tmp_dir/subuid" "$tmp_dir/subgid")"
  [[ $actual == "$4" ]] || fail "$1: expected $4, got $actual"
}

check_free_range "no ranges" "" "" "100000:65536"
check_free_range "after the last range" "a:100000:65536\n" "a:100000:65536\n" "165536:65536"
check_free_range "gap between ranges" "a:100000:65536\nb:300000:65536\n" "a:100000:65536\n" "165536:65536"
check_free_range "adjacent ranges" "a:100000:65536\nb:165536:65536\n" "a:100000:65536\n" "231072:65536"
check_free_range "range inside a previous one" "a:100000:1000000\n" "a:100000:65536\n" "1100000:65536"
check_free_range "blank line" "a:100000:65536\n\n" "a:100000:65536\n" "165536:65536"
check_free_range "only blank lines" "\n\n" "" "100000:65536"
check_free_range "malformed lines" "a\na:100000\na:x:65536\na:08:65536\na:0x:65536\n" "" "100000:65536"
check_free_range "no trailing newline" "a:100000:65536" "" "165536:65536"
check_free_range "hexadecimal start" "a:0x186a0:65536\n" "" "165536:65536"
check_free_range "hexadecimal count" "a:100000:0X10000\n" "" "165536:65536"
check_free_range "octal start and count" "a:0303240:0200000\n" "" "165536:65536"
check_free_range "ranges sorted by value" "a:0303240:65536\nb:300000:65536\n" "c:0x2dc6c0:65536\n" "165536:65536"

echo "OK: install.sh picks a free subuid/subgid range"
