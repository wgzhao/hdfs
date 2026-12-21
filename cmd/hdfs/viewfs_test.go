package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/colinmarc/hdfs/v2/hadoopconf"
)

func testViewfsConf() hadoopconf.HadoopConf {
	return hadoopconf.HadoopConf{
		"fs.defaultFS": "viewfs://cluster",
		"fs.viewfs.mounttable.cluster.link./user":   "hdfs://ns1/user-target",
		"fs.viewfs.mounttable.cluster.link./data":   "hdfs://ns2/data",
		"fs.viewfs.mounttable.cluster.linkFallback": "hdfs://ns1/",
		"fs.viewfs.mounttable.cluster.homedir":      "/user",
	}
}

func TestNormalizePathsViewfsDefaultFS(t *testing.T) {
	conf := testViewfsConf()
	userFn := func() (string, error) { return "alice", nil }

	paths, nn, mt, err := normalizePathsWithConf([]string{""}, conf, userFn)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if nn != "ns1" || mt != "cluster" || len(paths) != 1 || paths[0] != "/user-target/alice" {
		t.Fatalf("got (%v, %q, %q), want ([/user-target/alice], %q, %q)", paths, nn, mt, "ns1", "cluster")
	}

	paths, nn, mt, err = normalizePathsWithConf([]string{"relative/file.txt"}, conf, userFn)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if nn != "ns1" || mt != "cluster" || len(paths) != 1 || paths[0] != "/user-target/alice/relative/file.txt" {
		t.Fatalf("got (%v, %q, %q), want ([/user-target/alice/relative/file.txt], %q, %q)", paths, nn, mt, "ns1", "cluster")
	}

	paths, nn, mt, err = normalizePathsWithConf([]string{"/data/events"}, conf, userFn)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if nn != "ns2" || mt != "cluster" || len(paths) != 1 || paths[0] != "/data/events" {
		t.Fatalf("got (%v, %q, %q), want ([/data/events], %q, %q)", paths, nn, mt, "ns2", "cluster")
	}
}

func TestNormalizePathsViewfsConflicts(t *testing.T) {
	userFn := func() (string, error) { return "alice", nil }

	t.Run("two viewfs paths on different nameservices", func(t *testing.T) {
		conf := testViewfsConf()
		_, _, _, err := normalizePathsWithConf([]string{"/user/a", "/data/b"}, conf, userFn)
		if !errors.Is(err, errMultipleNamenodeUrls) {
			t.Fatalf("got err=%v, want errMultipleNamenodeUrls", err)
		}
	})

	t.Run("hdfs defaultFS bare path mixed with viewfs path on other nameservice", func(t *testing.T) {
		conf := hadoopconf.HadoopConf{
			"fs.defaultFS":                       "hdfs://ns1",
			"fs.viewfs.mounttable.mt.link./data": "hdfs://ns2/data",
		}
		_, _, _, err := normalizePathsWithConf([]string{"viewfs://mt/data/a", "/foo"}, conf, userFn)
		if !errors.Is(err, errMultipleNamenodeUrls) {
			t.Fatalf("got err=%v, want errMultipleNamenodeUrls", err)
		}

		// Reverse order must also fail.
		_, _, _, err = normalizePathsWithConf([]string{"/foo", "viewfs://mt/data/a"}, conf, userFn)
		if !errors.Is(err, errMultipleNamenodeUrls) {
			t.Fatalf("got err=%v, want errMultipleNamenodeUrls", err)
		}

		// Bare path mixed with explicit hdfs:// on another nameservice must also fail.
		_, _, _, err = normalizePathsWithConf([]string{"/foo", "hdfs://ns2/bar"}, conf, userFn)
		if !errors.Is(err, errMultipleNamenodeUrls) {
			t.Fatalf("got err=%v, want errMultipleNamenodeUrls", err)
		}
	})
}

func TestUserDirWithConfRespectsTargetNameserviceAndMountTable(t *testing.T) {
	conf := hadoopconf.HadoopConf{
		"fs.defaultFS": "viewfs://cluster",
		"fs.viewfs.mounttable.cluster.link./user": "hdfs://ns1/user-target",
		"fs.viewfs.mounttable.cluster.link./data": "hdfs://ns2/data",
		"fs.viewfs.mounttable.cluster.homedir":    "/user",
	}

	if got := userDirWithConf("alice", conf, "ns1", ""); got != "/user-target/alice" {
		t.Errorf("ns1 userDir = %q, want /user-target/alice", got)
	}
	// On ns2, /user maps to ns1, so trash/home on ns2 must fall back to HDFS home.
	if got := userDirWithConf("alice", conf, "ns2", ""); got != "/user/alice" {
		t.Errorf("ns2 userDir = %q, want /user/alice", got)
	}

	// Explicit viewfs://mt when fs.defaultFS is hdfs://ns1 must honor mt's homedir.
	explicitConf := hadoopconf.HadoopConf{
		"fs.defaultFS":                       "hdfs://ns1",
		"fs.viewfs.mounttable.mt.homedir":    "/home",
		"fs.viewfs.mounttable.mt.link./home": "hdfs://ns2/home-root",
	}
	if got := userDirWithConf("alice", explicitConf, "ns2", "mt"); got != "/home-root/alice" {
		t.Errorf("explicit mount table userDir = %q, want /home-root/alice", got)
	}
	if got := userDirWithConf("alice", explicitConf, "ns1", ""); got != "/user/alice" {
		t.Errorf("default hdfs userDir = %q, want /user/alice", got)
	}
}

func TestShortUserNameForOS(t *testing.T) {
	if got := shortUserNameForOS(`DOMAIN\alice`, "windows"); got != "alice" {
		t.Errorf("windows DOMAIN\\alice = %q, want alice", got)
	}
	if got := shortUserNameForOS("alice/nn.example.com@EXAMPLE.COM", "linux"); got != "alice" {
		t.Errorf("kerberos principal = %q, want alice", got)
	}
}

func TestResolveNamenodeAddressesRejectsViewfs(t *testing.T) {
	for _, target := range []string{"viewfs://cluster", "VIEWFS:///"} {
		_, err := resolveNamenodeAddresses(hadoopconf.HadoopConf{}, target)
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "viewfs") {
			t.Errorf("resolveNamenodeAddresses(%q) = %v, want viewfs error", target, err)
		}
	}
}
