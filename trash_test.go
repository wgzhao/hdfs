package hdfs

import (
	"maps"
	"os"
	"path"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/colinmarc/hdfs/v2/hadoopconf"
	hdfs "github.com/colinmarc/hdfs/v2/internal/protocol/hadoop_hdfs"
	"github.com/colinmarc/hdfs/v2/internal/rpc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

// memTrashFS is an in-memory trashFS implementation for hermetic unit tests.
type memTrashFS struct {
	nodes map[string]bool // path -> isDir
}

func newMemTrashFS() *memTrashFS {
	return &memTrashFS{
		nodes: map[string]bool{"/": true},
	}
}

func (m *memTrashFS) addFile(p string) {
	p = path.Clean(p)
	_ = m.MkdirAll(path.Dir(p), 0755)
	m.nodes[p] = false
}

func (m *memTrashFS) addDir(p string) {
	p = path.Clean(p)
	_ = m.MkdirAll(p, 0755)
}

type memFileInfo struct {
	name  string
	isDir bool
}

func (fi memFileInfo) Name() string       { return fi.name }
func (fi memFileInfo) Size() int64        { return 0 }
func (fi memFileInfo) Mode() os.FileMode  { return 0700 }
func (fi memFileInfo) ModTime() time.Time { return time.Time{} }
func (fi memFileInfo) IsDir() bool        { return fi.isDir }
func (fi memFileInfo) Sys() interface{}   { return nil }

func (m *memTrashFS) Stat(name string) (os.FileInfo, error) {
	p := path.Clean(name)
	isDir, ok := m.nodes[p]
	if !ok {
		return nil, &os.PathError{Op: "stat", Path: name, Err: os.ErrNotExist}
	}
	return memFileInfo{name: path.Base(p), isDir: isDir}, nil
}

func (m *memTrashFS) ReadDir(dirname string) ([]os.FileInfo, error) {
	p := path.Clean(dirname)
	isDir, ok := m.nodes[p]
	if !ok {
		return nil, &os.PathError{Op: "open", Path: dirname, Err: os.ErrNotExist}
	}
	if !isDir {
		return nil, &os.PathError{Op: "readdir", Path: dirname, Err: os.ErrInvalid}
	}

	prefix := p
	if prefix != "/" {
		prefix += "/"
	}

	var names []string
	for k := range m.nodes {
		if k == p || !strings.HasPrefix(k, prefix) {
			continue
		}
		rest := strings.TrimPrefix(k, prefix)
		if !strings.Contains(rest, "/") {
			names = append(names, rest)
		}
	}
	sort.Strings(names)

	entries := make([]os.FileInfo, 0, len(names))
	for _, n := range names {
		full := path.Join(p, n)
		entries = append(entries, memFileInfo{name: n, isDir: m.nodes[full]})
	}
	return entries, nil
}

func (m *memTrashFS) MkdirAll(dirname string, perm os.FileMode) error {
	p := path.Clean(dirname)
	parts := strings.Split(strings.TrimPrefix(p, "/"), "/")
	cur := "/"
	for _, part := range parts {
		if part == "" {
			continue
		}
		cur = path.Join(cur, part)
		if isDir, ok := m.nodes[cur]; ok {
			if !isDir {
				return &os.PathError{Op: "mkdir", Path: dirname, Err: os.ErrExist}
			}
			continue
		}
		m.nodes[cur] = true
	}
	return nil
}

func (m *memTrashFS) Rename(oldpath, newpath string) error {
	src := path.Clean(oldpath)
	dst := path.Clean(newpath)
	if _, ok := m.nodes[src]; !ok {
		return &os.PathError{Op: "rename", Path: oldpath, Err: os.ErrNotExist}
	}

	// Move src and all its descendants.
	srcPrefix := src + "/"
	toMove := make(map[string]bool)
	for k, v := range m.nodes {
		if k == src || strings.HasPrefix(k, srcPrefix) {
			toMove[k] = v
		}
	}
	maps.DeleteFunc(m.nodes, func(k string, _ bool) bool {
		_, ok := toMove[k]
		return ok
	})
	for k, v := range toMove {
		rel := strings.TrimPrefix(k, src)
		m.nodes[dst+rel] = v
	}
	return nil
}

func (m *memTrashFS) RemoveAll(name string) error {
	p := path.Clean(name)
	prefix := p + "/"
	maps.DeleteFunc(m.nodes, func(k string, _ bool) bool {
		return k == p || strings.HasPrefix(k, prefix)
	})
	return nil
}

func TestParseCheckpointTimeWithSuffix(t *testing.T) {
	for _, name := range []string{"261206140000", "261206140000-1", "261206140000-42", "2612061400"} {
		if _, ok := parseCheckpointTime(name); !ok {
			t.Errorf("parseCheckpointTime(%q) = false, want true", name)
		}
	}
	for _, name := range []string{"Current", "not-a-timestamp", "261206140000-abc"} {
		if _, ok := parseCheckpointTime(name); ok {
			t.Errorf("parseCheckpointTime(%q) = true, want false", name)
		}
	}
}

func TestShortUserName(t *testing.T) {
	assert.Equal(t, "alice", shortUserName("alice"))
	assert.Equal(t, "alice", shortUserName("alice@EXAMPLE.COM"))
	assert.Equal(t, "alice", shortUserName("alice/nn1.example.com@EXAMPLE.COM"))
	assert.Equal(t, "", shortUserName(""))
}

func TestTrashOptionsFromConf(t *testing.T) {
	opts, err := TrashOptionsFromConf(hadoopconf.HadoopConf{
		"fs.trash.interval": " 1440 ",
	})
	require.NoError(t, err)
	assert.Equal(t, 24*time.Hour, opts.Interval)
	assert.True(t, opts.UseServerDefaults)

	opts, err = TrashOptionsFromConf(hadoopconf.HadoopConf{
		"fs.trash.interval": "0",
	})
	require.NoError(t, err)
	assert.Equal(t, time.Duration(0), opts.Interval)

	opts, err = TrashOptionsFromConf(hadoopconf.HadoopConf{
		"fs.trash.interval": "-10",
	})
	require.NoError(t, err)
	assert.Equal(t, time.Duration(0), opts.Interval)

	_, err = TrashOptionsFromConf(hadoopconf.HadoopConf{
		"fs.trash.interval": "not-a-number",
	})
	assert.Error(t, err)
}

func TestClientOptionsFromConfTrashAndHomePrefix(t *testing.T) {
	opts := ClientOptionsFromConf(hadoopconf.HadoopConf{
		"fs.trash.interval":         " 60 ",
		"dfs.user.home.dir.prefix": " /home ",
	})
	assert.Equal(t, time.Hour, opts.TrashInterval)
	assert.Equal(t, "/home", opts.HomeDirPrefix)
}

func TestNewTrashPolicyPrecedenceAndDefaults(t *testing.T) {
	c := &Client{
		namenode: &rpc.NamenodeConnection{User: "alice/host@EXAMPLE.COM"},
		options:  ClientOptions{HomeDirPrefix: "/home"},
		defaults: &hdfs.FsServerDefaultsProto{
			TrashInterval: proto.Uint64(30),
		},
	}

	// Non-zero server TrashInterval overrides local Interval when UseServerDefaults is true.
	policy, err := c.NewTrashPolicy(TrashOptions{
		Interval:          10 * time.Minute,
		UseServerDefaults: true,
	})
	require.NoError(t, err)
	assert.True(t, policy.Enabled())
	assert.Equal(t, 30*time.Minute, policy.Interval())
	assert.Equal(t, "/home/alice/.Trash", policy.Root())
	assert.Equal(t, "/home/alice/.Trash/Current", policy.Current())

	// With UseServerDefaults false, local Interval is used.
	policy, err = c.NewTrashPolicy(TrashOptions{
		Interval:          10 * time.Minute,
		UseServerDefaults: false,
		TrashRoot:         "/custom/.Trash/",
	})
	require.NoError(t, err)
	assert.Equal(t, 10*time.Minute, policy.Interval())
	assert.Equal(t, "/custom/.Trash", policy.Root())
	assert.Equal(t, "/custom/.Trash/Current", policy.Current())

	// When server TrashInterval is 0, local Interval is kept.
	c.defaults.TrashInterval = proto.Uint64(0)
	policy, err = c.NewTrashPolicyFromConf(hadoopconf.HadoopConf{
		"fs.trash.interval":        "15",
		"dfs.user.home.dir.prefix": "/users",
	}, true)
	require.NoError(t, err)
	assert.Equal(t, 15*time.Minute, policy.Interval())
	assert.Equal(t, "/users/alice/.Trash", policy.Root())
}

func TestTrashPolicyMoveToTrash(t *testing.T) {
	fs := newMemTrashFS()
	fs.addFile("/data/report.csv")
	fs.addFile("/data/dir/nested.txt")

	baseTime := time.Date(2026, 12, 28, 10, 0, 0, 0, time.Local)
	tick := 0
	clock := func() time.Time {
		tick++
		return baseTime.Add(time.Duration(tick) * time.Millisecond)
	}

	// Disabled policy returns (false, nil) without touching the file.
	disabled := &TrashPolicy{
		fs:       fs,
		interval: 0,
		root:     "/user/alice/.Trash",
		current:  "/user/alice/.Trash/Current",
		now:      clock,
	}
	assert.False(t, disabled.Enabled())
	moved, err := disabled.MoveToTrash("/data/report.csv")
	require.NoError(t, err)
	assert.False(t, moved)
	_, err = fs.Stat("/data/report.csv")
	assert.NoError(t, err)

	policy := &TrashPolicy{
		fs:       fs,
		interval: time.Hour,
		root:     "/user/alice/.Trash",
		current:  "/user/alice/.Trash/Current",
		now:      clock,
	}
	assert.True(t, policy.Enabled())

	// Normal file move.
	moved, err = policy.MoveToTrash("/data/report.csv")
	require.NoError(t, err)
	assert.True(t, moved)
	_, err = fs.Stat("/data/report.csv")
	assert.True(t, os.IsNotExist(err))
	_, err = fs.Stat("/user/alice/.Trash/Current/data/report.csv")
	assert.NoError(t, err)

	// Moving a second file with the same original path resolves collision with timestamp suffix.
	fs.addFile("/data/report.csv")
	moved, err = policy.MoveToTrash("/data/report.csv")
	require.NoError(t, err)
	assert.True(t, moved)
	entries, err := fs.ReadDir("/user/alice/.Trash/Current/data")
	require.NoError(t, err)
	assert.Len(t, entries, 2)

	// Moving a directory preserves subtree.
	moved, err = policy.MoveToTrash("/data/dir")
	require.NoError(t, err)
	assert.True(t, moved)
	_, err = fs.Stat("/user/alice/.Trash/Current/data/dir/nested.txt")
	assert.NoError(t, err)

	// Path already inside trash returns (false, nil).
	moved, err = policy.MoveToTrash("/user/alice/.Trash/Current/data/report.csv")
	require.NoError(t, err)
	assert.False(t, moved)

	// Ancestor of trash returns an error.
	fs.addDir("/user/alice")
	for _, forbidden := range []string{"/", "/user", "/user/alice"} {
		moved, err = policy.MoveToTrash(forbidden)
		assert.False(t, moved)
		assert.Error(t, err)
	}

	// Non-existent file returns os.ErrNotExist.
	moved, err = policy.MoveToTrash("/does/not/exist")
	assert.False(t, moved)
	assert.True(t, os.IsNotExist(err))
}

func TestTrashPolicyMoveToTrashBasePathFileCollision(t *testing.T) {
	fs := newMemTrashFS()
	// A file sits where baseTrashPath "/user/alice/.Trash/Current/a" needs to be a directory.
	fs.addFile("/user/alice/.Trash/Current/a")
	fs.addFile("/a/b.txt")

	baseTime := time.Date(2026, 12, 28, 10, 0, 0, 0, time.Local)
	tick := 0
	policy := &TrashPolicy{
		fs:       fs,
		interval: time.Hour,
		root:     "/user/alice/.Trash",
		current:  "/user/alice/.Trash/Current",
		now: func() time.Time {
			tick++
			return baseTime.Add(time.Duration(tick) * time.Millisecond)
		},
	}

	moved, err := policy.MoveToTrash("/a/b.txt")
	require.NoError(t, err)
	assert.True(t, moved)
	_, err = fs.Stat("/a/b.txt")
	assert.True(t, os.IsNotExist(err))
}

func TestTrashPolicyCheckpointsAndExpunge(t *testing.T) {
	fs := newMemTrashFS()
	t0 := time.Date(2026, 12, 28, 10, 0, 0, 0, time.Local)
	now := t0

	policy := &TrashPolicy{
		fs:       fs,
		interval: time.Hour,
		root:     "/user/alice/.Trash",
		current:  "/user/alice/.Trash/Current",
		now:      func() time.Time { return now },
	}

	// CreateCheckpoint with no Current is a no-op.
	require.NoError(t, policy.CreateCheckpoint())

	// Move a file and checkpoint it.
	fs.addFile("/tmp/one")
	moved, err := policy.MoveToTrash("/tmp/one")
	require.NoError(t, err)
	require.True(t, moved)

	require.NoError(t, policy.CreateCheckpoint())
	cp1 := t0.Format(checkpointFormat)
	_, err = fs.Stat(path.Join(policy.Root(), cp1, "tmp/one"))
	assert.NoError(t, err)
	_, err = fs.Stat(policy.Current())
	assert.True(t, os.IsNotExist(err))

	// A second checkpoint at the exact same second gets a "-1" collision suffix.
	fs.addFile("/tmp/two")
	moved, err = policy.MoveToTrash("/tmp/two")
	require.NoError(t, err)
	require.True(t, moved)
	require.NoError(t, policy.CreateCheckpoint())
	cp2 := cp1 + "-1"
	_, err = fs.Stat(path.Join(policy.Root(), cp2, "tmp/two"))
	assert.NoError(t, err)

	// Advance 30 minutes (< 1h interval): Expunge(false) keeps cp1/cp2, checkpoints new Current.
	now = t0.Add(30 * time.Minute)
	fs.addFile("/tmp/three")
	moved, err = policy.MoveToTrash("/tmp/three")
	require.NoError(t, err)
	require.True(t, moved)
	require.NoError(t, policy.Expunge(false))

	cp3 := now.Format(checkpointFormat)
	_, err = fs.Stat(path.Join(policy.Root(), cp1))
	assert.NoError(t, err)
	_, err = fs.Stat(path.Join(policy.Root(), cp2))
	assert.NoError(t, err)
	_, err = fs.Stat(path.Join(policy.Root(), cp3, "tmp/three"))
	assert.NoError(t, err)

	// Advance to t0 + 61 minutes: cp1 and cp2 are expired, cp3 is still fresh.
	now = t0.Add(61 * time.Minute)
	require.NoError(t, policy.Expunge(false))
	_, err = fs.Stat(path.Join(policy.Root(), cp1))
	assert.True(t, os.IsNotExist(err))
	_, err = fs.Stat(path.Join(policy.Root(), cp2))
	assert.True(t, os.IsNotExist(err))
	_, err = fs.Stat(path.Join(policy.Root(), cp3))
	assert.NoError(t, err)

	// Expunge(true) checkpoints Current and immediately removes all checkpoints.
	fs.addFile("/tmp/four")
	moved, err = policy.MoveToTrash("/tmp/four")
	require.NoError(t, err)
	require.True(t, moved)
	require.NoError(t, policy.Expunge(true))

	entries, err := fs.ReadDir(policy.Root())
	require.NoError(t, err)
	assert.Empty(t, entries)
}

func TestTrashIntegrationMoveAndExpunge(t *testing.T) {
	client := getClient(t)

	testDir := "/_test/sdk_trash"
	homeDir := "/_test/sdk_trash_home"

	baleet(t, testDir)
	baleet(t, homeDir)
	t.Cleanup(func() {
		_ = client.RemoveAll(testDir)
		_ = client.RemoveAll(homeDir)
	})

	mkdirp(t, testDir)
	mkdirp(t, homeDir)
	filePath := path.Join(testDir, "sample.txt")
	touch(t, filePath)

	policy, err := client.NewTrashPolicy(TrashOptions{
		Interval:          24 * time.Hour,
		UseServerDefaults: false,
		HomeDir:           homeDir,
	})
	require.NoError(t, err)
	require.True(t, policy.Enabled())

	moved, err := policy.MoveToTrash(filePath)
	require.NoError(t, err)
	assert.True(t, moved)

	_, err = client.Stat(filePath)
	assert.True(t, os.IsNotExist(err))

	trashedPath := path.Join(policy.Current(), filePath)
	_, err = client.Stat(trashedPath)
	require.NoError(t, err)

	// Path already inside trash should return (false, nil).
	moved, err = policy.MoveToTrash(trashedPath)
	require.NoError(t, err)
	assert.False(t, moved)

	// Expunge(false) checkpoints Current.
	require.NoError(t, policy.Expunge(false))
	_, err = client.Stat(policy.Current())
	assert.True(t, os.IsNotExist(err))

	entries, err := client.ReadDir(policy.Root())
	require.NoError(t, err)
	assert.NotEmpty(t, entries)

	// Expunge(true) removes all checkpoints immediately.
	require.NoError(t, policy.Expunge(true))
	entries, err = client.ReadDir(policy.Root())
	require.NoError(t, err)
	assert.Empty(t, entries)
}
