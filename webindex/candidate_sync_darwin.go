//go:build darwin

package webindex

import (
	"bytes"
	"errors"
	"os"
	"sync"

	"golang.org/x/sys/unix"
)

// candidateSyncGroup coalesces the drive-cache flush for a set of candidates on one local APFS volume.
type candidateSyncGroup struct {
	mu      sync.Mutex
	files   []*os.File
	volumes map[int32]*os.File
}

// sync retains a candidate handle so source verification can start as soon as all private writes finish.
func (g *candidateSyncGroup) sync(f *os.File) error {
	if g == nil {
		return f.Sync()
	}
	fd, err := unix.FcntlInt(f.Fd(), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		return f.Sync()
	}
	g.mu.Lock()
	g.files = append(g.files, os.NewFile(uintptr(fd), f.Name()))
	g.mu.Unlock()
	return nil
}

// syncFile sends one file's data to storage and records its local APFS volume for the shared hardware flush.
func (g *candidateSyncGroup) syncFile(f *os.File) error {
	var fs unix.Statfs_t
	var st unix.Stat_t
	fd := int(f.Fd())
	if unix.Fstatfs(fd, &fs) != nil || fs.Flags&unix.MNT_LOCAL == 0 || string(bytes.TrimRight(fs.Fstypename[:], "\x00")) != "apfs" || unix.Fstat(fd, &st) != nil {
		return f.Sync()
	}
	for {
		err := unix.Fsync(fd)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return err
		}
		break
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.volumes == nil {
		g.volumes = map[int32]*os.File{}
	}
	if _, ok := g.volumes[st.Dev]; ok {
		return nil
	}
	g.volumes[st.Dev] = f
	return nil
}

// flush issues the full drive-cache flush after every member has completed fsync.
func (g *candidateSyncGroup) flush() error {
	var syncs sync.WaitGroup
	failures := make([]error, len(g.files))
	for i, f := range g.files {
		syncs.Go(func() { failures[i] = g.syncFile(f) })
	}
	syncs.Wait()
	if err := errors.Join(failures...); err != nil {
		return err
	}
	for _, f := range g.volumes {
		if err := f.Sync(); err != nil {
			return err
		}
	}
	return nil
}

// close releases the volume handles even when another candidate failed preparation.
func (g *candidateSyncGroup) close() error {
	var err error
	for _, f := range g.files {
		err = errors.Join(err, f.Close())
	}
	return err
}
