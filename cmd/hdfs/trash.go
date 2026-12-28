package main

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/colinmarc/hdfs/v2"
	"github.com/colinmarc/hdfs/v2/hadoopconf"
)

const (
	// defaultSafelyDeleteLimit matches hadoop.shell.safely.delete.limit.num.files.
	defaultSafelyDeleteLimit = 100
)

// newTrashPolicy builds a trash policy from the loaded configuration. When
// useServer is set, a non-zero fs.trash.interval reported by the namenode
// wins over the local configuration, matching Trash.moveToAppropriateTrash.
func newTrashPolicy(client *hdfs.Client, conf hadoopconf.HadoopConf, useServer bool) (*hdfs.TrashPolicy, error) {
	opts, err := hdfs.TrashOptionsFromConf(conf)
	if err != nil {
		return nil, err
	}
	opts.UseServerDefaults = useServer
	opts.HomeDir = userDir(client)

	return client.NewTrashPolicy(opts)
}

// expunge implements `hdfs expunge`. Without -immediate it removes expired
// checkpoints and then checkpoints the current trash; with -immediate it
// checkpoints the current trash and then removes every checkpoint.
func expunge(immediate bool) {
	_, client, err := getClientAndExpandedPaths([]string{""})
	if err != nil {
		fatal(err)
	}

	conf, err := loadHadoopConf()
	if err != nil {
		fatal(err)
	}

	policy, err := newTrashPolicy(client, conf, true)
	if err != nil {
		fatal(err)
	}

	if err := policy.Expunge(immediate); err != nil {
		fatal(err)
	}
}

var stdinReader = bufio.NewReader(os.Stdin)

// confirmPrompt prints a yes/no prompt and reads the answer, mirroring
// ToolRunner.confirmPrompt.
func confirmPrompt(prompt string) bool {
	for {
		fmt.Fprintf(os.Stderr, "%s (Y or N) ", prompt)

		line, err := stdinReader.ReadString('\n')
		if err != nil && line == "" {
			return false
		}

		switch strings.ToLower(strings.TrimSpace(line)) {
		case "y", "yes":
			return true
		case "n", "no":
			return false
		}
	}
}

// canBeSafelyDeleted implements rm -safely: when the tree has more files than
// hadoop.shell.safely.delete.limit.num.files, ask for confirmation.
func canBeSafelyDeleted(client *hdfs.Client, conf hadoopconf.HadoopConf, p string) bool {
	limit := int64(defaultSafelyDeleteLimit)
	if value := conf["hadoop.shell.safely.delete.limit.num.files"]; value != "" {
		parsed, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			fmt.Fprintf(os.Stderr, "invalid hadoop.shell.safely.delete.limit.num.files %q: %s\n", value, err)
			status = 1
			return false
		}
		limit = parsed
	}

	if limit <= 0 {
		return true
	}

	summary, err := client.GetContentSummary(p)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		status = 1
		return false
	}

	if int64(summary.FileCount()) > limit {
		if !confirmPrompt(fmt.Sprintf("Proceed deleting %d files?", summary.FileCount())) {
			fmt.Fprintf(os.Stderr, "Delete aborted at user request.\n\n")
			return false
		}
	}

	return true
}
