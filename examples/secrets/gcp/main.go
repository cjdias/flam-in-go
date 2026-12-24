// Command gcp shows the Google Cloud Secret Manager secret store of flam:
// reading a secret, or a field of its JSON object, and loading it into the
// configuration with the secrets source.
//
// Run it from the root of the repository, against a project:
//
//	printf '{"user":"admin","password":"s3cret"}' | \
//	  gcloud secrets create flam-example --data-file=-
//	gcloud auth application-default login
//	FLAM_EXAMPLE_GCPSM_PROJECT=my-project FLAM_EXAMPLE_GCPSM_SECRET=flam-example \
//	  go run ./examples/secrets/gcp
//
// It needs Google Cloud Secret Manager, or an emulator, and reads from the
// environment:
//   - FLAM_EXAMPLE_GCPSM_PROJECT: the id, or number, of the project,
//     required: without it, the example prints how to run it and exits;
//   - FLAM_EXAMPLE_GCPSM_SECRET: the id of a secret holding a JSON object,
//     "flam-example" unless set;
//   - FLAM_EXAMPLE_GCPSM_FIELD: the field of the object read, "password"
//     unless set;
//   - FLAM_EXAMPLE_GCPSM_ENDPOINT: the host:port of an emulator, reached
//     without TLS nor authentication, the global service unless set;
//   - GOOGLE_APPLICATION_CREDENTIALS, or the other sources of the
//     Application Default Credentials, as the store uses them unless its
//     configuration holds credentials.
//
// The secret values are printed so that the output tells the story; a real
// program never logs them, and the errors of the stores never hold them.
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/secrets"
	"github.com/cjdias/flam-in-go/pkg/flam/secrets/source"
	"github.com/cjdias/flam-in-go/pkg/flam/secrets/stores"
	"github.com/cjdias/flam-in-go/pkg/flam/secrets/stores/gcpsm"
)

func main() {
	project := os.Getenv("FLAM_EXAMPLE_GCPSM_PROJECT")
	if project == "" {
		fmt.Println("This example needs Google Cloud Secret Manager. Run it with:")
		fmt.Println("  printf '{\"user\":\"admin\",\"password\":\"s3cret\"}' | gcloud secrets create flam-example --data-file=-")
		fmt.Println("  gcloud auth application-default login")
		fmt.Println("  FLAM_EXAMPLE_GCPSM_PROJECT=my-project FLAM_EXAMPLE_GCPSM_SECRET=flam-example go run ./examples/secrets/gcp")
		return
	}
	if err := example(
		project,
		envOr("FLAM_EXAMPLE_GCPSM_SECRET", "flam-example"),
		envOr("FLAM_EXAMPLE_GCPSM_FIELD", "password"),
		os.Getenv("FLAM_EXAMPLE_GCPSM_ENDPOINT"),
	); err != nil {
		log.Fatal(err)
	}
}

// envOr returns the value of the environment variable of the name, or def
// when it is not set or empty.
func envOr(name, def string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return def
}

// example reads the field of the secret of the id from the project,
// through the emulator at the endpoint when not empty, directly and
// through the configuration.
func example(project, id, field, endpoint string) error {
	key := id + "#" + field

	// The equivalent YAML of this configuration is:
	//
	//	example:
	//	  password: change-me             # replaced by the secret
	//	flam:
	//	  secrets:
	//	    stores:
	//	      gcp:
	//	        driver: flam.secrets.stores.driver.gcpsm
	//	        project: my-project
	//	        version: latest           # a number or an alias
	//	        timeout: 5s               # the bound of each read, retries included
	//	        cache_ttl: 30s            # how long a secret is kept
	//	        # endpoint, insecure, credentials_file, credentials_json, credentials_type
	//	    source:
	//	      store: gcp
	//	      values:
	//	        example.password: flam-example#password
	store := container.Bag{
		factory.ConfigFieldDriver: gcpsm.Driver,
		gcpsm.ConfigFieldProject:  project,
		gcpsm.ConfigFieldVersion:  "latest",
		gcpsm.ConfigFieldTimeout:  "5s",
		gcpsm.ConfigFieldCacheTTL: "30s",
	}
	if endpoint != "" {
		// An emulator is reached without TLS nor authentication; never set
		// insecure for the real service.
		store[gcpsm.ConfigFieldEndpoint] = endpoint
		store[gcpsm.ConfigFieldInsecure] = true
	}
	a := app.New(container.Bag{
		"example.password":               "change-me",
		secrets.StoreConfigPath + ".gcp": store,
		source.DefaultStoreConfigPath:    "gcp",
		source.DefaultValuesConfigPath:   container.Bag{"example.password": key},
	})
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	for _, b := range []flam.IBundle{secrets.NewBundle(), stores.NewBundle(), source.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}
	// Booting creates the secrets source, which reads the secret into the
	// configuration: missing credentials or a missing secret fail here.
	if err := a.Boot(); err != nil {
		return err
	}

	return a.Invoke(func(cfg flam.IConfig, storeFactory flam.ISecretStoreFactory) error {
		ctx := context.Background()
		s, err := storeFactory.Get("gcp")
		if err != nil {
			return err
		}

		// 1. A key without # reads the whole value of the secret; with
		// id#field, it reads the field of its JSON object, from the
		// version projects/{project}/secrets/{id}/versions/{version}.
		value, err := s.Get(ctx, key)
		if err != nil {
			return err
		}
		fmt.Printf("1. Get(%q) = %q\n", key, value)

		// 2. GetMap reads every field of the JSON object of the secret.
		fields, err := s.GetMap(ctx, id)
		if err != nil {
			return err
		}
		fmt.Printf("2. GetMap(%q) = %v\n", id, fields)

		// 3. The secrets source put the secret into the configuration.
		fmt.Printf("3. example.password = %q\n", cfg.String("example.password"))
		return nil
	})
}
