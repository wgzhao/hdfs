package hdfs

import (
	"errors"
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/colinmarc/hdfs/v2/hadoopconf"
)

const (
	trashDirName     = ".Trash"
	trashCurrentName = "Current"
	// checkpointFormat is the format Hadoop uses for trash checkpoints.
	checkpointFormat = "060102150405"
	// legacyCheckpointFormat is the format used before Hadoop 0.23.
	legacyCheckpointFormat = "0601021504"
)

// trashFS is the minimal filesystem subset required by TrashPolicy.
// *Client implements trashFS directly.
type trashFS interface {
	Stat(name string) (os.FileInfo, error)
	ReadDir(dirname string) ([]os.FileInfo, error)
	MkdirAll(dirname string, perm os.FileMode) error
	Rename(oldpath, newpath string) error
	RemoveAll(name string) error
}

// TrashOptions configures a TrashPolicy.
type TrashOptions struct {
	// Interval is the minimum lifetime of a trash checkpoint before it is
	// eligible for deletion. A zero or negative value disables trash unless
	// UseServerDefaults is true and the namenode reports a non-zero
	// fs.trash.interval.
	Interval time.Duration

	// UseServerDefaults, when true, queries the namenode's ServerDefaults and
	// lets a non-zero server TrashInterval override Interval, matching
	// Hadoop's Trash.moveToAppropriateTrash behavior.
	UseServerDefaults bool

	// HomeDir is the user's HDFS home directory (for example "/user/alice").
	// If empty and TrashRoot is also empty, it defaults to
	// "<HomeDirPrefix>/<shortUser>" (or "/user/<shortUser>") derived from
	// Client.User().
	HomeDir string

	// TrashRoot overrides the trash root directory directly (for example
	// "/user/alice/.Trash"). If empty, it defaults to
	// path.Join(HomeDir, ".Trash").
	TrashRoot string
}

// TrashOptionsFromConf populates TrashOptions from a Hadoop configuration
// (reading fs.trash.interval). UseServerDefaults is set to true so a non-zero
// server-side fs.trash.interval overrides the local setting, matching Hadoop's
// Trash.moveToAppropriateTrash.
func TrashOptionsFromConf(conf hadoopconf.HadoopConf) (TrashOptions, error) {
	opts := TrashOptions{
		UseServerDefaults: true,
	}

	if value := strings.TrimSpace(conf["fs.trash.interval"]); value != "" {
		minutes, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return TrashOptions{}, fmt.Errorf("invalid fs.trash.interval %q: %w", value, err)
		}
		if minutes > 0 {
			opts.Interval = time.Duration(minutes * float64(time.Minute))
		}
	}

	return opts, nil
}

// TrashPolicy implements the subset of Hadoop's TrashPolicyDefault used to
// move files to .Trash/Current, create timestamped checkpoints, and expunge
// expired checkpoints. Trash roots inside encryption zones are not
// special-cased.
type TrashPolicy struct {
	fs       trashFS
	interval time.Duration
	root     string
	current  string
	now      func() time.Time
}

// NewTrashPolicy builds a TrashPolicy for this client using opts.
// When opts.UseServerDefaults is true, a non-zero fs.trash.interval reported
// by the namenode wins over opts.Interval, matching Hadoop's
// Trash.moveToAppropriateTrash.
func (c *Client) NewTrashPolicy(opts TrashOptions) (*TrashPolicy, error) {
	interval := opts.Interval

	if opts.UseServerDefaults {
		defaults, err := c.ServerDefaults()
		if err != nil {
			return nil, fmt.Errorf("failed to get server trash configuration: %w", err)
		}
		if defaults.TrashInterval != 0 {
			interval = time.Duration(defaults.TrashInterval) * time.Minute
		}
	}

	if interval < 0 {
		interval = 0
	}

	var root string
	switch {
	case opts.TrashRoot != "":
		root = path.Clean(opts.TrashRoot)
	case opts.HomeDir != "":
		root = path.Join(path.Clean(opts.HomeDir), trashDirName)
	default:
		home, err := c.defaultHomeDir()
		if err != nil {
			return nil, err
		}
		root = path.Join(home, trashDirName)
	}

	return &TrashPolicy{
		fs:       c,
		interval: interval,
		root:     root,
		current:  path.Join(root, trashCurrentName),
	}, nil
}

// NewTrashPolicyFromConf builds a TrashPolicy from a Hadoop configuration
// (reading fs.trash.interval and dfs.user.home.dir.prefix). When
// useServerDefaults is true, a non-zero fs.trash.interval reported by the
// namenode wins over the local configuration.
func (c *Client) NewTrashPolicyFromConf(conf hadoopconf.HadoopConf, useServerDefaults bool) (*TrashPolicy, error) {
	opts, err := TrashOptionsFromConf(conf)
	if err != nil {
		return nil, err
	}
	opts.UseServerDefaults = useServerDefaults

	if user := shortUserName(c.User()); user != "" {
		opts.HomeDir = conf.HdfsHomeDir(user)
	}

	return c.NewTrashPolicy(opts)
}

func (c *Client) defaultHomeDir() (string, error) {
	user := shortUserName(c.User())
	if user == "" {
		return "", errors.New("cannot determine trash home directory: client user is empty")
	}

	prefix := c.options.HomeDirPrefix
	if prefix == "" {
		prefix = "/user"
	}

	return path.Join(prefix, user), nil
}

// MoveToTrash moves the named path into the user's .Trash/Current directory
// using the client's configured TrashInterval and the namenode's
// ServerDefaults (with a non-zero server TrashInterval taking precedence).
//
// It returns (false, nil) when trash is disabled or the path is already inside
// the trash, in which case the caller may delete it directly with Remove or
// RemoveAll.
func (c *Client) MoveToTrash(name string) (bool, error) {
	policy, err := c.NewTrashPolicy(TrashOptions{
		Interval:          c.options.TrashInterval,
		UseServerDefaults: true,
	})
	if err != nil {
		return false, err
	}

	return policy.MoveToTrash(name)
}

// Expunge manages trash checkpoints for the client's user using the client's
// configured TrashInterval and the namenode's ServerDefaults.
//
// When immediate is false, it deletes expired checkpoints and then checkpoints
// .Trash/Current. When immediate is true, it checkpoints .Trash/Current and
// immediately deletes every checkpoint.
func (c *Client) Expunge(immediate bool) error {
	policy, err := c.NewTrashPolicy(TrashOptions{
		Interval:          c.options.TrashInterval,
		UseServerDefaults: true,
	})
	if err != nil {
		return err
	}

	return policy.Expunge(immediate)
}

func (t *TrashPolicy) nowTime() time.Time {
	if t.now != nil {
		return t.now()
	}
	return time.Now()
}

// Enabled reports whether trash is enabled (interval > 0).
func (t *TrashPolicy) Enabled() bool {
	return t.interval > 0
}

// Interval returns the effective trash checkpoint retention interval.
func (t *TrashPolicy) Interval() time.Duration {
	return t.interval
}

// Root returns the trash root directory (for example "/user/alice/.Trash").
func (t *TrashPolicy) Root() string {
	return t.root
}

// Current returns the active trash directory (for example
// "/user/alice/.Trash/Current").
func (t *TrashPolicy) Current() string {
	return t.current
}

// MoveToTrash moves the named path into .Trash/Current, preserving its
// absolute path below the current directory. It returns (false, nil) when
// trash is disabled or the path is already inside the trash, in which case
// the caller should delete it directly.
func (t *TrashPolicy) MoveToTrash(p string) (bool, error) {
	if !t.Enabled() {
		return false, nil
	}

	if _, err := t.fs.Stat(p); err != nil {
		return false, err
	}

	qpath := path.Clean(p)
	if qpath == t.root || strings.HasPrefix(qpath, t.root+"/") {
		return false, nil
	}

	home := path.Dir(t.root)
	if qpath == "/" || home == qpath || strings.HasPrefix(home, qpath+"/") {
		return false, fmt.Errorf("cannot move %q to the trash, as it contains the trash", p)
	}

	trashPath := path.Join(t.current, qpath)
	baseTrashPath := path.Join(t.current, path.Dir(qpath))

	var lastErr error
	collisions := 0

	// Hadoop retries twice, to cope with a checkpoint racing with the mkdirs
	// and rename below.
	for attempt := 0; attempt < 2; attempt++ {
		err := t.fs.MkdirAll(baseTrashPath, 0700)
		if err != nil && os.IsExist(err) {
			// A file is in the way of the trash path. Hadoop appends the
			// current time to the base path and retries.
			if collisions++; collisions > 100 {
				return false, err
			}
			baseTrashPath += strconv.FormatInt(t.nowTime().UnixMilli(), 10)
			trashPath = path.Join(baseTrashPath, path.Base(qpath))
			attempt--
			continue
		} else if err != nil {
			lastErr = err
			break
		}

		// If the destination already exists, Hadoop appends the current time
		// in milliseconds until it finds a free name.
		original := trashPath
		for retries := 0; ; retries++ {
			_, statErr := t.fs.Stat(trashPath)
			if os.IsNotExist(statErr) {
				break
			} else if statErr != nil {
				lastErr = statErr
				break
			}
			if retries >= 1000 {
				lastErr = fmt.Errorf("too many trash name collisions for %s", original)
				break
			}

			if t.now == nil {
				time.Sleep(time.Millisecond)
			}
			trashPath = original + strconv.FormatInt(t.nowTime().UnixMilli(), 10)
		}
		if lastErr != nil {
			break
		}

		if err := t.fs.Rename(qpath, trashPath); err != nil {
			lastErr = err
			continue
		}

		return true, nil
	}

	if lastErr == nil {
		lastErr = errors.New("unknown error")
	}

	return false, fmt.Errorf("failed to move %s to trash %s: %w", p, trashPath, lastErr)
}

// CreateCheckpoint renames .Trash/Current to a timestamped checkpoint.
// If .Trash/Current does not exist, CreateCheckpoint is a no-op.
func (t *TrashPolicy) CreateCheckpoint() error {
	if _, err := t.fs.Stat(t.current); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}

	base := path.Join(t.root, t.nowTime().Format(checkpointFormat))

	for attempt := 0; ; attempt++ {
		checkpoint := base
		if attempt > 0 {
			if attempt > 1000 {
				return fmt.Errorf("failed to checkpoint trash: %s", checkpoint)
			}
			checkpoint = fmt.Sprintf("%s-%d", base, attempt)
		}

		_, err := t.fs.Stat(checkpoint)
		if os.IsNotExist(err) {
			return t.fs.Rename(t.current, checkpoint)
		} else if err != nil {
			return err
		}
	}
}

// DeleteCheckpoints removes checkpoints older than the trash interval. When
// immediate is true, every checkpoint is removed regardless of age.
func (t *TrashPolicy) DeleteCheckpoints(immediate bool) error {
	entries, err := t.fs.ReadDir(t.root)
	if os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}

	now := t.nowTime()
	for _, entry := range entries {
		name := entry.Name()
		if name == trashCurrentName {
			continue
		}

		checkpointTime, ok := parseCheckpointTime(name)
		if !ok {
			continue
		}

		if immediate || now.Sub(checkpointTime) > t.interval {
			// Hadoop logs (and ignores) failures to remove a checkpoint.
			_ = t.fs.RemoveAll(path.Join(t.root, name))
		}
	}

	return nil
}

// Expunge manages trash checkpoints. Without immediate it removes expired
// checkpoints and then checkpoints .Trash/Current; with immediate it
// checkpoints .Trash/Current and then removes every checkpoint.
func (t *TrashPolicy) Expunge(immediate bool) error {
	if immediate {
		if err := t.CreateCheckpoint(); err != nil {
			return err
		}
		return t.DeleteCheckpoints(true)
	}

	if err := t.DeleteCheckpoints(false); err != nil {
		return err
	}
	return t.CreateCheckpoint()
}

func parseCheckpointTime(name string) (time.Time, bool) {
	// Strip optional collision suffix "-N" added by CreateCheckpoint.
	base := name
	if idx := strings.LastIndexByte(name, '-'); idx > 0 {
		if _, err := strconv.Atoi(name[idx+1:]); err == nil {
			base = name[:idx]
		}
	}

	for _, layout := range []string{checkpointFormat, legacyCheckpointFormat} {
		if len(base) != len(layout) {
			continue
		}

		parsed, err := time.ParseInLocation(layout, base, time.Local)
		if err == nil {
			return parsed, true
		}
	}

	return time.Time{}, false
}
