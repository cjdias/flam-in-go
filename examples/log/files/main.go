// Command files shows the logger of flam writing to files: a file stream,
// appending every entry to a single file, and a rotating file stream,
// appending each entry to the file of its day and removing the files of
// the oldest days, both on a disk of flam restricted to a directory.
//
// Run it from the root of the repository:
//
//	go run ./examples/log/files
//
// It needs no external service: the files are written in a temporary
// directory, printed, then removed.
package main

import (
	"fmt"
	stdlog "log"
	"os"
	"path/filepath"
	"time"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/disk"
	"github.com/cjdias/flam-in-go/pkg/flam/disk/disks/local"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/log"
	"github.com/cjdias/flam-in-go/pkg/flam/log/serializers/stringify"
	"github.com/cjdias/flam-in-go/pkg/flam/log/streams/file"
	rotatingfile "github.com/cjdias/flam-in-go/pkg/flam/log/streams/rotating_file"
)

func main() {
	if err := run(); err != nil {
		stdlog.Fatal(err)
	}
}

// run is the example, returning its failure, so that the deferred
// removal of the temporary directory happens before the program exits.
func run() error {
	dir, err := os.MkdirTemp("", "flam-log-files-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	fmt.Println("writing the logs in", dir)

	// The rotating file stream keeps max_files files: the files of three
	// earlier days are written here, as left by earlier runs, so that the
	// stream has some to remove when it opens the file of today.
	for days := 3; days >= 1; days-- {
		day := time.Now().AddDate(0, 0, -days).Format(rotatingfile.DateFormat)
		name := filepath.Join(dir, fmt.Sprintf("daily-%s.log", day))
		if err := os.WriteFile(name, []byte("an entry of "+day+"\n"), 0o600); err != nil {
			return err
		}
	}
	fmt.Println("files before boot:", list(dir))

	// The file streams write on a disk of the disk factory of flam,
	// local.Id ("local", the whole file system) unless their disk field
	// says otherwise. The "logs" disk configured here is a local disk
	// restricted to the temporary directory with local.ConfigFieldRoot:
	// the paths of the streams are relative to it, and cannot escape it.
	// The equivalent YAML is:
	//
	//	flam:
	//	  disk:
	//	    disks:
	//	      logs: {driver: flam.disk.disks.driver.local, root: /tmp/flam-log-files-...}
	//	  log:
	//	    flusher:
	//	      period: 0
	//	    streams:
	//	      audit:
	//	        driver: flam.log.streams.driver.file
	//	        disk: logs
	//	        path: audit.log
	//	        mode: "0640"
	//	        channels: [audit]
	//	      daily:
	//	        driver: flam.log.streams.driver.rotating_file
	//	        disk: logs
	//	        path: daily-%s.log
	//	        max_files: 2
	//	        serializer: stringify
	//	        level: debug
	values := container.Bag{}
	settings := map[string]any{
		disk.DiskConfigPath + ".logs": container.Bag{
			factory.ConfigFieldDriver: local.Driver,
			local.ConfigFieldRoot:     dir,
		},

		// the example flushes the logger itself before reading the files
		log.FlusherPeriodConfigPath: 0,

		// The "audit" stream appends the entries of the "audit" channel,
		// and the broadcast ones, to audit.log, with the json serializer,
		// the default of the file streams, as files are usually read by
		// log collectors. The file is created when missing, with the
		// permission bits of file.ConfigFieldMode (0600 unless set, so
		// that only the owner reads the entries), but its directory is
		// not.
		log.StreamConfigPath + ".audit": container.Bag{
			factory.ConfigFieldDriver: file.Driver,
			file.ConfigFieldDisk:      "logs",
			file.ConfigFieldPath:      "audit.log",
			file.ConfigFieldMode:      "0640",
			file.ConfigFieldChannels:  []any{"audit"},
		},

		// The "daily" stream appends each entry to the file of the day of
		// its timestamp: rotatingfile.DatePlaceholder ("%s") in the path
		// is replaced by the date, in the rotatingfile.DateFormat layout.
		// With max_files 2, each time it opens a file it removes the files
		// of the oldest days beyond two, today's included. It listens to
		// no channel, so it keeps the broadcast entries only, whatever
		// its level.
		log.StreamConfigPath + ".daily": container.Bag{
			factory.ConfigFieldDriver:          rotatingfile.Driver,
			rotatingfile.ConfigFieldDisk:       "logs",
			rotatingfile.ConfigFieldPath:       "daily-" + rotatingfile.DatePlaceholder + ".log",
			rotatingfile.ConfigFieldMaxFiles:   2,
			rotatingfile.ConfigFieldSerializer: stringify.Id,
			rotatingfile.ConfigFieldLevel:      "debug",
		},
	}
	for path, value := range settings {
		if err := values.Set(path, value); err != nil {
			return err
		}
	}

	a := app.New(values)
	defer func() {
		if err := a.Close(); err != nil {
			stdlog.Println("close:", err)
		}
	}()

	// Booting creates the streams, which open their files at once: the
	// rotating stream opens the file of today and removes the oldest.
	if err := a.Boot(); err != nil {
		return err
	}
	fmt.Println("files after boot: ", list(dir))

	err = a.Invoke(func(logger flam.ILogger) error {
		fmt.Println("\nlogging four entries")
		logger.BroadcastInfo("service started", container.Bag{"version": "1.2.0"})
		logger.SignalNotice("audit", "user logged in", container.Bag{"user": "ana"})
		logger.SignalDebug("cache", "cache warmed", container.Bag{"keys": 120})
		logger.BroadcastError("disk almost full", container.Bag{"free": "2%"})
		// The logger keeps the entries until flushed: the files are still
		// empty until then.
		return logger.Flush()
	})
	if err != nil {
		return err
	}

	// The files are read back with the os package: the "logs" disk
	// restricts flam, not the other code of the program.
	fmt.Println()
	for _, name := range list(dir) {
		path := filepath.Join(dir, name)
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		fmt.Printf("--- %s (%v)\n%s", name, info.Mode().Perm(), content)
	}
	return nil
}

// list returns the names of the files of the directory.
func list(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}
