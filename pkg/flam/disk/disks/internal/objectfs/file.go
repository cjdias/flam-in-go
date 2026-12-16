package objectfs

import (
	"context"
	"io"
	"io/fs"
	"os"
	"time"

	"github.com/spf13/afero"
	"github.com/spf13/afero/mem"
)

// newFile returns the file of the name, over the object of the key of the
// store, holding the content, modified at the time, for the flags of
// OpenFile, writing its content to the object on Sync and Close when
// dirty, as created or truncated, or once written to. The first writing of
// a file created with O_CREATE and O_EXCL creates the object only when no
// object of the key exists, failing with [fs.ErrExist] otherwise.
func newFile(
	store Store,
	name string,
	key string,
	data []byte,
	modTime time.Time,
	flag int,
	dirty bool,
) afero.File {
	content := mem.CreateFile(name)
	mem.SetMode(content, filePerm)
	handle := mem.NewFileHandle(content)
	_, _ = handle.Write(data) // an open handle does not fail
	mem.SetModTime(content, modTime)
	if flag&(os.O_WRONLY|os.O_RDWR) == 0 {
		handle = mem.NewReadOnlyFileHandle(content)
	} else if flag&os.O_APPEND == 0 {
		_, _ = handle.Seek(0, io.SeekStart) // an open handle does not fail
	}
	return &file{
		File:      handle,
		store:     store,
		key:       key,
		dirty:     dirty,
		exclusive: dirty && flag&os.O_CREATE != 0 && flag&os.O_EXCL != 0,
	}
}

// file is a file of a disk, its content held in memory by an
// [afero/mem.File], written to the object of its key by Sync and Close
// when dirty: created, truncated or written to since its last writing.
// The first writing of an exclusive file creates the object, unless one
// exists already.
type file struct {
	*mem.File

	store     Store
	key       string
	dirty     bool
	exclusive bool
	closed    bool
}

// compile time check that *file implements afero.File
var _ afero.File = (*file)(nil)

// Write writes to the content of the file, making it dirty.
func (f *file) Write(
	b []byte,
) (int, error) {
	n, err := f.File.Write(b)
	f.touch(n, err)
	return n, err
}

// WriteAt writes to the content of the file at the offset, making it
// dirty.
func (f *file) WriteAt(
	b []byte,
	off int64,
) (int, error) {
	n, err := f.File.WriteAt(b, off)
	f.touch(n, err)
	return n, err
}

// WriteString writes the string to the content of the file, making it
// dirty.
func (f *file) WriteString(
	s string,
) (int, error) {
	return f.Write([]byte(s))
}

// Truncate changes the size of the content of the file, making it dirty.
func (f *file) Truncate(
	size int64,
) error {
	err := f.File.Truncate(size)
	f.touch(0, err)
	return err
}

// Close writes the content of the file to its object, when dirty, and
// closes the file, even when the writing fails.
func (f *file) Close() error {
	if f.closed {
		return pathError("close", f.Name(), fs.ErrClosed)
	}
	f.closed = true
	err := f.write("close")
	_ = f.File.Close() // does not fail
	return err
}

// Sync writes the content of the file to its object, when dirty.
func (f *file) Sync() error {
	if f.closed {
		return pathError("sync", f.Name(), fs.ErrClosed)
	}
	return f.write("sync")
}

// touch makes the file dirty when the change of its content of n bytes,
// failing with err, did change it.
func (f *file) touch(
	n int,
	err error,
) {
	if err == nil || n > 0 {
		f.dirty = true
	}
}

// write writes the content of the file to its object, when dirty, failing
// with the error of the operation, the file staying dirty, or else
// becoming clean. The object of an exclusive file is created, unless one
// exists already, failing then with an error wrapping [fs.ErrExist], the
// file staying exclusive until its object is created.
func (f *file) write(
	op string,
) error {
	if !f.dirty {
		return nil
	}
	data, _ := io.ReadAll(mem.NewReadOnlyFileHandle(f.Data())) // a new handle does not fail
	write := f.store.Write
	if f.exclusive {
		write = f.store.Create
	}
	if err := write(context.Background(), f.key, data); err != nil {
		return pathError(op, f.Name(), err)
	}
	f.dirty, f.exclusive = false, false
	return nil
}
