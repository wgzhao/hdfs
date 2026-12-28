<img src="docs/gopher.png" alt="装扮成 Hadoop 大象的 Go gopher" align="right" width="200"/>

# HDFS for Go

**原生 Go 语言编写的 HDFS 客户端与命令行工具 —— 无需安装 JVM 或 Hadoop。**

[![Go Reference](https://pkg.go.dev/badge/github.com/colinmarc/hdfs/v2.svg)](https://pkg.go.dev/github.com/colinmarc/hdfs/v2)
[![build](https://github.com/wgzhao/hdfs/actions/workflows/tests.yml/badge.svg?branch=master)](https://github.com/wgzhao/hdfs/actions/workflows/tests.yml)
[![Release](https://img.shields.io/github/v/release/wgzhao/hdfs)](https://github.com/wgzhao/hdfs/releases)
[![Go version](https://img.shields.io/github/go-mod/go-version/wgzhao/hdfs)](go.mod)
[![License](https://img.shields.io/github/license/wgzhao/hdfs)](LICENSE.txt)
![Platforms](https://img.shields.io/badge/platforms-Linux%20%7C%20macOS%20%7C%20Windows-blue)
[![Downloads](https://img.shields.io/github/downloads/wgzhao/hdfs/total)](https://github.com/wgzhao/hdfs/releases)

[English](README.md) | 简体中文

> [!NOTE]
> 本项目最初由 Colin Marc 创建，现由 [@wgzhao](https://github.com/wgzhao) 维护。
> 主仓库位于 [wgzhao/hdfs](https://github.com/wgzhao/hdfs)；原 `colinmarc/hdfs`
> 地址会自动重定向至此。

HDFS for Go 直接使用 Hadoop protobuf RPC 协议与 NameNode 通信，并使用 Data-Transfer
协议与 DataNode 通信。无需 JVM、无需安装 Hadoop、也无需 cgo —— 仅是一个轻量快速的 Go
库和单个静态编译的可执行文件。

该库在设计上尽可能贴近 Go 标准库的 `os` 包，并实现了包括 `os.FileInfo` 和
`os.PathError` 在内的标准接口。如果你熟悉本地文件系统操作，那么使用 HDFS 也会得心应手。

下面是一个简单的示例：

```go
client, _ := hdfs.New("namenode:8020")

file, _ := client.Open("/mobydick.txt")

buf := make([]byte, 59)
file.ReadAt(buf, 48847)

fmt.Println(string(buf))
// => Abominable are the tumblers into which he pours his poison.
```

完整 API 文档请参阅 [Go Reference][1]。

## 为什么选择 HDFS for Go？

- **无需 JVM，无需安装 Hadoop。** 库和 CLI 均为纯 Go 实现，可交叉编译为单个无依赖的二进制文件。访问 HDFS 的机器上无需安装任何额外环境。
- **速度极快。** 启动 `hdfs` 只需毫秒级时间，而不需要等待 JVM 启动的数秒耗时，非常适合用于 Shell 脚本和 CI 任务。
- **符合 Go 语言习惯。** 提供 `Open`、`Create`、`Stat`、`ReadDir`、`Mkdir`、`Remove`、`Walk`、`Chmod`、`Chown` 等 `os` 风格的 API，返回 `*os.PathError`，可直接配合 `os.IsNotExist` 等标准库函数使用。
- **生产级安全特性。** 支持 Kerberos（SASL DIGEST-MD5）、支持自动续期的 Delegation Token、SASL integrity/privacy、AES-CTR 数据传输加密、基于 KMS 的加密区（透明数据加密 TDE）以及 DataNode 块令牌（block-token）访问。
- **广泛的 HDFS 功能覆盖。** 支持带 `hflush`/`hsync` 语义的缓冲读写、追加写（append）、快照（snapshots）、POSIX ACL、扩展属性（xattrs）、截断（truncate）、副本数控制、校验和（checksums）、内容摘要以及文件系统统计信息。
- **跨平台支持。** 支持 Linux、macOS 和 Windows 的 amd64 与 arm64 架构，每个目标平台均提供发布归档包 —— 包括原生 Apple Silicon 构建。
- **经过实战检验。** 端到端测试套件在 CI 中针对真实的 Hadoop 3.x 集群运行，覆盖 Kerberos、RPC 保护、数据传输保护以及 AES 等多种安全配置。

## 快速开始

### 命令行工具

从 [Releases 页面](https://github.com/wgzhao/hdfs/releases) 下载对应平台的归档包或 Linux 安装包（Linux 和 macOS 为 `.tar.gz`，Windows 为 `.zip`，Linux 同时提供 `.deb`/`.rpm`），或者使用 Go 直接安装：

```bash
go install github.com/colinmarc/hdfs/v2/cmd/hdfs@latest
```

> [!NOTE]
> 尽管主仓库现在已迁移至 `wgzhao/hdfs`，但 Go 模块路径仍保持为
> `github.com/colinmarc/hdfs/v2`。请在 `go install`、`go get` 和 `import`
> 语句中继续使用该路径 —— 它会自动重定向到本仓库，现有用户无需修改导入路径即可升级。

安装完成后，即可像使用 `hadoop fs` 一样使用它：

```bash
hdfs ls /
hdfs mkdir -p /tmp/demo
hdfs put ./data.csv /tmp/demo/data.csv
hdfs cat /tmp/demo/data.csv | head
hdfs df -h
```

它会自动读取你的 Hadoop 配置 —— 关于配置搜索顺序、Tab 自动补全以及用户配置，请参阅[安装命令行客户端](#安装命令行客户端)。

### 作为 Go 库使用

```bash
go get github.com/colinmarc/hdfs/v2
```

```go
package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"

	hdfs "github.com/colinmarc/hdfs/v2"
)

func main() {
	client, err := hdfs.New("namenode:8020")
	if err != nil {
		log.Fatal(err)
	}
	defer client.Close()

	f, err := client.Open("/data/events.json")
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			log.Println("file does not exist")
			return
		}
		log.Fatal(err)
	}
	defer f.Close()

	data, err := io.ReadAll(f)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Print(string(data))
}
```

`FileReader` 实现了 `io.Reader`、`io.ReaderAt`、`io.Seeker` 和 `io.Closer` 接口；`FileWriter` 带内部缓冲，写入完成后**必须**调用 `Close`。

近期为与 `hadoop fs` 对齐并增强诊断能力而新增的 API 包括：`Client.OpenWithOptions`（支持 `SkipChecksum`）、`Client.CreateWithOptions`（覆盖写入、延迟持久化、权限设置）、`FileReader.ChecksumInfo`（`hdfs checksum` 使用的算法名称和序列化校验和）、`Client.CheckAccess`、`Client.Concat`、`Client.ChtimesPartial`、`Client.Namenodes` 以及回收站 API（`Client.MoveToTrash`、`Client.Expunge`、`Client.NewTrashPolicy`、`Client.NewTrashPolicyFromConf` 与 `TrashPolicy`）。`ClientOptions.DatanodeReadTimeout` 用于限制读取等待下一个 DataNode 数据包的超时时间。纠删码（Erasure-coded）元数据可通过 `FileInfo.IsErasureCoded`、`FileInfo.ErasureCodingPolicy` 和 `FileInfo.StoragePolicyID` 查看；对其执行数据 I/O 会返回 `ErrErasureCoded`。

同时还暴露了只读管理 RPC 接口：`Client.GetQuotaUsage`、`Client.GetErasureCodingPolicies`/`GetErasureCodingPolicy`/`GetErasureCodingCodecs`、`Client.ListEncryptionZones`、`Client.GetStoragePolicies`/`GetStoragePolicy`、`Client.GetDatanodeReport`、`Client.GetReplicatedBlockStats`、`Client.GetECBlockGroupStats`、`Client.SafeMode`、`Client.HAServiceState` 以及 `Client.SnapshotDiff`。

## 功能概览

| 功能特性 | Go 库 | `hdfs` CLI |
| -------- | :---: | :--------: |
| 读取、写入、追加 | 支持 | `get`、`put`、`appendToFile` |
| 带 `hflush`/`hsync` 语义的缓冲写入 | 支持 | — |
| Kerberos (DIGEST-MD5) | 支持 | 支持 |
| 支持自动续期的 Delegation Token | 支持 | 支持 |
| SASL integrity / AES-CTR privacy | 支持 | 支持 |
| 加密区（基于 KMS 的透明数据加密 TDE） | 支持 | 透明支持 |
| 快照（Snapshots） | 支持 | 支持 |
| POSIX ACL | 支持 | `getfacl`、`setfacl` |
| 扩展属性（xattrs） | 支持 | `getfattr`、`setfattr` |
| 校验和、截断、`setrep`、`statfs` | 支持 | 支持 |
| `hadoop fs` 参数与输出格式 | — | 支持（`-D`、`du`、`count`、`ls -e` 等） |
| 纠删码（Erasure-coded）文件 | 仅元数据 | 仅元数据（I/O 时快速失败） |
| 回收站（`.Trash/Current`、检查点、`expunge`） | 支持 | 支持 |
| 只读管理命令 | 支持 | `dfsadmin`、`ec`、`crypto`、`storagepolicies`、`haadmin`、`snapshotDiff` |
| 并发 `put`/`get`/`cp`（`-t`、`-q`） | — | 支持 |
| 通配符展开、Bash 自动补全 | — | 支持 |

## 写入与数据同步

`FileWriter` 带有缓冲；在所有数据写入完成后，请调用一次 `Close`。以下两个方法分别对应 Java 客户端的 `hflush` 和 `hsync` 语义：

* `FileWriter.Sync()` 对应 `hflush`：将所有已缓冲的数据附带 sync 标志发送到 DataNode，并等待整个写入流水线确认，从而使新读取方立即可见这些数据。但 NameNode 上记录的文件长度（即 `Stat` 返回的长度）不会更新。
* `FileWriter.Hsync()` 对应 `hsync`：行为与 `Sync` 相同，同时还会额外调用 NameNode 的 `fsync` RPC，将当前文件长度持久化到 NameNode，使 `Stat` 立即可见最新长度。

这两个方法都可能因网络阻塞，并在设置了超时时间时返回超时错误。它们都不能替代 `Close` —— 所有数据写入完成后仍必须调用 `Close`。`FileWriter.Flush()` 仅将缓冲数据刷新到 DataNode；与 `Sync` 不同，它不会让数据对读取方可见。

```go
w, _ := client.Create("/tmp/job-output")
w.Write([]byte("checkpoint 1\n"))
w.Sync() // 即使尚未 Close，新读取方也能看到该检查点
```

默认情况下，写入过程中如果某个 DataNode 发生故障，客户端会快速失败（fail-fast）：writer 会停止接收数据，且 `Close` 会返回 `ErrWritePipelineFailed`，而不会提交一个被截断的不完整文件。可以使用 `IsErrWritePipelineFailed` 进行判断，并调用 `Abandon` 放弃已部分写入的数据块，然后再重试或删除该文件。如果希望启用尽力而为的流水线恢复（best-effort recovery），可以设置 `ClientOptions.DatanodeRecovery`：客户端会将故障 DataNode 从流水线中移除，通过恢复握手重新连接剩余副本，重放未确认的数据包并继续写入 —— 这是 Java 客户端行为的一个子集。`hdfs` CLI 默认开启该恢复机制；可通过设置 `HDFS_DATANODE_RECOVERY=0` 关闭。

CLI 还会对 DataNode 通信应用空闲读超时（默认为 60 秒，或读取 Hadoop 配置中的 `dfs.client.socket-timeout`），从而在某个 DataNode 卡死时自动故障转移到其他副本，避免命令挂起。

## 加密区

位于 HDFS 加密区内的文件会进行透明的加解密。当 NameNode 返回一个加密文件时，客户端会从集群 `dfs.encryption.key.provider.uri` 指定的 KMS 获取加密的数据加密密钥（DEK），将其解包，并在读取、写入和追加操作中应用 AES-CTR（`AES/CTR/NoPadding`）。命令行客户端同样支持该机制，因此 `hdfs cat`、`put` 和 `get` 可以直接操作加密文件，无需额外改动。

在简单认证（simple-auth）集群上不需要额外的客户端配置。在启用 Kerberos 的集群上，KMS 请求会使用已配置的 `KerberosClient` 通过 SPNEGO 进行认证。目前仅支持 AES-CTR 加密套件。

## 性能

由于无需等待 JVM 启动，命令行工具比 `hadoop fs` 快得多：

    $ time hadoop fs -ls / > /dev/null

    real  0m2.218s
    user  0m2.500s
    sys 0m0.376s

    $ time hdfs ls / > /dev/null

    real  0m0.015s
    user  0m0.004s
    sys 0m0.004s

更棒的是，它在类 Unix 系统上还支持路径的 Bash Tab 自动补全。

## `hdfs` 命令行工具

除 Go 库之外，本仓库还包含一个 HDFS 命令行客户端。与库一样，它的主要目标是提供符合 Unix 习惯的直观体验：

    $ hdfs --help
    Usage: hdfs COMMAND
    The flags available are a subset of the POSIX ones, but should behave similarly.

    Global options (accepted before or after the command):
      -D<key>=<value>  Override a Hadoop configuration property
      -fs <URI>        Override fs.defaultFS
      -conf <FILE>     Load an additional Hadoop XML configuration file

    Valid commands:
      ls [-CadhqRrStuUe] [FILE]...
      rm [-f] [-r|-R] [-skipTrash] [-safely] FILE...
      expunge [-immediate]
      mv [-nT] SOURCE... DEST
      mkdir [-p] FILE...
      touch [-a] [-m] [-t TIMESTAMP] [-c] FILE...
      touchz FILE...
      chmod [-R] MODE FILE...
      chown [-R] OWNER[:GROUP] FILE...
      chgrp [-R] GROUP FILE...
      cat [-ignoreCrc] SOURCE...
      head [-n LINES | -c BYTES] SOURCE...
      tail [-f [-s MILLIS]] [-n LINES | -c BYTES] SOURCE...
      test [-defrszw] FILE...
      du [-svhx] FILE...
      df [-h] [FILE]...
      count [-qhvuexs] [-t TYPES] FILE...
      stat [FORMAT] FILE...
      find [FILE...] [-name PATTERN] [-iname PATTERN] [-print | -print0]
      checksum [-v] FILE...
      text [-ignoreCrc] SOURCE...
      get [-f] [-p] [-ignoreCrc] [-t THREADS] [-q QUEUE] SOURCE... DEST
      getmerge [-nl] [-skip-empty-file] SOURCE... DEST
      copyToLocal [-f] [-p] [-ignoreCrc] [-t THREADS] [-q QUEUE] SOURCE... DEST
      put [-f] [-p] [-d] [-l] [-t THREADS] [-q QUEUE] SOURCE... DEST
      copyFromLocal [-f] [-p] [-d] [-l] [-t THREADS] [-q QUEUE] SOURCE... DEST
      moveFromLocal [-f] [-p] [-d] [-l] [-t THREADS] [-q QUEUE] SOURCE... DEST
      moveToLocal SOURCE DEST
      appendToFile SOURCE... DEST
      cp [-f] [-p[topax]] [-d] [-t THREADS] [-q QUEUE] SOURCE... DEST
      rmdir [--ignore-fail-on-non-empty] DIR...
      truncate [-w] SIZE FILE...
      concat TARGET SOURCE...
      lsr [FILE]...
      rmr FILE...
      dus FILE...
      setrep [-Rw] [--skip-missing] REPLICATION FILE...
      allowSnapshot DIR
      disallowSnapshot DIR
      createSnapshot DIR [NAME]
      deleteSnapshot DIR NAME
      renameSnapshot DIR OLD NEW
      snapshotDiff DIR FROM TO
      getfacl [-R] PATH...
      setfacl [-R] {-b|-k} [-m|-x ACL] PATH...
      setfacl [-R] --set ACL PATH...
      getfattr [-R] {-n NAME | -d} [-e ENC] PATH...
      setfattr {-n NAME [-v VALUE] | -x NAME} PATH...
      dfsadmin -report [-live] [-dead] [-decommissioning] [-enteringmaintenance] [-inmaintenance]
      ec -listPolicies | -listCodecs | -getPolicy -path PATH
      crypto -listZones
      storagepolicies -listPolicies | -getStoragePolicy -path PATH
      haadmin -getServiceState NAMENODE
      usage [COMMAND...]

#### `hadoop fs` 兼容性

命令行客户端在可能的情况下尽量遵循 `hadoop fs` 的行为，包括通用配置选项：

```bash
hdfs -Ddfs.client.use.datanode.hostname=true ls /
hdfs -fs hdfs://namenode:8020 ls /tmp
hdfs -conf /path/to/extra-site.xml count /tmp
```

除了基础的 Unix 风格命令外，还支持以下值得注意的标志和命令：

* `ls -C -d -q -S -r -e` —— 仅显示路径、将目录作为普通文件显示、转义不可打印字符、按大小排序、逆序排序以及显示纠删码策略。
* `du -v -x` —— 与 Java 客户端一致的三列输出（逻辑大小、含副本占用空间、路径）、表头行以及排除快照。
* `count -x -s -e` —— 排除快照、显示快照数量以及显示纠删码策略。
* `get -f -p -ignoreCrc`、`put -p -d -l` 与 `cp -p[topax]` —— 覆盖控制、属性保留、直传（不使用临时文件）以及延迟持久化（lazy persist）。
* `touch -a -m -t`、`truncate -w`、`test -r -w`、`tail -f`、`cat -ignoreCrc`、`getmerge -nl -skip-empty-file`、`chmod` 符号模式，以及 `concat`、`lsr`、`rmr` 和 `dus` 命令。
* `put -t/-q`、`get -t/-q` 与 `cp -t/-q` —— 并发文件复制，支持与 Java 客户端一致的线程数和有界工作队列（队列满时会退化为在调用线程中执行复制）。
* `count -t <type>` —— 按存储类型（`DISK`、`SSD`、`ARCHIVE` 等）显示配额列，需配合 `-q` 或 `-u` 使用。
* `dfsadmin -report [-live] [-dead] ...`、`ec -listPolicies/-listCodecs/-getPolicy`、`crypto -listZones`、`storagepolicies -listPolicies/-getStoragePolicy`、`haadmin -getServiceState` 以及 `snapshotDiff <dir> <from> <to>` —— 基于客户端已有 NameNode RPC 构建的只读管理命令。
* 回收站子系统遵循 `fs.trash.interval`（以 NameNode 返回的非零值为准，与 `Trash.moveToAppropriateTrash` 一致）。`rm` 会将条目移至 `/user/<user>/.Trash/Current/<absolute path>`；`rm -skipTrash` 直接删除，`rm -safely` 在文件数超过 `hadoop.shell.safely.delete.limit.num.files` 时请求确认，`expunge [-immediate]` 用于管理回收站检查点。加密区内的回收站不做特殊处理。
* `allowSnapshot` 与 `disallowSnapshot` 补全了快照相关命令。

`checksum` 输出格式与 `hadoop fs -checksum` 一致（`<path>\t<algorithm>\t<hex>`），`get` 默认拒绝覆盖已存在的本地文件，除非指定 `-f`（与 Java 客户端一致）。

暂不支持对纠删码（Erasure-coded）文件进行数据 I/O。元数据操作（`ls`、`stat`、`count`、`chmod`、`mv`、`rm`、快照等）均可正常工作，但对处于纠删码策略下的文件执行打开、追加或创建操作会快速失败并返回 `hdfs.ErrErasureCoded`，避免返回损坏数据。

#### 关于 `ls` 排序标志的说明

与 Unix `ls` 相同，默认按文件名排序。排序标志也与 Unix 对应：

* `-t`：按修改时间排序，最新的在前
* `-c`：按 inode 变更时间（ctime）排序
* `-u`：按最后访问时间排序
* `-U`：不排序；按目录中的原始顺序列出

不过，HDFS 协议仅暴露文件的修改时间和访问时间，没有 ctime。因此：

* `-c` 会回退为按修改时间排序（行为与 `-t` 相同）。
* `-u` 按访问时间排序，但如果在 NameNode 上禁用了访问时间跟踪（`dfs.namenode.accesstime.precision = 0`，默认值），所有访问时间均为 0，此时也会回退为按修改时间排序。注意：开启访问时间跟踪会在每次读文件时触发一次 NameNode 写入，因此生产环境中通常会将其禁用。

同时指定多个时间排序标志时，优先级为 `-U`（不排序）> `-c` > `-u` > `-t`。时间相同时按文件名升序排列。

#### ViewFS 挂载表

命令行工具支持基础的 `viewfs://` 挂载表解析（包括显式的
`viewfs://<mounttable>/path` URI 以及 `fs.defaultFS=viewfs://<mounttable>`）：

* 支持 `fs.viewfs.mounttable.<mt>.link.<prefix>` 最长前缀匹配（含 `link./` 及带尾斜杠的配置键）。
* 支持 `fs.viewfs.mounttable.<mt>.linkFallback`（将目标路径作为 chroot 前缀）。
* 支持 `fs.viewfs.mounttable.<mt>.homedir`，用于解析相对路径以及无参数的 `ls`、`find` 和 `expunge`（`viewfs:///` 映射至 `default` 挂载表）。
* 在匹配挂载点之前先执行路径规范化（解析 `.`/`..`），防止绕过挂载前缀。

限制：

* 仅支持 `hdfs://` 目标；非 HDFS 协议（如 `s3a://`、`oss://`、`file://`）或缺少主机名的目标会直接报错。
* 单条命令仅支持一个目标 nameservice；若参数解析到多个不同的 nameservice（包括与另一 `fs.defaultFS` 混用裸路径），将被拒绝。
* 暂不支持高级 ViewFS 特性（`linkMerge`、`linkMergeSlash`、`linkNfly`、无 `linkFallback` 时的虚拟挂载根目录列举以及跨 nameservice 的 `mv`/`cp`）。
* 对于 `viewfs://` 路径或 `fs.defaultFS` 为 `viewfs://` 时，暂不提供 Shell Tab 自动补全。

## 安装命令行客户端

从 [Releases 页面](https://github.com/wgzhao/hdfs/releases) 下载对应平台的归档包（Linux 和 macOS 为 `.tar.gz`，Windows 为 `.zip`），解压到任意位置即可使用。

在 Linux 上也可以直接安装 Releases 页面提供的 `.deb` 或 `.rpm` 包（会将 `hdfs` 安装到 `/usr/bin/hdfs`，并将 bash 补全脚本安装到 `/usr/share/bash-completion/completions/hdfs`）：

    $ sudo apt install ./hdfs-go_*.deb      # Debian / Ubuntu
    $ sudo dnf install ./hdfs-go-*.rpm      # RHEL / CentOS / Fedora

每个归档包和 Linux 安装包都附带一个 Sigstore 签名包（`.sigstore.json`）。如果已安装 [cosign](https://docs.sigstore.dev/cosign/installation/)，可在运行前验证下载文件：

    $ cosign verify-blob \
        --bundle gohdfs-<version>-linux-amd64.tar.gz.sigstore.json \
        --certificate-identity-regexp 'https://github\.com/wgzhao/hdfs/\.github/workflows/release\.yml@refs/tags/.*' \
        --certificate-oidc-issuer https://token.actions.githubusercontent.com \
        gohdfs-<version>-linux-amd64.tar.gz

客户端会按以下顺序查找 Hadoop 配置文件（`core-site.xml`、`hdfs-site.xml` 和 `mapred-site.xml`）：

1. `HADOOP_CONF_DIR`
2. `$HADOOP_HOME/etc/hadoop`
3. `$HADOOP_HOME/conf`
4. `/etc/hadoop/conf`（仅限 Linux 及其他非 Windows 系统）

只有当配置文件位于其他路径时，才需要手动设置环境变量：

    $ export HADOOP_CONF_DIR="/path/to/hadoop/conf"

在 Windows 上，请使用 `set`（或系统环境变量编辑器）：

    > set HADOOP_CONF_DIR=C:\hadoop\conf

要在 Linux 上全局安装 Tab 自动补全，可将压缩包中的 `bash_completion` 文件复制或软链接到对应目录：

    $ ln -sT bash_completion /etc/bash_completion.d/gohdfs

在未启用 Kerberos 的集群上，默认 HDFS 用户为当前系统登录用户。你可以通过环境变量覆盖该设置：

    $ export HADOOP_USER_NAME=username

该变量同时对命令行客户端和 Go 库的 `hdfs.New` 生效，与官方 Java 客户端在简单认证模式下的行为保持一致。

## 支持的平台

库和命令行客户端均为纯 Go 实现，不依赖 cgo。支持的目标平台如下：

| 操作系统 | 架构 |
| -------- | ---- |
| Linux    | amd64, arm64 |
| macOS    | amd64, arm64 |
| Windows  | amd64, arm64 |

上述所有平台均提供发布归档包（Linux 与 macOS 为 `.tar.gz`，Windows 为 `.zip`），包括原生 Apple Silicon 版本。

## 从源码构建

需要 Go 1.26.9 或更高版本（见 `go.mod`）；请参阅 [Go 安装指南][2]。

    $ git clone https://github.com/wgzhao/hdfs.git
    $ cd hdfs
    $ go build -o hdfs ./cmd/hdfs

如需交叉编译其他平台的可执行文件，可设置 `GOOS` 和 `GOARCH`。例如构建原生 Apple Silicon 二进制文件：

    $ GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 \
        go build -trimpath \
        -ldflags "-X main.version=$(git describe --tags --always)" \
        -o hdfs-darwin-arm64 ./cmd/hdfs

构建 64 位 Windows 版本：

    $ GOOS=windows GOARCH=amd64 CGO_ENABLED=0 \
        go build -o hdfs.exe ./cmd/hdfs

`Makefile` 和相关 Shell 脚本面向 Unix 环境；在 Windows 上请直接调用 `go build` 和 `go test`。

## 在命令行客户端中使用 Kerberos 认证

与 `hadoop fs` 类似，命令行客户端默认在 `/tmp/krb5cc_<uid>` 查找 `ccache` 凭据缓存文件。因此使用 `kinit` 后通常即可直接使用：

    $ kinit bob@EXAMPLE.com
    $ hdfs ls /

如果无法正常工作，请尝试将 `KRB5CCNAME` 环境变量设置为实际的 `ccache` 文件路径。

在 Windows 上，客户端会在 `%ProgramData%\MIT\Kerberos5` 或 `%SystemRoot%` 下查找 `krb5.ini`，并且仅支持 `FILE:` 类型的 ccache。如果 Kerberos 安装在其他位置，请显式设置 `KRB5_CONFIG` 和 `KRB5CCNAME`，例如：

    > set KRB5_CONFIG=C:\ProgramData\MIT\Kerberos5\krb5.ini
    > set KRB5CCNAME=FILE:C:\Users\me\krb5cc
    > hdfs ls /

macOS 默认可能将 Kerberos 凭据保存在内存 `API:` 缓存中；遇到这种情况时，请将 `KRB5CCNAME` 指向一个 `FILE:` ccache。

## 在命令行客户端中使用 Delegation Token

在启用了 Kerberos 的集群上，如果反复执行 `kinit` 不太现实（例如在长时运行任务或 CI 流水线中），可以改用 HDFS Delegation Token 进行认证。先从集群获取令牌（例如使用 `hdfs fetchdt`），然后将 `HADOOP_TOKEN_FILE_LOCATION` 指向该令牌文件：

    $ hdfs fetchdt /tmp/dt.token
    $ export HADOOP_TOKEN_FILE_LOCATION=/tmp/dt.token
    $ hdfs ls /

该令牌同时用于 NameNode 认证（SASL DIGEST-MD5）和 DataNode 块访问。客户端会在后台自动续期令牌（在剩余有效期的二分之一处续期），因此获取一次令牌即可在长时运行进程的整个生命周期内持续有效，最长不超过集群配置的 `dfs.namenode.delegation.token.max-lifetime`。

Go 库用户同样可以使用令牌：直接传入 `ClientOptions.Token`，或通过 `Client.GetDelegationToken`、`Client.RenewDelegationToken` 和 `Client.CancelDelegationToken` 以编程方式创建、续期或取消令牌。若要复用令牌文件，可使用 `LoadDelegationTokenFile` 加载：

    token, err := hdfs.LoadDelegationTokenFile("/tmp/dt.token")
    if err != nil {
        log.Fatal(err)
    }

    client, err := hdfs.NewClient(hdfs.ClientOptions{
        Addresses: []string{"namenode:9000"},
        Token:     token,
    })

## 开发与测试

    $ make            # 构建 ./hdfs 二进制文件
    $ make test       # 构建、运行 Go 测试，随后运行 bats CLI 测试

仓库根目录下的 Go 测试属于端到端测试：需要一个可通过 `HADOOP_CONF_DIR`（或 `HADOOP_HOME`）访问的 HDFS 集群，以及由 `.github/scripts/fixtures.sh` 创建的测试数据。`.github/workflows/tests.yml` 中的 CI 工作流会在运行这些测试前下载并启动一个本地 Hadoop 集群。`hadoopconf` 和 `internal/` 包中的测试则无需集群即可直接运行：

    $ go test ./hadoopconf ./internal/...

完整的开发流程请参阅 [CONTRIBUTING.md](CONTRIBUTING.md)。

## 兼容性

本库使用 HDFS "Version 9" 协议，适用于基于 Hadoop 2.2.x 及以上版本以及 3.x 系列的发行版。

## 参与贡献

欢迎提交 Bug 报告、功能建议和 Pull Request。如果提交 Bug 报告，请附上你的 Hadoop 版本、客户端认证配置方式（简单认证、Kerberos 或 Delegation Token）以及完整的错误信息。构建与测试说明请参阅 [CONTRIBUTING.md](CONTRIBUTING.md)。

## 致谢

本项目深受 [snakebite][3] 的启发。

[1]: https://pkg.go.dev/github.com/colinmarc/hdfs/v2
[2]: https://golang.org/doc/install
[3]: https://github.com/spotify/snakebite
