// Command source shows the secrets configuration source of flam: secrets
// read from secret stores straight into the configuration of an
// application, at the paths the other features read, so that no
// configuration file ever holds a password.
//
// Run it from the root of the repository:
//
//	go run ./examples/secrets/source
//
// It needs no external service: the secrets come from environment
// variables the example sets, and from files it writes in a temporary
// directory, removed at the end.
//
// The secret values are printed so that the output tells the story; a real
// program never logs them.
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/config"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/secrets"
	"github.com/cjdias/flam-in-go/pkg/flam/secrets/source"
	"github.com/cjdias/flam-in-go/pkg/flam/secrets/stores"
	"github.com/cjdias/flam-in-go/pkg/flam/secrets/stores/env"
	"github.com/cjdias/flam-in-go/pkg/flam/secrets/stores/file"
)

func main() {
	// example holds the steps, so that its deferred cleanup runs before
	// log.Fatal ends the program.
	if err := example(); err != nil {
		log.Fatal(err)
	}
}

// example runs the steps of the example.
func example() error {
	// A secret given as an environment variable, as an orchestrator or a
	// CI system would.
	if err := os.Setenv("EXAMPLE_SMTP_PASSWORD", "smtp-s3cret"); err != nil {
		return err
	}
	defer func() { _ = os.Unsetenv("EXAMPLE_SMTP_PASSWORD") }()

	// Secrets given as files, as Docker or Kubernetes mount them.
	dir, err := os.MkdirTemp("", "flam-secrets-source-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err := os.MkdirAll(filepath.Join(dir, "db"), 0o700); err != nil {
		return err
	}
	for name, value := range map[string]string{
		filepath.Join("db", "password"): "db-s3cret\n",
		"api_token":                     "tok-789\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0o600); err != nil {
			return err
		}
	}

	// The equivalent YAML of this configuration is:
	//
	//	database:
	//	  user: app
	//	  password: change-me          # replaced by the secret db#password
	//	flam:
	//	  secrets:
	//	    defaults:
	//	      stores:
	//	        env: {prefix: EXAMPLE_}
	//	    stores:
	//	      mounted:
	//	        driver: flam.secrets.stores.driver.file
	//	        dir: /tmp/flam-secrets-source-...
	//	    source:                    # the source "secrets", configured by
	//	      store: env               # the source bundle, reads these
	//	      values:
	//	        mail.smtp.password: smtp#password
	//	  config:
	//	    sources:
	//	      files:             # a second source, of another store
	//	        driver: flam.config.sources.driver.secrets
	//	        store: mounted
	//	        priority: 10
	//	        values:
	//	          database.password: db#password
	//	          api:
	//	            token: api_token   # nested bags work as dotted paths
	a := app.New(container.Bag{
		// The values of the application: the configuration holds no real
		// password, only a placeholder the secret replaces, as the
		// sources override the values given to app.New.
		"database.user":     "app",
		"database.password": "change-me",

		// The stores the sources read. The env store "env" is configured
		// by its driver bundle; it only needs its prefix here.
		env.DefaultPrefixConfigPath: "EXAMPLE_",
		secrets.StoreConfigPath + ".mounted": container.Bag{
			factory.ConfigFieldDriver: file.Driver,
			file.ConfigFieldDir:       dir,
		},

		// The source bundle configures a source of id source.Id,
		// "secrets", whose fields are read from the source.Default*
		// paths: the store to read and the values, a bag mapping each
		// configuration path to the key of its secret.
		source.DefaultStoreConfigPath: env.Id,
		source.DefaultValuesConfigPath: container.Bag{
			"mail.smtp.password": "smtp#password",
		},

		// Any number of sources of the secrets driver can be added, like
		// any configuration source, at config.SourceConfigPath, each
		// reading one store. Its fields are those of the source driver:
		// the store, the values, the priority (the higher wins over the
		// other sources) and whether it is reloaded, false by default.
		config.SourceConfigPath + ".files": container.Bag{
			factory.ConfigFieldDriver:  source.Driver,
			source.ConfigFieldStore:    "mounted",
			source.ConfigFieldPriority: 10,
			source.ConfigFieldValues: container.Bag{
				"database.password": "db#password",
				"api":               container.Bag{"token": "api_token"},
			},
		},
	})
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The secrets feature with every store driver, and the source driver.
	// The configuration bundle, registered by app.New, creates the
	// sources when the application boots, in id order, each reading all
	// its secrets at once: a secret that cannot be read fails the boot,
	// rather than the application running with a placeholder.
	for _, b := range []flam.IBundle{secrets.NewBundle(), stores.NewBundle(), source.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}
	fmt.Println("1. booting: the configuration sources read the secrets")
	if err := a.Boot(); err != nil {
		return err
	}

	return a.Invoke(func(cfg flam.IConfig) {
		fmt.Println("2. the sources added:",
			source.Id, cfg.HasSource(source.Id), "/ files", cfg.HasSource("files"))

		// The secrets are now ordinary configuration values, read by the
		// features at their paths: a database connection configured at
		// "database" would find its password there.
		fmt.Println("3. the configuration holds the secrets")
		for _, path := range []string{"database.user", "database.password", "mail.smtp.password", "api.token"} {
			fmt.Printf("   %-20s = %q\n", path, cfg.String(path))
		}
	})
}
