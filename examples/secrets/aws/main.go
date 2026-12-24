// Command aws shows the AWS Secrets Manager secret store of flam: reading
// a secret, or a field of its JSON object, and loading it into the
// configuration with the secrets source.
//
// Run it from the root of the repository, against LocalStack:
//
//	docker run --rm -d -p 4566:4566 localstack/localstack
//	AWS_ACCESS_KEY_ID=test AWS_SECRET_ACCESS_KEY=test AWS_REGION=us-east-1 \
//	  aws --endpoint-url http://127.0.0.1:4566 secretsmanager create-secret \
//	  --name flam/example --secret-string '{"user":"admin","password":"s3cret"}'
//	FLAM_EXAMPLE_AWSSM_SECRET=flam/example \
//	FLAM_EXAMPLE_AWSSM_ENDPOINT=http://127.0.0.1:4566 \
//	AWS_ACCESS_KEY_ID=test AWS_SECRET_ACCESS_KEY=test AWS_REGION=us-east-1 \
//	  go run ./examples/secrets/aws
//
// It needs AWS Secrets Manager, or LocalStack, and reads from the
// environment:
//   - FLAM_EXAMPLE_AWSSM_SECRET: the name, or ARN, of a secret holding a
//     JSON object, required: without it, the example prints how to run it
//     and exits;
//   - FLAM_EXAMPLE_AWSSM_FIELD: the field of the object read, "password"
//     unless set;
//   - FLAM_EXAMPLE_AWSSM_ENDPOINT: the URL of the service, such as the one
//     of LocalStack, the one of the region unless set;
//   - the variables of the AWS SDK, such as AWS_REGION, AWS_PROFILE or
//     AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY, as the store uses the
//     default credential chain of the SDK unless its configuration holds
//     static credentials.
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
	"github.com/cjdias/flam-in-go/pkg/flam/secrets/stores/awssm"
)

func main() {
	name := os.Getenv("FLAM_EXAMPLE_AWSSM_SECRET")
	if name == "" {
		fmt.Println("This example needs AWS Secrets Manager, or LocalStack. Run it with:")
		fmt.Println("  docker run --rm -d -p 4566:4566 localstack/localstack")
		fmt.Println("  AWS_ACCESS_KEY_ID=test AWS_SECRET_ACCESS_KEY=test AWS_REGION=us-east-1 \\")
		fmt.Println("    aws --endpoint-url http://127.0.0.1:4566 secretsmanager create-secret \\")
		fmt.Println("    --name flam/example --secret-string '{\"user\":\"admin\",\"password\":\"s3cret\"}'")
		fmt.Println("  FLAM_EXAMPLE_AWSSM_SECRET=flam/example FLAM_EXAMPLE_AWSSM_ENDPOINT=http://127.0.0.1:4566 \\")
		fmt.Println("  AWS_ACCESS_KEY_ID=test AWS_SECRET_ACCESS_KEY=test AWS_REGION=us-east-1 \\")
		fmt.Println("    go run ./examples/secrets/aws")
		return
	}
	field := os.Getenv("FLAM_EXAMPLE_AWSSM_FIELD")
	if field == "" {
		field = "password"
	}
	if err := example(name, field, os.Getenv("FLAM_EXAMPLE_AWSSM_ENDPOINT")); err != nil {
		log.Fatal(err)
	}
}

// example reads the field of the secret of the name from the service at
// the endpoint, the one of the region when empty, directly and through
// the configuration.
func example(name, field, endpoint string) error {
	key := name + "#" + field

	// The equivalent YAML of this configuration is:
	//
	//	example:
	//	  password: change-me             # replaced by the secret
	//	flam:
	//	  secrets:
	//	    stores:
	//	      aws:
	//	        driver: flam.secrets.stores.driver.awssm
	//	        endpoint: http://127.0.0.1:4566
	//	        version_stage: AWSCURRENT # the version read
	//	        timeout: 5s               # the bound of each read, retries included
	//	        max_attempts: 3
	//	        cache_ttl: 30s            # how long a secret is kept
	//	        # region, profile, access_key_id, secret_access_key, session_token
	//	    source:
	//	      store: aws
	//	      values:
	//	        example.password: flam/example#password
	a := app.New(container.Bag{
		"example.password": "change-me",
		secrets.StoreConfigPath + ".aws": container.Bag{
			factory.ConfigFieldDriver:     awssm.Driver,
			awssm.ConfigFieldEndpoint:     endpoint,
			awssm.ConfigFieldVersionStage: "AWSCURRENT",
			awssm.ConfigFieldTimeout:      "5s",
			awssm.ConfigFieldMaxAttempts:  3,
			awssm.ConfigFieldCacheTTL:     "30s",
		},
		source.DefaultStoreConfigPath:  "aws",
		source.DefaultValuesConfigPath: container.Bag{"example.password": key},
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
		store, err := storeFactory.Get("aws")
		if err != nil {
			return err
		}

		// 1. A key without # reads the whole value of the secret; with
		// name#field, it reads the field of its JSON object.
		value, err := store.Get(ctx, key)
		if err != nil {
			return err
		}
		fmt.Printf("1. Get(%q) = %q\n", key, value)

		// 2. GetMap reads every field of the JSON object of the secret.
		fields, err := store.GetMap(ctx, name)
		if err != nil {
			return err
		}
		fmt.Printf("2. GetMap(%q) = %v\n", name, fields)

		// 3. The secrets source put the secret into the configuration.
		fmt.Printf("3. example.password = %q\n", cfg.String("example.password"))
		return nil
	})
}
