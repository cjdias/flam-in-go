// Command basics walks through the disks of flam: the memory and local
// disks every application has, a local disk restricted to a root
// directory, and the file operations of a disk, which is an afero.Fs, so
// that the code using it runs unchanged on the file system, in memory in
// its tests, or on a bucket.
//
// Run it from the root of the repository:
//
//	go run ./examples/disk/basics
//
// It needs no external service: the local disk is restricted to a
// temporary directory, removed at the end.
package main

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"

	"github.com/spf13/afero"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/disk"
	"github.com/cjdias/flam-in-go/pkg/flam/disk/disks/local"
	"github.com/cjdias/flam-in-go/pkg/flam/disk/disks/memory"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
)

func main() {
	root, err := os.MkdirTemp("", "flam-disk-*")
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(root) }()

	// The disks are configured at disk.DiskConfigPath, one configuration
	// per disk id, whose driver field names the driver creating it. The
	// disk bundles, core bundles registered by app.New, already configure
	// two disks: "memory", of the memory driver, and "local", of the local
	// driver, the whole file system. This adds "data", a local disk
	// restricted to the temporary directory. In YAML:
	//
	//	flam:
	//	  disk:
	//	    disks:
	//	      data:
	//	        driver: flam.disk.disks.driver.local
	//	        root: /tmp/flam-disk-123
	a := app.New(container.Bag{
		disk.DiskConfigPath: container.Bag{
			"data": container.Bag{
				factory.ConfigFieldDriver: local.Driver,
				local.ConfigFieldRoot:     root,
			},
		},
	})
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	if err := a.Invoke(func(disks flam.IDiskFactory) error { return run(disks, root) }); err != nil {
		log.Fatal(err)
	}
}

// run uses the disk factory of the container, which creates each disk on
// first use, from its configuration, and keeps it for the next calls. The
// disk bundle closes the factory, and so the disks, when the application
// closes.
func run(disks flam.IDiskFactory, root string) error {
	fmt.Println("1. The configured disks:", disks.Available())

	// 2. The memory disk holds its files in memory: fast, isolated, lost
	// with the disk, as wanted for tests and scratch work.
	mem, err := disks.Get(memory.Id)
	if err != nil {
		return err
	}
	fmt.Printf("2. Disk %q is a %s\n", mem.Id(), mem.Name())
	if err := useDisk(mem); err != nil {
		return err
	}

	// 3. The same code runs on the restricted local disk: its paths are
	// relative to its root, so "/reports/2026.txt" is a file of the
	// temporary directory.
	data, err := disks.Get("data")
	if err != nil {
		return err
	}
	fmt.Printf("3. Disk %q is a %s\n", data.Id(), data.Name())
	if err := useDisk(data); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(root, "reports", "2026.txt")); err == nil {
		fmt.Println("   the file is in the root directory on the file system")
	}

	// 4. A path escaping the root, such as with "..", is refused as a
	// missing file: a restricted disk cannot reach the files outside its
	// root, so that a path coming from a user cannot escape it.
	_, err = data.Open("../../etc/hosts")
	fmt.Println("4. Opening ../../etc/hosts on the restricted disk: errors.Is(fs.ErrNotExist) =", errors.Is(err, fs.ErrNotExist))

	// 5. The unrestricted "local" disk is the whole file system, as the
	// os package sees it.
	whole, err := disks.Get(local.Id)
	if err != nil {
		return err
	}
	content, err := afero.ReadFile(whole, filepath.Join(root, "reports", "2026.txt"))
	if err != nil {
		return err
	}
	fmt.Printf("5. The %q disk reads the file by its full path: %q\n", whole.Id(), content)

	// 6. Get on an id without configuration fails with factory errors.
	_, err = disks.Get("missing")
	fmt.Println("6. Getting an unknown disk: errors.Is(factory.ErrUnknownID) =", errors.Is(err, factory.ErrUnknownID))
	return nil
}

// useDisk works on any disk, as an afero.Fs, with the file operations of
// the os package: directories, files, renaming, listing and walking.
func useDisk(d flam.IDisk) error {
	if err := d.MkdirAll("/reports/archive", 0o755); err != nil {
		return err
	}
	if err := afero.WriteFile(d, "/reports/2026.txt", []byte("revenue: 42"), 0o644); err != nil {
		return err
	}
	if err := afero.WriteFile(d, "/reports/draft.txt", []byte("tbd"), 0o644); err != nil {
		return err
	}
	if err := d.Rename("/reports/draft.txt", "/reports/archive/draft.txt"); err != nil {
		return err
	}

	content, err := afero.ReadFile(d, "/reports/2026.txt")
	if err != nil {
		return err
	}
	fmt.Printf("   read /reports/2026.txt: %q\n", content)

	info, err := d.Stat("/reports/2026.txt")
	if err != nil {
		return err
	}
	fmt.Printf("   stat: %d bytes, mode %v\n", info.Size(), info.Mode().Perm())

	exists, err := afero.Exists(d, "/reports/draft.txt")
	if err != nil {
		return err
	}
	fmt.Println("   /reports/draft.txt exists after the rename:", exists)

	// afero.Walk visits the tree, in lexical order, as filepath.Walk.
	return afero.Walk(d, "/reports", func(path string, info fs.FileInfo, err error) error {
		if err != nil {
			return err
		}
		kind := "file"
		if info.IsDir() {
			kind = "dir "
		}
		fmt.Printf("   walk: %s %s\n", kind, filepath.ToSlash(path))
		return nil
	})
}
