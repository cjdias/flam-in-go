// Command stores shows the secret stores of flam: the env store, reading
// the secrets of an application from environment variables, and the file
// store, reading them from a directory of files, as Docker and Kubernetes
// mount them, both taken from the secret store factory by their id.
//
// Run it from the root of the repository:
//
//	go run ./examples/secrets/stores
//
// It needs no external service: the example sets its own environment
// variables, and writes its secret files in a temporary directory, removed
// at the end. The vault, aws and gcp examples show the stores of the
// secret managers, which need a running service.
//
// The secret values are printed so that the output tells the story; a real
// program never logs them, and the errors of the stores never hold them.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/secrets"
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
	// The secrets as a deployment would give them: environment variables
	// prefixed with the name of the application...
	variables := map[string]string{
		"EXAMPLE_DB_USER":     "admin",
		"EXAMPLE_DB_PASSWORD": "s3cret",
		"EXAMPLE_API_TOKEN":   "tok-123",
	}
	defer func() {
		for name := range variables {
			_ = os.Unsetenv(name)
		}
	}()
	for name, value := range variables {
		if err := os.Setenv(name, value); err != nil {
			return err
		}
	}

	// ...and files, one per secret, the directories grouping them, as
	// mounted at /run/secrets by Docker, or by Kubernetes for the secrets
	// of a volume.
	dir, err := os.MkdirTemp("", "flam-secrets-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	for name, value := range map[string]string{
		"db/user":     "reader\n", // the trailing newline is dropped
		"db/password": "file-s3cret\n",
		"smtp_token":  "smtp-456",
	} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
			return err
		}
	}

	// The equivalent YAML of this configuration is:
	//
	//	flam:
	//	  secrets:
	//	    defaults:
	//	      stores:
	//	        env: {prefix: EXAMPLE_}   # the prefix of the default env store
	//	    stores:
	//	      mounted:
	//	        driver: flam.secrets.stores.driver.file
	//	        dir: /tmp/flam-secrets-...
	//	        trim: true
	//
	// The bundles of the env and file drivers configure, by default, a
	// store of each: "env", without prefix, and "file", reading
	// /run/secrets. The defaults of the fields of a driver, such as the
	// prefix of the env stores, live at its Default*ConfigPath paths, and
	// apply to every store of the driver missing the field. The stores of
	// the application are added at secrets.StoreConfigPath, by id.
	a := app.New(container.Bag{
		env.DefaultPrefixConfigPath: "EXAMPLE_",
		secrets.StoreConfigPath + ".mounted": container.Bag{
			factory.ConfigFieldDriver: file.Driver,
			file.ConfigFieldDir:       dir,
			file.ConfigFieldTrim:      true,
		},
	})
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The secrets feature provides the flam.ISecretStoreFactory; the
	// stores bundle registers the bundles of every store driver: env,
	// file, vault, awssm and gcpsm. Closing the application closes the
	// factory, and so the stores.
	for _, b := range []flam.IBundle{secrets.NewBundle(), stores.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	return a.Invoke(func(storeFactory flam.ISecretStoreFactory) error {
		ctx := context.Background()

		// 1. The stores configured, by id: the two configured by the
		// driver bundles, and the one of the application.
		fmt.Println("1. stores available:", storeFactory.Available())

		// 2. The env store turns a key into the name of a variable, in
		// upper snake case, after its prefix: "db#password", "db.password"
		// and "dbPassword" all read EXAMPLE_DB_PASSWORD. The path#field
		// form is the one every flam store understands.
		envStore, err := storeFactory.Get(env.Id)
		if err != nil {
			return err
		}
		fmt.Println("2. env store")
		for _, key := range []string{"db#password", "db.password", "dbPassword", "api_token"} {
			value, err := envStore.Get(ctx, key)
			if err != nil {
				return err
			}
			fmt.Printf("   Get(%q) = %q\n", key, value)
		}
		// GetMap reads every variable under a path, by the rest of its
		// name in lower case.
		db, err := envStore.GetMap(ctx, "db")
		if err != nil {
			return err
		}
		fmt.Printf("   GetMap(\"db\") = %v\n", db)

		// 3. The file store reads the file named after the key, the # of
		// the path#field form standing for a slash: "db#password" reads
		// db/password. The files are opened within the directory only:
		// a key such as "../etc/passwd" is refused.
		fileStore, err := storeFactory.Get("mounted")
		if err != nil {
			return err
		}
		fmt.Println("3. file store")
		for _, key := range []string{"db#password", "db#user", "smtp_token"} {
			value, err := fileStore.Get(ctx, key)
			if err != nil {
				return err
			}
			fmt.Printf("   Get(%q) = %q\n", key, value)
		}
		db, err = fileStore.GetMap(ctx, "db")
		if err != nil {
			return err
		}
		fmt.Printf("   GetMap(\"db\") = %v\n", db)

		// 4. Every store tells a missing secret, secrets.ErrNotFound, from
		// a key it refuses, secrets.ErrInvalidKey, whatever its driver,
		// so that a caller may, say, fall back to a default for the first
		// and fail for the second.
		fmt.Println("4. errors")
		if _, err := envStore.Get(ctx, "db#port"); errors.Is(err, secrets.ErrNotFound) {
			fmt.Println("   env  Get(\"db#port\"):      not found:", err)
		}
		if _, err := fileStore.Get(ctx, "db#port"); errors.Is(err, secrets.ErrNotFound) {
			fmt.Println("   file Get(\"db#port\"):      not found:", err)
		}
		if _, err := fileStore.Get(ctx, "../etc/passwd"); errors.Is(err, secrets.ErrInvalidKey) {
			fmt.Println("   file Get(\"../etc/passwd\"): invalid key:", err)
		}
		return nil
	})
}
