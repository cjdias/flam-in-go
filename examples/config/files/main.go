// Command files shows the file sources of the flam configuration: YAML
// and JSON files read from a disk, layered by priority, under the values
// stored with Set.
//
// Run it from the root of the repository:
//
//	go run ./examples/config/files
//
// It needs no external service: it writes its files in a temporary
// directory, removed at the end, on the local disk, and one more file on
// the in-memory disk, to show that a file source reads from any disk of
// the disk factory.
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/spf13/afero"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/config"
	"github.com/cjdias/flam-in-go/pkg/flam/config/parsers/yaml"
	"github.com/cjdias/flam-in-go/pkg/flam/config/sources/file"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/disk/disks/memory"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
)

// The content of the files of the example. The base file holds the
// settings of every environment, the override file those of one
// environment, read with a higher priority so that its values win.
const (
	baseYAML = `
app:
  name: shop
  port: 8080
  debug: false
database:
  host: db.internal
  pool: 10
`
	overrideJSON = `{"app": {"port": 9090, "debug": true}, "database": {"pool": 20}}`

	// secretsConf is YAML in a file whose extension names no parser:
	// its source names the parser explicitly.
	secretsConf = `
database:
  password: s3cr3t
`

	// featuresYAML is written on the in-memory disk.
	featuresYAML = `
features:
  checkout: true
`
)

func main() {
	// The files are written in a temporary directory, removed at the end.
	dir, err := os.MkdirTemp("", "flam-config-files-*")
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	for name, content := range map[string]string{
		"base.yaml":     baseYAML,
		"override.json": overrideJSON,
		"secrets.conf":  secretsConf,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			log.Fatal(err)
		}
	}
	fmt.Println("1. wrote base.yaml, override.json and secrets.conf in", dir)

	// The sources are configured at config.SourceConfigPath, one entry
	// per source id, and created when the application boots. Each names
	// its driver, here file.Driver, and the fields of that driver.
	//
	// The equivalent YAML would be:
	//
	//	flam:
	//	  config:
	//	    sources:
	//	      base:      {driver: flam.config.sources.driver.file, path: <dir>/base.yaml, priority: 10}
	//	      override:  {driver: flam.config.sources.driver.file, path: <dir>/override.json, priority: 20, reload: false}
	//	      secrets:   {driver: flam.config.sources.driver.file, path: <dir>/secrets.conf, parser: yaml, priority: 30}
	//	      features:  {driver: flam.config.sources.driver.file, disk: memory, path: /features.yaml}
	//
	// Without a disk field, a file source reads from the local disk,
	// whose paths are those of the operating system. Without a parser
	// field, the parser is named after the extension of the file: the
	// json and yaml parsers are configured by default, with the ids
	// "json" and "yaml" (".yml" also uses yaml). The priority orders the
	// sources: a higher priority wins, 0 being the default. reload false
	// makes a source read once, never reloaded (see the observers
	// example for the reloads).
	a := app.New(container.Bag{
		config.SourceConfigPath: container.Bag{
			"base": container.Bag{
				factory.ConfigFieldDriver: file.Driver,
				file.ConfigFieldPath:      filepath.Join(dir, "base.yaml"),
				file.ConfigFieldPriority:  10,
			},
			"override": container.Bag{
				factory.ConfigFieldDriver: file.Driver,
				file.ConfigFieldPath:      filepath.Join(dir, "override.json"),
				file.ConfigFieldPriority:  20,
				file.ConfigFieldReload:    false,
			},
			"secrets": container.Bag{
				factory.ConfigFieldDriver: file.Driver,
				file.ConfigFieldPath:      filepath.Join(dir, "secrets.conf"),
				file.ConfigFieldParser:    yaml.Id,
				file.ConfigFieldPriority:  30,
			},
			"features": container.Bag{
				factory.ConfigFieldDriver: file.Driver,
				file.ConfigFieldDisk:      memory.Id,
				file.ConfigFieldPath:      "/features.yaml",
			},
		},
	})
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The in-memory disk is empty when created: the file of the features
	// source is written on it before the boot, through the disk factory,
	// which returns the same disk to the source later on. In a real
	// program this disk would rather be the local one, or a bucket.
	err = a.Invoke(func(disks flam.IDiskFactory) error {
		d, err := disks.Get(memory.Id)
		if err != nil {
			return err
		}
		return afero.WriteFile(d, "/features.yaml", []byte(featuresYAML), 0o600)
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("2. wrote /features.yaml on the memory disk")

	// Boot creates the configured sources and adds them to the
	// configuration. A source failing to be created, such as for a file
	// that does not exist, fails the boot.
	if err := a.Boot(); err != nil {
		log.Fatal(err)
	}
	fmt.Println("3. booted: the sources are added")

	err = a.Invoke(func(cfg flam.IConfig) error {
		// app.name only exists in base.yaml; app.port and app.debug are
		// in base.yaml too, but override.json, of a higher priority, wins.
		fmt.Println("4. merged values")
		fmt.Println("   app.name          =", cfg.String("app.name"), "(base.yaml)")
		fmt.Println("   app.port          =", cfg.Int("app.port"), "(override.json wins over base.yaml)")
		fmt.Println("   app.debug         =", cfg.Bool("app.debug"), "(override.json)")
		fmt.Println("   database.host     =", cfg.String("database.host"), "(base.yaml, kept by the deep merge)")
		fmt.Println("   database.pool     =", cfg.Int("database.pool"), "(override.json)")
		fmt.Println("   database.password =", cfg.String("database.password"), "(secrets.conf, yaml parser named)")
		fmt.Println("   features.checkout =", cfg.Bool("features.checkout"), "(memory disk)")

		// Set writes the highest layer, over every source.
		if err := cfg.Set("app.port", 7070); err != nil {
			return err
		}
		fmt.Println("5. after Set, app.port =", cfg.Int("app.port"), "(Set wins over every source)")

		// The sources can be listed and removed at runtime: removing one
		// merges the layers again, so that its values disappear, unless
		// another layer holds them.
		fmt.Println("6. HasSource(override) =", cfg.HasSource("override"))
		if err := cfg.RemoveSource("override"); err != nil {
			return err
		}
		fmt.Println("   after RemoveSource(override): database.pool =", cfg.Int("database.pool"),
			" app.debug =", cfg.Bool("app.debug"))
		return nil
	})
	if err != nil {
		log.Fatal(err)
	}
}
