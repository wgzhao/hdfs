#!/usr/bin/env bats

load helper

setup() {
  SHIM_DIR="$(mktemp -d)"
}

teardown() {
  rm -rf "$SHIM_DIR"
}

@test "shim install, status, invocation and uninstall" {
  run $HDFS shim install --dir "$SHIM_DIR"
  assert_success
  assert_match "installed shim:" "$output"

  run $HDFS shim status --dir "$SHIM_DIR"
  assert_success
  assert_match "\(installed\)" "$output"

  run "$SHIM_DIR/hdfs" --version
  assert_success
  assert_match "^hdfs-go version " "$output"

  run $HDFS shim uninstall --dir "$SHIM_DIR"
  assert_success
  assert_match "removed shim:" "$output"
  [ ! -e "$SHIM_DIR/hdfs" ]
}

@test "shim install refuses to overwrite existing file without --force" {
  echo "existing" > "$SHIM_DIR/hdfs"

  run $HDFS shim install --dir "$SHIM_DIR"
  assert_failure
  assert_match "not managed by hdfs-go" "$output"

  run $HDFS shim install --force --dir "$SHIM_DIR"
  assert_success
  [ -L "$SHIM_DIR/hdfs" ]
}
