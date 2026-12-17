HADOOP_COMMON_PROTOS = $(shell find internal/protocol/hadoop_common -name '*.proto')
HADOOP_HDFS_PROTOS = $(shell find internal/protocol/hadoop_hdfs -name '*.proto')
GENERATED_PROTOS = $(shell echo "$(HADOOP_HDFS_PROTOS) $(HADOOP_COMMON_PROTOS)" | sed 's/\.proto/\.pb\.go/g')
SOURCES = $(shell find . -name '*.go') $(GENERATED_PROTOS)

# Protobuf needs one of these for every 'import "foo.proto"' in .protoc files.
PROTO_MAPPING = MSecurity.proto=github.com/colinmarc/hdfs/v2/internal/protocol/hadoop_common

TAG ?= $(shell git describe --tag)
ARCH = $(shell go env GOOS)-$(shell go env GOARCH)
RELEASE_NAME = hdfs-go-$(TAG)-$(ARCH)

all: hdfs-go

%.pb.go: $(HADOOP_HDFS_PROTOS) $(HADOOP_COMMON_PROTOS)
	echo $(HADOOP_COMMON_PROTOS)
	protoc --go_out=internal/protocol/hadoop_common --go_opt=paths=source_relative -Iinternal/protocol/hadoop_common -Iinternal/protocol/hadoop_hdfs $(HADOOP_COMMON_PROTOS)
	protoc --go_out=internal/protocol/hadoop_hdfs --go_opt=paths=source_relative -Iinternal/protocol/hadoop_common -Iinternal/protocol/hadoop_hdfs $(HADOOP_HDFS_PROTOS)

clean-protos:
	find . -name *.pb.go | xargs rm

hdfs-go: clean $(SOURCES)
	go build -ldflags "-X main.version=$(TAG)" ./cmd/hdfs-go

install: $(SOURCES)
	go install -ldflags "-X main.version=$(TAG)" ./cmd/hdfs-go

# The race detector plus SASL privacy/integrity encryption can push the
# root package past 30s, so leave enough headroom for the secure jobs.
test: hdfs-go
	go test -v -race -timeout 300s ./...
	bats ./cmd/hdfs-go/test/*.bats

clean:
	rm -f ./hdfs-go ./hdfs
	rm -rf hdfs-go-* gohdfs-*

release: hdfs-go
	mkdir -p $(RELEASE_NAME)
	cp hdfs-go README.md LICENSE.txt cmd/hdfs-go/bash_completion $(RELEASE_NAME)/
	tar -cvzf $(RELEASE_NAME).tar.gz $(RELEASE_NAME)

.PHONY: all clean clean-protos install test release
