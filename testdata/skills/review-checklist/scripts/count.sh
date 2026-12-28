#!/bin/sh
# Prints the number of changed lines of the last commit.
git show --format= --numstat | awk '{ n += $1 + $2 } END { print n + 0 }'
