package hadoopconf

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDefaultFS(t *testing.T) {
	tests := []struct {
		name      string
		conf      HadoopConf
		wantSch   string
		wantAuth  string
	}{
		{"empty", HadoopConf{}, "", ""},
		{"hdfs", HadoopConf{"fs.defaultFS": "hdfs://ns1"}, "hdfs", "ns1"},
		{"hdfs uppercase", HadoopConf{"fs.defaultFS": "HDFS://nn1:8020"}, "hdfs", "nn1:8020"},
		{"deprecated default name", HadoopConf{"fs.default.name": "hdfs://nn2:8020"}, "hdfs", "nn2:8020"},
		{"viewfs named mount table", HadoopConf{"fs.defaultFS": "viewfs://cluster"}, "viewfs", "cluster"},
		{"viewfs default mount table", HadoopConf{"fs.defaultFS": "viewfs:///"}, "viewfs", "default"},
		{"viewfs uppercase", HadoopConf{"fs.defaultFS": "VIEWFS://mycluster/"}, "viewfs", "mycluster"},
		{"non-hdfs scheme", HadoopConf{"fs.defaultFS": "s3a://bucket"}, "s3a", "bucket"},
		{"no scheme", HadoopConf{"fs.defaultFS": "nn1:8020"}, "", ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sch, auth := tc.conf.DefaultFS()
			assert.Equal(t, tc.wantSch, sch)
			assert.Equal(t, tc.wantAuth, auth)
		})
	}
}

func TestHomeDir(t *testing.T) {
	conf := HadoopConf{
		"dfs.user.home.dir.prefix":            "/hdfs-home",
		"fs.viewfs.mounttable.cluster.homedir": "/view-home",
	}

	assert.Equal(t, "/hdfs-home/alice", conf.HomeDir("", "alice"))
	assert.Equal(t, "/view-home/alice", conf.HomeDir("cluster", "alice"))
	assert.Equal(t, "/user/alice", conf.HomeDir("other", "alice"))
}

func TestResolveViewfsPath(t *testing.T) {
	conf := HadoopConf{
		"fs.viewfs.mounttable.cluster.link./user":       "hdfs://ns1/user-target",
		"fs.viewfs.mounttable.cluster.link./data/":      "hdfs://ns2/data-root",
		"fs.viewfs.mounttable.cluster.link./data/hot":   "hdfs://ns3/hot",
		"fs.viewfs.mounttable.cluster.linkFallback":     "hdfs://ns1/chroot",
		"fs.viewfs.mounttable.rootonly.link./":          "hdfs://ns-root/top",
		"fs.viewfs.mounttable.nofallback.link./user":    "hdfs://ns1/user",
		"fs.viewfs.mounttable.badscheme.link./obj":      "s3a://mybucket/prefix",
		"fs.viewfs.mounttable.badhost.link./empty":      "hdfs:///nohost",
		"fs.viewfs.mounttable.badfallback.linkFallback": "file:///tmp",
	}

	t.Run("longest prefix match", func(t *testing.T) {
		ns, p, err := conf.ResolveViewfsPath("cluster", "/data/hot/file.parquet")
		require.NoError(t, err)
		assert.Equal(t, "ns3", ns)
		assert.Equal(t, "/hot/file.parquet", p)
	})

	t.Run("trailing slash link key", func(t *testing.T) {
		ns, p, err := conf.ResolveViewfsPath("cluster", "/data/cold/a")
		require.NoError(t, err)
		assert.Equal(t, "ns2", ns)
		assert.Equal(t, "/data-root/cold/a", p)
	})

	t.Run("linkFallback acts as chroot", func(t *testing.T) {
		ns, p, err := conf.ResolveViewfsPath("cluster", "/other/dir")
		require.NoError(t, err)
		assert.Equal(t, "ns1", ns)
		assert.Equal(t, "/chroot/other/dir", p)
	})

	t.Run("root link./ matches both root and child paths", func(t *testing.T) {
		ns, p, err := conf.ResolveViewfsPath("rootonly", "/")
		require.NoError(t, err)
		assert.Equal(t, "ns-root", ns)
		assert.Equal(t, "/top", p)

		ns, p, err = conf.ResolveViewfsPath("rootonly", "/foo/bar")
		require.NoError(t, err)
		assert.Equal(t, "ns-root", ns)
		assert.Equal(t, "/top/foo/bar", p)
	})

	t.Run("normalizes dotdot before mount lookup to prevent mount escape", func(t *testing.T) {
		// /user/../nope normalizes to /nope, so it must hit linkFallback
		// rather than escaping /user-target on ns1.
		ns, p, err := conf.ResolveViewfsPath("cluster", "/user/../nope")
		require.NoError(t, err)
		assert.Equal(t, "ns1", ns)
		assert.Equal(t, "/chroot/nope", p)

		// Without linkFallback, /user/../nope has no mount point.
		_, _, err = conf.ResolveViewfsPath("nofallback", "/user/../nope")
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "no viewfs mount point")
	})

	t.Run("rejects non-hdfs scheme and empty host", func(t *testing.T) {
		_, _, err := conf.ResolveViewfsPath("badscheme", "/obj/file")
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "unsupported target scheme")

		_, _, err = conf.ResolveViewfsPath("badhost", "/empty/file")
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "missing namenode/nameservice host")

		_, _, err = conf.ResolveViewfsPath("badfallback", "/anything")
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "unsupported target scheme")
	})

	t.Run("preserves literal special chars and globs", func(t *testing.T) {
		ns, p, err := conf.ResolveViewfsPath("cluster", "/user/alice/part-???%#1")
		require.NoError(t, err)
		assert.Equal(t, "ns1", ns)
		assert.Equal(t, "/user-target/alice/part-???%#1", p)
	})
}
