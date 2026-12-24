// Command consul shows the Consul source of the flam configuration: the
// configuration read from the KV store of a HashiCorp Consul agent, either
// a single key holding a JSON document, or the tree of keys under a
// prefix, each key becoming a configuration path.
//
// Run it from the root of the repository, with a Consul agent:
//
//	docker run --rm -d -p 8500:8500 --name consul hashicorp/consul agent -dev -client 0.0.0.0
//	FLAM_EXAMPLE_CONSUL_ADDR=http://127.0.0.1:8500 go run ./examples/config/consul
//
// It needs the address of the agent in the FLAM_EXAMPLE_CONSUL_ADDR
// environment variable: without it, it prints how to run it and exits
// successfully. It writes its keys under "flam-example/", with the Consul
// client library, and deletes them at the end.
package main

import (
	"fmt"
	"log"
	"os"

	"github.com/hashicorp/consul/api"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/config"
	"github.com/cjdias/flam-in-go/pkg/flam/config/sources/consul"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
)

// envAddr is the environment variable holding the URL of the agent.
const envAddr = "FLAM_EXAMPLE_CONSUL_ADDR"

// The keys of the example: a JSON document, and a tree of plain values.
const (
	documentKey = "flam-example/app.json"
	document    = `{"app": {"name": "shop", "port": 8080}}`
	treePrefix  = "flam-example/tree"
)

// tree is the tree of keys under treePrefix, by key relative to it.
var tree = map[string]string{
	"db/host":  "db.internal",
	"db/user":  "shop",
	"features": "checkout,search",
}

func main() {
	addr := os.Getenv(envAddr)
	if addr == "" {
		fmt.Println("This example needs a Consul agent. Start one, for example with:")
		fmt.Println()
		fmt.Println("  docker run --rm -d -p 8500:8500 --name consul hashicorp/consul agent -dev -client 0.0.0.0")
		fmt.Println()
		fmt.Println("then run the example with its address:")
		fmt.Println()
		fmt.Println("  " + envAddr + "=http://127.0.0.1:8500 go run ./examples/config/consul")
		return
	}

	// The keys are written with the Consul client library, as another
	// program, or an operator with the consul CLI, would.
	client, err := api.NewClient(&api.Config{Address: addr})
	if err != nil {
		log.Fatal(err)
	}
	kv := client.KV()
	if _, err := kv.Put(&api.KVPair{Key: documentKey, Value: []byte(document)}, nil); err != nil {
		log.Fatal(err)
	}
	for key, value := range tree {
		if _, err := kv.Put(&api.KVPair{Key: treePrefix + "/" + key, Value: []byte(value)}, nil); err != nil {
			log.Fatal(err)
		}
	}
	defer func() { _, _ = kv.DeleteTree("flam-example/", nil) }()
	fmt.Println("1. wrote", documentKey, "and the tree under", treePrefix)

	// Two consul sources: one reading the JSON document of a key, parsed
	// with the json parser, the default; the other reading every key
	// under a prefix, without parser, so that each value is stored as its
	// string at the path of its key relative to the prefix, its slashes
	// turned into dots: flam-example/tree/db/host is stored at db.host.
	//
	// The equivalent YAML would be:
	//
	//	flam:
	//	  config:
	//	    sources:
	//	      document:
	//	        driver: flam.config.sources.driver.consul
	//	        address: http://127.0.0.1:8500
	//	        key: flam-example/app.json
	//	      tree:
	//	        driver: flam.config.sources.driver.consul
	//	        address: http://127.0.0.1:8500
	//	        key: flam-example/tree
	//	        recursive: true
	//	        parser: ""
	//
	// The token, datacenter, timeout and TLS files have fields of their
	// own too; an empty token takes the one of CONSUL_HTTP_TOKEN, as the
	// Consul client does.
	a := app.New(container.Bag{
		config.SourceConfigPath: container.Bag{
			"document": container.Bag{
				factory.ConfigFieldDriver: consul.Driver,
				consul.ConfigFieldAddress: addr,
				consul.ConfigFieldKey:     documentKey,
			},
			"tree": container.Bag{
				factory.ConfigFieldDriver:   consul.Driver,
				consul.ConfigFieldAddress:   addr,
				consul.ConfigFieldKey:       treePrefix,
				consul.ConfigFieldRecursive: true,
				consul.ConfigFieldParser:    "",
			},
		},
	})
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// The boot creates the sources, which read their keys once. Set
	// config.ReloadPeriodConfigPath to poll them periodically: a reload
	// keeps the values when the index of the KV store did not change.
	if err := a.Boot(); err != nil {
		log.Fatal(err)
	}
	fmt.Println("2. booted: the consul sources read their keys")

	err = a.Invoke(func(cfg flam.IConfig) {
		fmt.Println("3. app.name =", cfg.String("app.name"), " app.port =", cfg.Int("app.port"), "(document)")
		fmt.Println("   db.host =", cfg.String("db.host"), " db.user =", cfg.String("db.user"),
			" features =", cfg.String("features"), "(tree)")
	})
	if err != nil {
		log.Fatal(err)
	}
}
