// Command factory shows an application working with several disks
// through the disk factory: configuring disks of several drivers,
// getting, generating, storing and removing them, copying files from one
// disk to another, and adding a disk driver of your own, here a read-only
// view of a directory, provided to the factory by a creator.
//
// Run it from the root of the repository:
//
//	go run ./examples/disk/factory
//
// It needs no external service: the directories it uses are temporary,
// removed at the end.
package main

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/afero"
	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/disk"
	"github.com/cjdias/flam-in-go/pkg/flam/disk/disks/local"
	"github.com/cjdias/flam-in-go/pkg/flam/disk/disks/memory"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
)

// readOnlyDriver is the driver name of the disks of the custom driver
// below, held by the driver field of their configuration, as the drivers
// of flam name theirs.
const readOnlyDriver = "example.disk.driver.readonly"

// readOnlyFieldDir is the field of a read-only disk configuration holding
// the directory the disk shows.
const readOnlyFieldDir = "dir"

// namedDisk is an afero.Fs with the Id method a flam.IDisk needs: the
// custom driver makes its disks of a read-only afero.Fs, refusing every
// change, and main stores one made of a memory afero.Fs. A disk
// implementing io.Closer is closed by the factory when removed; this one
// holds nothing to release.
type namedDisk struct {
	afero.Fs

	id string
}

func (d namedDisk) Id() string { return d.id }

// readOnlyCreator is the flam.IDiskCreator of the custom driver. The disk
// factory asks each creator of the disk.DiskCreatorGroup group, in turn,
// whether it accepts a disk configuration, and has the first accepting it
// create the disk.
type readOnlyCreator struct{}

// Accept accepts the configurations naming the driver. The bag is a copy
// of the disk configuration, made for the call.
func (readOnlyCreator) Accept(cfg flam.IBag) bool {
	return cfg.String(factory.ConfigFieldDriver) == readOnlyDriver
}

// Create creates the disk. The factory sets the id field of the
// configuration to the id of the disk, which the disk must return from
// its Id method, so that the factory can check it.
func (readOnlyCreator) Create(cfg flam.IBag) (flam.IDisk, error) {
	dir := cfg.String(readOnlyFieldDir)
	if dir == "" {
		return nil, fmt.Errorf("read-only disk %q: the %q field is required", cfg.String(factory.ConfigFieldId), readOnlyFieldDir)
	}
	return namedDisk{
		Fs: afero.NewReadOnlyFs(afero.NewBasePathFs(afero.NewOsFs(), dir)),
		id: cfg.String(factory.ConfigFieldId),
	}, nil
}

func main() {
	templates, err := os.MkdirTemp("", "flam-templates-*")
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(templates) }()
	uploads, err := os.MkdirTemp("", "flam-uploads-*")
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(uploads) }()
	for name, content := range map[string]string{"welcome.txt": "hello {{name}}", "mail/reset.txt": "reset your password"} {
		path := filepath.Join(templates, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			log.Fatal(err)
		}
	}

	// Three disks, of three drivers, along with the default "local" and
	// "memory" disks. In YAML:
	//
	//	flam:
	//	  disk:
	//	    disks:
	//	      cache:     {driver: flam.disk.disks.driver.memory}
	//	      uploads:   {driver: flam.disk.disks.driver.local, root: /tmp/flam-uploads-123}
	//	      templates: {driver: example.disk.driver.readonly, dir: /tmp/flam-templates-123}
	//	      broken:    {driver: example.disk.driver.readonly}
	a := app.New(container.Bag{
		disk.DiskConfigPath: container.Bag{
			"cache":     container.Bag{factory.ConfigFieldDriver: memory.Driver},
			"uploads":   container.Bag{factory.ConfigFieldDriver: local.Driver, local.ConfigFieldRoot: uploads},
			"templates": container.Bag{factory.ConfigFieldDriver: readOnlyDriver, readOnlyFieldDir: templates},
			"broken":    container.Bag{factory.ConfigFieldDriver: readOnlyDriver},
		},
	})
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The creator of the custom driver is provided in the creator group
	// of the disk factory, which collects every creator of the group when
	// it is created. A driver of a library would rather do it in the
	// Register method of its bundle, as the drivers of flam do.
	if err := a.Provide(func() flam.IDiskCreator { return readOnlyCreator{} }, dig.Group(disk.DiskCreatorGroup)); err != nil {
		log.Fatal(err)
	}

	if err := a.Invoke(run); err != nil {
		log.Fatal(err)
	}
}

// run uses the disk factory of the container.
func run(disks flam.IDiskFactory) error {
	// 1. Available lists the configured disks, Stored the disks created
	// so far: none yet, as the factory creates each disk on first use.
	fmt.Println("1. available:", disks.Available(), "stored:", disks.Stored())

	// 2. Get creates a disk on its first call, stores it, and returns the
	// same disk on the next calls.
	templates, err := disks.Get("templates")
	if err != nil {
		return err
	}
	again, err := disks.Get("templates")
	if err != nil {
		return err
	}
	fmt.Println("2. Get returns the stored disk:", templates == again, "- stored:", disks.Stored())

	// 3. The custom disk refuses every change, as its driver intends.
	err = afero.WriteFile(templates, "hack.txt", []byte("x"), 0o644)
	fmt.Println("3. writing on the read-only disk fails:", err != nil)

	// 4. Copying the templates to the uploads disk: the disks are afero.Fs
	// values, so a file tree moves from one to the other with the same
	// code, whatever their drivers.
	uploads, err := disks.Get("uploads")
	if err != nil {
		return err
	}
	if err := copyTree(templates, uploads, "/"); err != nil {
		return err
	}
	content, err := afero.ReadFile(uploads, "/mail/reset.txt")
	if err != nil {
		return err
	}
	fmt.Printf("4. copied the templates to the uploads disk: /mail/reset.txt = %q\n", content)

	// 5. Generate creates a new disk from the configuration of the id,
	// without storing it: two memory disks generated from the "cache"
	// configuration hold different files. The caller owns a generated
	// disk, and closes it when it implements io.Closer.
	first, err := disks.Generate("cache")
	if err != nil {
		return err
	}
	second, err := disks.Generate("cache")
	if err != nil {
		return err
	}
	if err := afero.WriteFile(first, "/a.txt", []byte("a"), 0o644); err != nil {
		return err
	}
	exists, err := afero.Exists(second, "/a.txt")
	if err != nil {
		return err
	}
	fmt.Println("5. two generated disks share nothing:", !exists, "- stored:", disks.Stored())

	// 6. Store keeps a disk created elsewhere under an id without
	// configuration, such as a disk built by the code, here a scratch
	// memory disk: the rest of the application then gets it by its id.
	if err := disks.Store("scratch", namedDisk{Fs: afero.NewMemMapFs(), id: "scratch"}); err != nil {
		return err
	}
	fmt.Println("6. stored a disk made by the code:", disks.Stored())

	// 7. Remove removes a stored disk, closing it when it is an
	// io.Closer. The configuration of the id is kept: the next Get creates
	// a new disk, here an empty memory disk.
	cache, err := disks.Get("cache")
	if err != nil {
		return err
	}
	if err := afero.WriteFile(cache, "/entry", []byte("cached"), 0o644); err != nil {
		return err
	}
	if err := disks.Remove("cache"); err != nil {
		return err
	}
	cache, err = disks.Get("cache")
	if err != nil {
		return err
	}
	exists, err = afero.Exists(cache, "/entry")
	if err != nil {
		return err
	}
	fmt.Println("7. after Remove, Get creates a new cache disk; the old entry exists:", exists)

	// 8. The errors of the factory wrap its sentinel errors: a disk the
	// creator fails to create, an id nobody configured or stored, an id
	// already in use.
	_, err = disks.Get("broken")
	fmt.Println("8. creating the broken disk fails:", err)
	_, err = disks.Get("nowhere")
	fmt.Println("   an unknown id: errors.Is(factory.ErrUnknownID) =", errors.Is(err, factory.ErrUnknownID))
	err = disks.Store("uploads", namedDisk{Fs: afero.NewMemMapFs(), id: "uploads"})
	fmt.Println("   storing over a stored disk: errors.Is(factory.ErrDuplicateID) =", errors.Is(err, factory.ErrDuplicateID))
	return nil
}

// copyTree copies the files of the directory of the source disk, and of
// its sub directories, to the same paths of the destination disk.
func copyTree(src, dst afero.Fs, dir string) error {
	return afero.Walk(src, dir, func(path string, info fs.FileInfo, err error) error {
		if err != nil {
			return err
		}
		path = "/" + strings.TrimPrefix(filepath.ToSlash(path), "/")
		if info.IsDir() {
			return dst.MkdirAll(path, 0o755)
		}
		content, err := afero.ReadFile(src, path)
		if err != nil {
			return err
		}
		return afero.WriteFile(dst, path, content, 0o644)
	})
}
