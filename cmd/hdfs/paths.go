package main

import (
	"errors"
	"os"
	"path"
	"runtime"
	"strings"

	"github.com/colinmarc/hdfs/v2"
	"github.com/colinmarc/hdfs/v2/hadoopconf"
)

var (
	errMultipleNamenodeUrls = errors.New("Multiple namenode URLs specified")
	clientTargetNS          = make(map[*hdfs.Client]string)
	clientMountTable        = make(map[*hdfs.Client]string)
	lastViewfsMountTable    string
)

func shortUserName(name string) string {
	return shortUserNameForOS(name, runtime.GOOS)
}

func shortUserNameForOS(name, goos string) string {
	if goos == "windows" {
		if i := strings.LastIndexByte(name, '\\'); i >= 0 {
			name = name[i+1:]
		}
	}
	// Kerberos principals are "user/host@REALM"; HDFS home directories use
	// the short user name, like UserGroupInformation.getShortUserName().
	user, _, _ := strings.Cut(name, "@")
	user, _, _ = strings.Cut(user, "/")
	return user
}

func userDir(client *hdfs.Client) string {
	conf, _ := loadHadoopConf()
	return userDirWithConf(shortUserName(client.User()), conf, clientTargetNS[client], clientMountTable[client])
}

func userDirWithConf(user string, conf hadoopconf.HadoopConf, targetNS, mountTable string) string {
	if mountTable == "" {
		if scheme, auth := conf.DefaultFS(); scheme == "viewfs" {
			mountTable = auth
		}
	}
	if mountTable != "" {
		home := conf.HomeDir(mountTable, user)
		if homeNS, homePath, err := conf.ResolveViewfsPath(mountTable, home); err == nil && targetNS != "" && targetNS == homeNS {
			return homePath
		}
	}

	return conf.HdfsHomeDir(user)
}

// resolvePath converts a relative HDFS path into an absolute one under
// /user/<user>.
func resolvePath(client *hdfs.Client, p string) string {
	if !path.IsAbs(p) {
		return path.Join(userDir(client), p)
	}
	return p
}

// normalizePaths parses the hosts out of HDFS/ViewFS URLs, resolves ViewFS
// mount points using the loaded Hadoop configuration, and cleans path
// components without mangling glob characters ('?', '[', '*') or literal
// '#', '%', ':'. If multiple URLs resolve to differing namenodes/nameservices,
// it returns errMultipleNamenodeUrls.
func normalizePaths(paths []string) ([]string, string, error) {
	conf, err := loadHadoopConf()
	if err != nil {
		return nil, "", err
	}
	cleanPaths, nn, mt, err := normalizePathsWithConf(paths, conf, effectiveShortUser)
	if err != nil {
		return nil, "", err
	}
	lastViewfsMountTable = mt
	return cleanPaths, nn, nil
}

func normalizePathsWithConf(paths []string, conf hadoopconf.HadoopConf, userFn func() (string, error)) ([]string, string, string, error) {
	defaultScheme, defaultAuth := conf.DefaultFS()
	namenode := ""
	mountTable := ""
	hasBareDefault := false
	cleanPaths := make([]string, 0, len(paths))

	recordTarget := func(target string) error {
		if target == "" {
			return nil
		}
		if hasBareDefault && defaultAuth != "" && defaultAuth != target {
			return errMultipleNamenodeUrls
		}
		if namenode != "" && namenode != target {
			return errMultipleNamenodeUrls
		}
		namenode = target
		return nil
	}

	resolveViewfs := func(mt, p string) (string, error) {
		if mt == "" {
			mt = "default"
		}
		if p == "" || !path.IsAbs(p) {
			u, err := userFn()
			if err != nil {
				return "", err
			}
			p = path.Join(conf.HomeDir(mt, u), p)
		}
		targetNS, targetPath, err := conf.ResolveViewfsPath(mt, p)
		if err != nil {
			return "", err
		}
		if err := recordTarget(targetNS); err != nil {
			return "", err
		}
		mountTable = mt
		return path.Clean(targetPath), nil
	}

	for _, rawurl := range paths {
		scheme, host, p := splitURL(rawurl)
		lowerScheme := strings.ToLower(scheme)

		switch {
		case lowerScheme == "viewfs":
			resolved, err := resolveViewfs(host, p)
			if err != nil {
				return nil, "", "", err
			}
			cleanPaths = append(cleanPaths, resolved)
		case lowerScheme != "":
			if err := recordTarget(host); err != nil {
				return nil, "", "", err
			}
			cleanPaths = append(cleanPaths, path.Clean(p))
		case defaultScheme == "viewfs":
			resolved, err := resolveViewfs(defaultAuth, p)
			if err != nil {
				return nil, "", "", err
			}
			cleanPaths = append(cleanPaths, resolved)
		default:
			if defaultAuth != "" {
				if namenode != "" && namenode != defaultAuth {
					return nil, "", "", errMultipleNamenodeUrls
				}
				hasBareDefault = true
			}
			cleanPaths = append(cleanPaths, path.Clean(p))
		}
	}

	return cleanPaths, namenode, mountTable, nil
}

// splitHDFSURL extracts the authority (host[:port]) and path from a URI like
// "hdfs://nn:9000/dir/file?glob" without invoking net/url.Parse, which would
// strip '?' queries, '#' fragments, or reject literal '%' characters in HDFS
// paths and globs.
func splitHDFSURL(raw string) (host, p string) {
	_, host, p = splitURL(raw)
	return host, p
}

func splitURL(raw string) (scheme, host, p string) {
	idx := strings.Index(raw, "://")
	if idx <= 0 {
		return "", "", raw
	}
	// Verify scheme characters per RFC 3986 so a path like "a:b://c" isn't
	// mistaken for a URL.
	for i := 0; i < idx; i++ {
		c := raw[i]
		isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !isAlpha {
			return "", "", raw
		}
		if !isAlpha && !isDigit && c != '+' && c != '-' && c != '.' {
			return "", "", raw
		}
	}

	scheme = raw[:idx]
	rest := raw[idx+3:]
	slash := strings.IndexByte(rest, '/')
	if slash < 0 {
		// e.g. "hdfs://nn:9000" refers to the root directory "/"
		return scheme, rest, "/"
	}
	return scheme, rest[:slash], rest[slash:]
}

func getClientAndExpandedPaths(paths []string) ([]string, *hdfs.Client, error) {
	return getClientAndExpandedPathsOpt(paths, false)
}

// getClientAndExpandedPathsOpt is like getClientAndExpandedPaths but, when
// ignoreUnmatchedGlob is set, a glob that matches nothing is skipped instead of
// failing the whole command.
func getClientAndExpandedPathsOpt(paths []string, ignoreUnmatchedGlob bool) ([]string, *hdfs.Client, error) {
	paths, nn, err := normalizePaths(paths)
	if err != nil {
		return nil, nil, err
	}

	client, err := getClient(nn)
	if err != nil {
		return nil, nil, err
	}

	expanded, err := expandPathsOpt(client, paths, ignoreUnmatchedGlob)
	if err != nil {
		return nil, nil, err
	}

	return expanded, client, nil
}

// hasGlob reports whether fragment contains an unescaped glob metacharacter
// ('*', '?', or '[').
func hasGlob(fragment string) bool {
	escaped := false
	for i := 0; i < len(fragment); i++ {
		if escaped {
			escaped = false
			continue
		}
		switch fragment[i] {
		case '\\':
			escaped = true
		case '*', '?', '[':
			return true
		}
	}
	return false
}

// expandGlobs recursively expands globs in a filepath. It assumes the paths
// are already cleaned and normalized (ie, absolute).
func expandGlobs(client *hdfs.Client, globbedPath string) ([]string, error) {
	parts := strings.Split(globbedPath, "/")[1:]
	var res []string
	var splitAt int

	for splitAt = range parts {
		if hasGlob(parts[splitAt]) {
			break
		}
	}

	var base, glob, next, remainder string
	base = "/" + path.Join(parts[:splitAt]...)
	glob = parts[splitAt]

	if len(parts) > splitAt+1 {
		next = parts[splitAt+1]
		remainder = path.Join(parts[splitAt+2:]...)
	}

	list, err := client.ReadDir(base)
	if os.IsNotExist(err) {
		// A glob can match a parent directory whose remaining path components
		// do not exist (for example, "/a/*/missing/*"). Hadoop skips those
		// branches rather than failing the whole expansion.
		return nil, nil
	} else if err != nil {
		return nil, err
	}

	moreGlobs := hasGlob(next) || hasGlob(remainder)
	for _, fi := range list {
		match, err := path.Match(glob, fi.Name())
		if err != nil {
			return nil, err
		}
		if !match {
			continue
		}

		newPath := path.Join(base, fi.Name(), next, remainder)
		if moreGlobs {
			if fi.IsDir() {
				children, err := expandGlobs(client, newPath)
				if err != nil {
					return nil, err
				}

				res = append(res, children...)
			}
		} else if next != "" {
			_, err := client.Stat(newPath)
			if os.IsNotExist(err) {
				continue
			} else if err != nil {
				return nil, err
			}

			res = append(res, newPath)
		} else {
			// Matched leaf directly from ReadDir(base); no extra Stat needed.
			res = append(res, newPath)
		}
	}

	return res, nil
}

func expandPaths(client *hdfs.Client, paths []string) ([]string, error) {
	return expandPathsOpt(client, paths, false)
}

// expandPathsOpt expands globs, optionally skipping globs that match nothing.
func expandPathsOpt(client *hdfs.Client, paths []string, ignoreUnmatchedGlob bool) ([]string, error) {
	var res []string
	home := userDir(client)

	for _, p := range paths {
		if !path.IsAbs(p) {
			p = path.Join(home, p)
		}

		if hasGlob(p) {
			expanded, err := expandGlobs(client, p)
			if err != nil {
				return nil, err
			} else if len(expanded) == 0 {
				if ignoreUnmatchedGlob {
					continue
				}
				// Fake a PathError for consistency.
				return nil, &os.PathError{"stat", p, os.ErrNotExist}
			}

			res = append(res, expanded...)
		} else {
			res = append(res, p)
		}
	}

	return res, nil
}
