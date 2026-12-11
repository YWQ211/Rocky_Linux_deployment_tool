//go:build !linux

package core

import "os"

func networkOwned(info os.FileInfo) bool { return true }
