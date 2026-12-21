package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/colinmarc/hdfs/v2/hadoopconf"
)

func testViewfsConf() hadoopconf.HadoopConf {
	return hadoopconf.HadoopConf{
		"fs.defaultFS":                         "viewfs://cluster",
		"fs.viewfs.mounttable.cluster.link./user": "hdfs://ns1/user-target",
		"fs.viewfs.mounttable.cluster.link./data": "hdfs://ns2/data",
		"fs.viewfs.mounttable.cluster.linkFallback": "hdfs://ns1/",
		"fs.viewfs.mounttable.cluster.homedir": "userhome",
	}
}

func TestNormalizePathsViewfsDefaultFS(t *testing.T) {
	conf := testViewfsConf()
	conf["fs.viewfs.mounttable.cluster.homedir"] = "/user"
	userFn := func() (string, error) { return "alice", nil }

	paths, nn, err := normalizePathsWithConf([]string{""}, conf, userFn)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if nn != "ns1" || len(paths) != 1 || paths[0] != "/user-target/alice" {
		t.Fatalf("got (%v, %q), want ([/user-target/alice], %q)", paths, nn, "ns1")
	}

	paths, nn, err = normalizePathsWithConf([]string{"relative/file.txt"}, conf, userFn)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if nn != "ns1" || len(paths) != 1 || paths[0] != "/user-target/alice/relative/file.txt" {
		t.Fatalf("got (%v, %q), want ([/user-target/alice/relative/file.txt], %q)", paths, nn, "ns1")
	}

	paths, nn, err = normalizePathsWithConf([]string{"/data/events"}, conf, userFn)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if nn != "ns2" || len(paths) != 1 || paths[0] != "/data/events" {
		t.Fatalf("got (%v, %q), want ([/data/events], %q)", paths, nn, "ns2")
	}
}

func TestNormalizePathsViewfsConflicts(t *testing.T) {
	userFn := func() (string, error) { return "alice", nil }

	t.Run("two viewfs paths on different nameservices", func(t *testing.T) {
		conf := testViewfsConf()
		conf["fs.viewfs.mounttable.cluster.homedir"] = "/user"
		_, _, err := normalizePathsWithConf([]string{"/user/a", "/data/b"}, conf, userFn)
		if !errors.Is(err, errMultipleNamenodeUrls) {
			t.Fatalf("got err=%v, want errMultipleNamenodeUrls", err)
		}
	})

	t.Run("hdfs defaultFS bare path mixed with viewfs path on other nameservice", func(t *testing.T) {
		conf := hadoopconf.HadoopConf{
			"fs.defaultFS":                        "hdfs://ns1",
			"fs.viewfs.mounttable.mt.link./data": "hdfs://ns2/data",
		}
		_, _, err := normalizePathsWithConf([]string{"viewfs://mt/data/a", "/foo"}, conf, userFn)
		if !errors.Is(err, errMultipleNamenodeUrls) {
			t.Fatalf("got err=%v, want errMultipleNamenodeUrls", err)
		}

		// Reverse order must also fail.
		_, _, err = normalizePathsWithConf([]string{"/foo", "viewfs://mt/data/a"}, conf, userFn)
		if !errors.Is(err, errMultipleNamenodeUrls) {
			t.Fatalf("got err=%v, want errMultipleNamenodeUrls", err)
		}
	})
}

func TestUserDirWithConfRespectsTargetNameservice(t *testing.T) {
	conf := hadoopconf.HadoopConf{
		"fs.defaultFS":                           "viewfs://cluster",
		"fs.viewfs.mounttable.cluster.link./user": "hdfs://ns1/user-target",
		"fs.viewfs.mounttable.cluster.link./data": "hdfs://ns2/data",
		"fs.viewfs.mounttable.cluster.homedir":    "/user",
	}

	if got := userDirWithConf("alice", conf, "ns1"); got != "/user-target/alice" {
		t.Errorf("ns1 userDir = %q, want /user-target/alice", got)
	}
	// On ns2, /user maps to ns1, so trash/home on ns2 must fall back to HDFS home.
	if got := userDirWithConf("alice", conf, "ns2"); got != "/user/alice" {
		t.Errorf("ns2 userDir = %q, want /user/alice", got)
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
