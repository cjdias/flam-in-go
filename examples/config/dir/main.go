// Command dir shows the directory source of the flam configuration: every
// configuration file of a directory, and of its sub directories when
// recursive, read in name order and merged, so that files named such as
// 00-base.yaml and 10-local.json are layered.
//
// Run it from the root of the repository:
//
//	go run ./examples/config/dir
//
// It needs no external service: it writes its files in a temporary
// directory, removed at the end. It reads that directory twice, with and
// without recursion, to show the difference.
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/config"
	"github.com/cjdias/flam-in-go/pkg/flam/config/sources/dir"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
)

// files are the files of the configuration directory, by path relative
// to it. The entries are read in name order: 00-base.yaml, then
// 10-local.json overriding it, then the sub directory 20-services, at its
// place in that order, then 30-final.yml. README.md names no parser, so
// it is skipped, as is .hidden.yaml, whose name starts with a dot, as the
// ..data directories of the Kubernetes volumes do.
var files = map[string]string{
	"00-base.yaml":               "app:\n  name: shop\n  port: 8080\n  debug: false\n",
	"10-local.json":              `{"app": {"port": 9090}}`,
	"20-services/payments.yaml":  "services:\n  payments:\n    url: http://payments\n",
	"20-services/shipping.json":  `{"services": {"shipping": {"url": "http://shipping"}}}`,
	"30-final.yml":               "app:\n  debug: true\n",
	"README.md":                  "# not a configuration file\n",
	".hidden.yaml":               "app:\n  name: hidden\n",
	"20-services/.ignored.yaml":  "services:\n  ignored: true\n",
	"20-services/notes.txt":      "skipped: txt names no parser\n",
	"20-services/nested/db.yaml": "services:\n  db:\n    host: db.internal\n",
}

func main() {
	root, err := os.MkdirTemp("", "flam-config-dir-*")
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(root) }()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			log.Fatal(err)
		}
	}
	fmt.Println("1. wrote the configuration directory", root)

	fmt.Println("2. reading the directory without recursion")
	if err := read(root, false); err != nil {
		log.Fatal(err)
	}
	fmt.Println("3. reading the directory recursively")
	if err := read(root, true); err != nil {
		log.Fatal(err)
	}
}

// read boots an application whose configuration has a single dir source
// reading the directory, recursively or not, and prints what it read.
func read(root string, recursive bool) error {
	// The equivalent YAML would be:
	//
	//	flam:
	//	  config:
	//	    sources:
	//	      confd:
	//	        driver: flam.config.sources.driver.dir
	//	        path: <root>
	//	        recursive: true
	//
	// The id of a source is a key of the configuration, so it must not
	// hold a dot: "conf.d" would be read as a source "conf" holding a
	// field "d", and no driver, failing the boot with the error naming
	// that id: no factory creator accepts the resource: id "conf",
	// driver none.
	//
	// Without a disk field, the directory is read from the local disk.
	// Without a parser field, each file is parsed with the parser named
	// after its extension, and the files whose extension names no parser
	// are skipped; with a parser field, every file would be parsed with
	// that one.
	a := app.New(container.Bag{
		config.SourceConfigPath: container.Bag{
			"confd": container.Bag{
				factory.ConfigFieldDriver: dir.Driver,
				dir.ConfigFieldPath:       root,
				dir.ConfigFieldRecursive:  recursive,
			},
		},
	})
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The boot creates the source, which reads the directory.
	if err := a.Boot(); err != nil {
		return err
	}
	return a.Invoke(func(cfg flam.IConfig) {
		fmt.Println("   app.name   =", cfg.String("app.name"), "(00-base.yaml; .hidden.yaml is skipped)")
		fmt.Println("   app.port   =", cfg.Int("app.port"), "(10-local.json overrides 00-base.yaml)")
		fmt.Println("   app.debug  =", cfg.Bool("app.debug"), "(30-final.yml, read last)")
		// Without recursion the sub directory is not read at all.
		fmt.Println("   services   =", cfg.StringMap("services", map[string]any{}))
	})
}
