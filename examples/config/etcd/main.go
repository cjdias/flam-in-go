// Command etcd shows the etcd source of the flam configuration: the
// configuration read from an etcd cluster, either a single key holding a
// YAML document, or the tree of keys under a prefix, each key becoming a
// configuration path.
//
// Run it from the root of the repository, with an etcd server:
//
//	docker run --rm -d -p 2379:2379 --name etcd quay.io/coreos/etcd:v3.6.0 \
//	  etcd --advertise-client-urls http://0.0.0.0:2379 --listen-client-urls http://0.0.0.0:2379
//	FLAM_EXAMPLE_ETCD_ENDPOINTS=127.0.0.1:2379 go run ./examples/config/etcd
//
// It needs the endpoints of the cluster, separated by commas, in the
// FLAM_EXAMPLE_ETCD_ENDPOINTS environment variable: without it, it prints
// how to run it and exits successfully. It writes its keys under
// "/flam-example/", with the etcd v3 client, and deletes them at the end.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/config"
	"github.com/cjdias/flam-in-go/pkg/flam/config/parsers/yaml"
	"github.com/cjdias/flam-in-go/pkg/flam/config/sources/etcd"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
)

// envEndpoints is the environment variable holding the endpoints.
const envEndpoints = "FLAM_EXAMPLE_ETCD_ENDPOINTS"

// The keys of the example: a YAML document, and a tree of plain values.
const (
	documentKey = "/flam-example/app.yaml"
	document    = "app:\n  name: shop\n  port: 8080\n"
	treePrefix  = "/flam-example/tree"
)

// tree is the tree of keys under treePrefix, by key relative to it.
var tree = map[string]string{
	"db/host":  "db.internal",
	"db/user":  "shop",
	"features": "checkout,search",
}

func main() {
	value := os.Getenv(envEndpoints)
	if value == "" {
		fmt.Println("This example needs an etcd server. Start one, for example with:")
		fmt.Println()
		fmt.Println("  docker run --rm -d -p 2379:2379 --name etcd quay.io/coreos/etcd:v3.6.0 \\")
		fmt.Println("    etcd --advertise-client-urls http://0.0.0.0:2379 --listen-client-urls http://0.0.0.0:2379")
		fmt.Println()
		fmt.Println("then run the example with its endpoints:")
		fmt.Println()
		fmt.Println("  " + envEndpoints + "=127.0.0.1:2379 go run ./examples/config/etcd")
		return
	}
	endpoints := strings.Split(value, ",")

	// The keys are written with the etcd v3 client, as another program,
	// or an operator with etcdctl, would.
	client, err := clientv3.New(clientv3.Config{Endpoints: endpoints, DialTimeout: 5 * time.Second})
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = client.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := client.Put(ctx, documentKey, document); err != nil {
		log.Fatal(err)
	}
	for key, value := range tree {
		if _, err := client.Put(ctx, treePrefix+"/"+key, value); err != nil {
			log.Fatal(err)
		}
	}
	defer func() { _, _ = client.Delete(ctx, "/flam-example/", clientv3.WithPrefix()) }()
	fmt.Println("1. wrote", documentKey, "and the tree under", treePrefix)

	// Two etcd sources: one reading the YAML document of a key, with the
	// yaml parser, as the default parser is json; the other reading every
	// key under a prefix, without parser, so that each value is stored as
	// its string at the path of its key relative to the prefix, its
	// slashes turned into dots: /flam-example/tree/db/host is stored at
	// db.host. Each source has an etcd client of its own, closed with it.
	//
	// The equivalent YAML would be:
	//
	//	flam:
	//	  config:
	//	    sources:
	//	      document:
	//	        driver: flam.config.sources.driver.etcd
	//	        endpoints: [127.0.0.1:2379]
	//	        key: /flam-example/app.yaml
	//	        parser: yaml
	//	      tree:
	//	        driver: flam.config.sources.driver.etcd
	//	        endpoints: [127.0.0.1:2379]
	//	        key: /flam-example/tree
	//	        recursive: true
	//	        parser: ""
	//
	// The username, password, timeout and TLS files have fields of their
	// own too.
	list := make([]any, len(endpoints))
	for i, e := range endpoints {
		list[i] = e
	}
	a := app.New(container.Bag{
		config.SourceConfigPath: container.Bag{
			"document": container.Bag{
				factory.ConfigFieldDriver: etcd.Driver,
				etcd.ConfigFieldEndpoints: list,
				etcd.ConfigFieldKey:       documentKey,
				etcd.ConfigFieldParser:    yaml.Id,
			},
			"tree": container.Bag{
				factory.ConfigFieldDriver: etcd.Driver,
				etcd.ConfigFieldEndpoints: list,
				etcd.ConfigFieldKey:       treePrefix,
				etcd.ConfigFieldRecursive: true,
				etcd.ConfigFieldParser:    "",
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
	// keeps the values when the count and the highest revision of the
	// keys did not change.
	if err := a.Boot(); err != nil {
		log.Fatal(err)
	}
	fmt.Println("2. booted: the etcd sources read their keys")

	err = a.Invoke(func(cfg flam.IConfig) {
		fmt.Println("3. app.name =", cfg.String("app.name"), " app.port =", cfg.Int("app.port"), "(document)")
		fmt.Println("   db.host =", cfg.String("db.host"), " db.user =", cfg.String("db.user"),
			" features =", cfg.String("features"), "(tree)")
	})
	if err != nil {
		log.Fatal(err)
	}
}
