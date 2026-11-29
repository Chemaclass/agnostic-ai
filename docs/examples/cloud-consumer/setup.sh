#!/bin/sh
set -eu
revision=v0.100.0
bin_dir="$PWD/.tools/$revision"
if [ ! -x "$bin_dir/agnostic-ai" ]; then
    mkdir -p "$bin_dir"
    GOBIN="$bin_dir" go install "github.com/chemaclass/agnostic-ai/cmd/agnostic-ai@$revision"
fi
PATH="$bin_dir:$PATH" agnostic-ai project --check
