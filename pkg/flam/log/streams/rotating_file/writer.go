package rotatingfile

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/afero"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

// writer is the writer of a rotating file stream, appending each line to
// the file of the day of its entry. It is not safe for concurrent use: its
// stream serializes its writes and its Close.
type writer struct {
	id       string
	diskID   string
	disk     flam.IDisk
	path     string // holding DatePlaceholder
	mode     os.FileMode
	maxFiles int // zero to keep every file

	file  afero.File // of the date below
	year  int
	month time.Month
	day   int
}

// WriteLine writes the line to the file of the day of the timestamp, in
// its location, opening it first when it is not the file of the last
// write. It fails with ErrOpen, writing nothing, when that file cannot be
// opened, and tries again on the next write.
func (w *writer) WriteLine(
	timestamp time.Time,
	line string,
) error {
	if year, month, day := timestamp.Date(); year != w.year || month != w.month || day != w.day {
		if err := w.rotate(writerWriteMessage, timestamp); err != nil {
			return err
		}
	}
	_, err := w.file.WriteString(line)
	return err
}

// Close closes the file of the day.
func (w *writer) Close() error {
	return w.file.Close()
}

// writerWriteMessage is the message of the errors returned by Write.
const writerWriteMessage = "unable to rotate log file"

// rotate opens the file of the day of now, then closes the previous one,
// whose error is dropped, as its entries were written already. It fails
// with ErrOpen and the message, keeping the previous file, when the file
// cannot be opened.
func (w *writer) rotate(
	message string,
	now time.Time,
) error {
	path := strings.Replace(w.path, DatePlaceholder, now.Format(DateFormat), 1)
	file, err := w.disk.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, w.mode)
	if err != nil {
		return newErrOpen(message, w.id, w.diskID, path, err)
	}
	if w.file != nil {
		_ = w.file.Close() // written already
	}
	w.file = file
	w.year, w.month, w.day = now.Date()
	w.prune(path)
	return nil
}

// prune removes, when the maximum number of files is positive, the files
// of the path of the oldest dates beyond that number, but the file opened
// at the path given. The errors are dropped, as the entries are written
// whatever the files kept: a file failing to be removed is removed by a
// later prune.
func (w *writer) prune(
	opened string,
) {
	if w.maxFiles == 0 {
		return
	}
	// the path is cleaned, as the names matched are
	prefix, suffix, _ := strings.Cut(filepath.Clean(w.path), DatePlaceholder)
	opened = filepath.Clean(opened)
	// the pattern cannot be malformed, its special characters escaped
	matches, _ := afero.Glob(w.disk, writerEscapeGlob(prefix)+writerDateGlob+writerEscapeGlob(suffix))

	// the names are sorted by date, as the dates of the layout are sorted
	// as strings
	var files []string
	for _, name := range matches {
		date := strings.TrimSuffix(strings.TrimPrefix(name, prefix), suffix)
		if _, err := time.Parse(DateFormat, date); err == nil {
			files = append(files, name)
		}
	}
	slices.Sort(files)
	for _, name := range files[:max(len(files)-w.maxFiles, 0)] {
		if name != opened {
			_ = w.disk.Remove(name)
		}
	}
}

// writerDateGlob is the glob pattern of the dates of the DateFormat layout.
const writerDateGlob = "[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]"

// writerEscapeGlob returns the text with the special characters of the
// glob patterns escaped as character classes, which works whatever the
// path separator, a backslash being one on Windows.
func writerEscapeGlob(
	text string,
) string {
	var b strings.Builder
	for _, r := range text {
		if strings.ContainsRune("*?[", r) {
			b.WriteByte('[')
			b.WriteRune(r)
			b.WriteByte(']')
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
