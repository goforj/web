//go:build !darwin

package webindex

import "os"

// candidateSyncGroup retains the native per-file durability boundary on this platform.
type candidateSyncGroup struct{}

// sync makes every candidate durable before the transaction can publish.
func (*candidateSyncGroup) sync(f *os.File) error { return f.Sync() }

// flush needs no additional work after each file has synced.
func (*candidateSyncGroup) flush() error { return nil }

// close has no platform-specific handles to release.
func (*candidateSyncGroup) close() error { return nil }
