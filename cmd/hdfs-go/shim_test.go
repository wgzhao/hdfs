package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestShimLifecycle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privileges on Windows")
	}

	root := t.TempDir()
	binDir := filepath.Join(root, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(binDir, binaryBaseName)
	if err := os.WriteFile(target, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	target = resolveShimPath(target)
	selfFn := func() (string, error) { return target, nil }

	shimDir := filepath.Join(root, "shims")
	linkPath := filepath.Join(shimDir, shimBaseName)

	// Initial status: not installed.
	var out, errOut bytes.Buffer
	if code := runShimWithIO([]string{"status", "--dir", shimDir}, &out, &errOut, selfFn); code != 0 {
		t.Fatalf("status exit=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "(not installed)") {
		t.Fatalf("expected not installed, got:\n%s", out.String())
	}

	// Install creates symlink and creates missing directory.
	out.Reset()
	errOut.Reset()
	if code := runShimWithIO([]string{"install", "--dir", shimDir}, &out, &errOut, selfFn); code != 0 {
		t.Fatalf("install exit=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "installed shim:") {
		t.Fatalf("unexpected install output: %s", out.String())
	}
	gotDest, err := os.Readlink(linkPath)
	if err != nil {
		t.Fatalf("readlink %s: %v", linkPath, err)
	}
	if gotDest != target {
		t.Fatalf("symlink target=%q want %q", gotDest, target)
	}

	// Idempotent re-install succeeds without --force.
	out.Reset()
	errOut.Reset()
	if code := runShimWithIO([]string{"install", "--dir", shimDir}, &out, &errOut, selfFn); code != 0 {
		t.Fatalf("re-install exit=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "shim already installed:") {
		t.Fatalf("expected already installed, got: %s", out.String())
	}

	// Status reports installed.
	out.Reset()
	errOut.Reset()
	if code := runShimWithIO([]string{"status", "--dir", shimDir}, &out, &errOut, selfFn); code != 0 {
		t.Fatalf("status exit=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "(installed)") {
		t.Fatalf("expected installed, got:\n%s", out.String())
	}

	// Uninstall removes managed symlink.
	out.Reset()
	errOut.Reset()
	if code := runShimWithIO([]string{"uninstall", "--dir", shimDir}, &out, &errOut, selfFn); code != 0 {
		t.Fatalf("uninstall exit=%d stderr=%s", code, errOut.String())
	}
	if _, err := os.Lstat(linkPath); !os.IsNotExist(err) {
		t.Fatalf("expected symlink removed, lstat err=%v", err)
	}

	// Uninstall is idempotent when already absent.
	out.Reset()
	errOut.Reset()
	if code := runShimWithIO([]string{"uninstall", "--dir", shimDir}, &out, &errOut, selfFn); code != 0 {
		t.Fatalf("second uninstall exit=%d stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "shim not installed:") {
		t.Fatalf("unexpected second uninstall output: %s", out.String())
	}
}

func TestShimConflictProtectionAndForce(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privileges on Windows")
	}

	root := t.TempDir()
	target := filepath.Join(root, binaryBaseName)
	if err := os.WriteFile(target, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	target = resolveShimPath(target)
	selfFn := func() (string, error) { return target, nil }

	// Pretend an official hdfs binary already exists in the same directory.
	existing := filepath.Join(root, shimBaseName)
	if err := os.WriteFile(existing, []byte("official hdfs"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Install without --force must refuse.
	var out, errOut bytes.Buffer
	if code := runShimWithIO([]string{"install"}, &out, &errOut, selfFn); code != 1 {
		t.Fatalf("expected exit 1 on conflict, got %d (stdout=%s stderr=%s)", code, out.String(), errOut.String())
	}
	if !strings.Contains(errOut.String(), "not managed by hdfs-go") {
		t.Fatalf("unexpected conflict stderr: %s", errOut.String())
	}

	// Uninstall must refuse to delete a regular file.
	out.Reset()
	errOut.Reset()
	if code := runShimWithIO([]string{"uninstall"}, &out, &errOut, selfFn); code != 1 {
		t.Fatalf("expected exit 1 on uninstall conflict, got %d", code)
	}
	if _, err := os.Lstat(existing); err != nil {
		t.Fatalf("existing file must remain untouched, err=%v", err)
	}

	// Status reports conflict.
	out.Reset()
	errOut.Reset()
	if code := runShimWithIO([]string{"status"}, &out, &errOut, selfFn); code != 0 {
		t.Fatalf("status exit=%d", code)
	}
	if !strings.Contains(out.String(), "(conflict:") {
		t.Fatalf("expected conflict in status, got:\n%s", out.String())
	}

	// Install with --force replaces it cleanly.
	out.Reset()
	errOut.Reset()
	if code := runShimWithIO([]string{"install", "--force"}, &out, &errOut, selfFn); code != 0 {
		t.Fatalf("force install exit=%d stderr=%s", code, errOut.String())
	}
	gotDest, err := os.Readlink(existing)
	if err != nil {
		t.Fatalf("readlink after force: %v", err)
	}
	if gotDest != target {
		t.Fatalf("got dest %q want %q", gotDest, target)
	}
}

func TestShimStaleSymlinkRepairAndCleanup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privileges on Windows")
	}

	root := t.TempDir()
	target := filepath.Join(root, binaryBaseName)
	if err := os.WriteFile(target, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	target = resolveShimPath(target)
	selfFn := func() (string, error) { return target, nil }

	staleLink := filepath.Join(root, shimBaseName)
	if err := os.Symlink(filepath.Join(root, "removed", binaryBaseName), staleLink); err != nil {
		t.Fatal(err)
	}

	// Status reports stale symlink.
	var out, errOut bytes.Buffer
	if code := runShimWithIO([]string{"status"}, &out, &errOut, selfFn); code != 0 {
		t.Fatalf("status exit=%d", code)
	}
	if !strings.Contains(out.String(), "stale symlink") {
		t.Fatalf("expected stale symlink in status, got:\n%s", out.String())
	}

	// Install repairs stale managed symlink without requiring --force.
	out.Reset()
	errOut.Reset()
	if code := runShimWithIO([]string{"install"}, &out, &errOut, selfFn); code != 0 {
		t.Fatalf("install repair exit=%d stderr=%s", code, errOut.String())
	}
	gotDest, err := os.Readlink(staleLink)
	if err != nil || gotDest != target {
		t.Fatalf("repaired symlink=%q err=%v want %q", gotDest, err, target)
	}
}

func TestShimArgumentValidation(t *testing.T) {
	selfFn := func() (string, error) { return "/tmp/hdfs-go", nil }
	var out, errOut bytes.Buffer

	if code := runShimWithIO(nil, &out, &errOut, selfFn); code != 2 {
		t.Fatalf("no args: exit=%d want 2", code)
	}
	if code := runShimWithIO([]string{"bogus"}, &out, &errOut, selfFn); code != 2 {
		t.Fatalf("unknown subcmd: exit=%d want 2", code)
	}
	if code := runShimWithIO([]string{"uninstall", "--force"}, &out, &errOut, selfFn); code != 2 {
		t.Fatalf("uninstall --force: exit=%d want 2", code)
	}
	out.Reset()
	if code := runShimWithIO([]string{"--help"}, &out, &errOut, selfFn); code != 0 {
		t.Fatalf("--help: exit=%d want 0", code)
	}
}
