// Command env shows the environment source of the flam configuration:
// environment variables, and dotenv files, mapped to configuration paths,
// with the conversion of their values and their priority over a file.
//
// Run it from the root of the repository:
//
//	go run ./examples/config/env
//
// It needs no external service: it sets the variables it reads in its own
// process, and writes its dotenv and YAML files in a temporary directory,
// removed at the end.
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/config"
	"github.com/cjdias/flam-in-go/pkg/flam/config/sources/env"
	"github.com/cjdias/flam-in-go/pkg/flam/config/sources/file"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
)

// The files of the example. The YAML file holds the settings shipped
// with the program; the dotenv files hold those of a deployment, the
// local one overriding the shared one.
const (
	configYAML = `
server:
  host: localhost
  port: 8080
  debug: false
`
	sharedEnv = `
SHOP_PORT=9000
SHOP_RATIO=0.25
SHOP_NAME=from-shared-dotenv
`
	localEnv = `
SHOP_NAME=from-local-dotenv
SHOP_MODE=0755
`
)

func main() {
	dir, err := os.MkdirTemp("", "flam-config-env-*")
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	for name, content := range map[string]string{
		"config.yaml": configYAML,
		"shared.env":  sharedEnv,
		"local.env":   localEnv,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			log.Fatal(err)
		}
	}
	fmt.Println("1. wrote config.yaml, shared.env and local.env in", dir)

	// The variables of the process win over the dotenv files: the files
	// only fill the variables missing from the environment, and are
	// read, never loaded, so the environment of the process is left
	// unchanged. Here SHOP_PORT is set in both: the process wins.
	// SHOP_EMPTY is set to the empty string, which leaves its path out.
	for name, value := range map[string]string{
		"SHOP_PORT":  "9999",
		"SHOP_DEBUG": "TRUE",
		"SHOP_EMPTY": "",
	} {
		if err := os.Setenv(name, value); err != nil {
			log.Fatal(err)
		}
	}
	fmt.Println("2. set SHOP_PORT=9999, SHOP_DEBUG=TRUE and SHOP_EMPTY= in the process")

	// The env source maps each variable to a configuration path, and
	// reads the dotenv files in order, a file overriding the ones listed
	// before it. Its priority, 10, is higher than the one of the file
	// source, 0 by default, so the environment overrides the YAML file,
	// as is usual for the settings of a deployment.
	//
	// The equivalent YAML would be:
	//
	//	flam:
	//	  config:
	//	    sources:
	//	      file:
	//	        driver: flam.config.sources.driver.file
	//	        path: <dir>/config.yaml
	//	      env:
	//	        driver: flam.config.sources.driver.env
	//	        priority: 10
	//	        files: [<dir>/shared.env, <dir>/local.env]
	//	        mappings:
	//	          SHOP_PORT: server.port
	//	          SHOP_DEBUG: server.debug
	//	          SHOP_RATIO: server.ratio
	//	          SHOP_NAME: server.name
	//	          SHOP_MODE: server.mode
	//	          SHOP_EMPTY: server.host
	a := app.New(container.Bag{
		config.SourceConfigPath: container.Bag{
			"file": container.Bag{
				factory.ConfigFieldDriver: file.Driver,
				file.ConfigFieldPath:      filepath.Join(dir, "config.yaml"),
			},
			"env": container.Bag{
				factory.ConfigFieldDriver: env.Driver,
				env.ConfigFieldPriority:   10,
				env.ConfigFieldFiles: []any{
					filepath.Join(dir, "shared.env"),
					filepath.Join(dir, "local.env"),
				},
				env.ConfigFieldMappings: container.Bag{
					"SHOP_PORT":  "server.port",
					"SHOP_DEBUG": "server.debug",
					"SHOP_RATIO": "server.ratio",
					"SHOP_NAME":  "server.name",
					"SHOP_MODE":  "server.mode",
					"SHOP_EMPTY": "server.host",
				},
			},
		},
	})
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The sources are created when the application boots.
	if err := a.Boot(); err != nil {
		log.Fatal(err)
	}
	fmt.Println("3. booted: the file and env sources are added")

	err = a.Invoke(func(cfg flam.IConfig) {
		// The values of the variables are converted, so that the typed
		// getters read them: integers written plainly become an int,
		// true and false in any case a bool, plain decimals a float64,
		// and anything else, such as 0755, stays a string.
		fmt.Println("4. converted values")
		fmt.Printf("   server.port  = %v (%T), the process wins over shared.env and config.yaml\n",
			cfg.Get("server.port"), cfg.Get("server.port"))
		fmt.Printf("   server.debug = %v (%T), TRUE in any case is a bool\n",
			cfg.Get("server.debug"), cfg.Get("server.debug"))
		fmt.Printf("   server.ratio = %v (%T), from shared.env\n",
			cfg.Get("server.ratio"), cfg.Get("server.ratio"))
		fmt.Printf("   server.name  = %v (%T), local.env overrides shared.env\n",
			cfg.Get("server.name"), cfg.Get("server.name"))
		fmt.Printf("   server.mode  = %v (%T), 0755 is not written as an int, so it stays a string\n",
			cfg.Get("server.mode"), cfg.Get("server.mode"))

		// The empty variable left its path out of the env source, so the
		// value of the file, of lower priority, shows through.
		fmt.Println("5. server.host =", cfg.String("server.host"), "(SHOP_EMPTY is empty: config.yaml shows through)")
	})
	if err != nil {
		log.Fatal(err)
	}
}
