// Command vault shows the HashiCorp Vault secret store of flam: reading
// the secrets of a KV version 2 secrets engine, by key and by path, and
// loading one into the configuration with the secrets source.
//
// Run it from the root of the repository, against a Vault server:
//
//	docker run --rm -d -p 8200:8200 -e VAULT_DEV_ROOT_TOKEN_ID=root hashicorp/vault
//	VAULT_ADDR=http://127.0.0.1:8200 VAULT_TOKEN=root \
//	  vault kv put secret/flam/example user=admin password=s3cret
//	FLAM_EXAMPLE_VAULT_ADDR=http://127.0.0.1:8200 VAULT_TOKEN=root \
//	  go run ./examples/secrets/vault
//
// It needs a Vault server, whose URL is read from the
// FLAM_EXAMPLE_VAULT_ADDR environment variable, and its token from
// VAULT_TOKEN, as the vault store does when its configuration holds no
// token. The key read is FLAM_EXAMPLE_VAULT_KEY, "flam/example#password"
// unless set: the field password of the secret flam/example. Without
// FLAM_EXAMPLE_VAULT_ADDR, the example prints how to run it and exits.
//
// The secret values are printed so that the output tells the story; a real
// program never logs them, and the errors of the stores never hold them.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/secrets"
	"github.com/cjdias/flam-in-go/pkg/flam/secrets/source"
	"github.com/cjdias/flam-in-go/pkg/flam/secrets/stores"
	"github.com/cjdias/flam-in-go/pkg/flam/secrets/stores/vault"
)

func main() {
	address := os.Getenv("FLAM_EXAMPLE_VAULT_ADDR")
	if address == "" {
		fmt.Println("This example needs a Vault server. Run it with:")
		fmt.Println("  docker run --rm -d -p 8200:8200 -e VAULT_DEV_ROOT_TOKEN_ID=root hashicorp/vault")
		fmt.Println("  VAULT_ADDR=http://127.0.0.1:8200 VAULT_TOKEN=root vault kv put secret/flam/example user=admin password=s3cret")
		fmt.Println("  FLAM_EXAMPLE_VAULT_ADDR=http://127.0.0.1:8200 VAULT_TOKEN=root go run ./examples/secrets/vault")
		return
	}
	key := os.Getenv("FLAM_EXAMPLE_VAULT_KEY")
	if key == "" {
		key = "flam/example#password"
	}
	if err := example(address, key); err != nil {
		log.Fatal(err)
	}
}

// example reads the secret of the key from the Vault server of the
// address, directly and through the configuration.
func example(address, key string) error {
	// The equivalent YAML of this configuration is:
	//
	//	example:
	//	  password: change-me             # replaced by the secret
	//	flam:
	//	  secrets:
	//	    stores:
	//	      vault:
	//	        driver: flam.secrets.stores.driver.vault
	//	        address: http://127.0.0.1:8200
	//	        mount: secret             # the mount of the KV v2 engine
	//	        timeout: 5s               # the bound of each request
	//	        cache_ttl: 30s            # how long a secret is kept
	//	        # token, token_file, namespace, ca_file, skip_verify
	//	    source:
	//	      store: vault
	//	      values:
	//	        example.password: flam/example#password
	a := app.New(container.Bag{
		"example.password": "change-me",
		secrets.StoreConfigPath + ".vault": container.Bag{
			factory.ConfigFieldDriver: vault.Driver,
			vault.ConfigFieldAddress:  address,
			vault.ConfigFieldMount:    "secret",
			vault.ConfigFieldTimeout:  "5s",
			vault.ConfigFieldCacheTTL: "30s",
			// Neither token nor token_file: the store reads VAULT_TOKEN
			// (vault.EnvToken) when it is created. A token_file is read on
			// each request instead, so that a Vault agent may renew it.
		},
		source.DefaultStoreConfigPath:  "vault",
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
	// Booting creates the secrets source, which reads the secret from
	// Vault into the configuration: an unreachable server or a missing
	// secret fails here.
	if err := a.Boot(); err != nil {
		return err
	}

	return a.Invoke(func(cfg flam.IConfig, storeFactory flam.ISecretStoreFactory) error {
		ctx := context.Background()
		store, err := storeFactory.Get("vault")
		if err != nil {
			return err
		}

		// 1. Get reads the field of the secret at the path of the key, from
		// GET {address}/v1/{mount}/data/{path}.
		value, err := store.Get(ctx, key)
		if err != nil {
			return err
		}
		fmt.Printf("1. Get(%q) = %q\n", key, value)

		// 2. GetMap reads every field of the secret at the path.
		path, _, _ := strings.Cut(key, "#")
		fields, err := store.GetMap(ctx, path)
		if err != nil {
			return err
		}
		fmt.Printf("2. GetMap(%q) = %v\n", path, fields)

		// 3. The secrets source put the secret into the configuration.
		fmt.Printf("3. example.password = %q\n", cfg.String("example.password"))
		return nil
	})
}
