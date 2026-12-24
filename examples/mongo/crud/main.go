// Command crud shows the mongo feature on a real deployment: a connection
// pinging its deployment when created, its default database, and
// inserting, finding, updating and deleting documents with the official
// MongoDB driver through it.
//
// Run it from the root of the repository, giving the URI of a MongoDB
// deployment the example may create a collection in, then drop it:
//
//	FLAM_EXAMPLE_MONGO_URI=mongodb://127.0.0.1:27017 go run ./examples/mongo/crud
//
// such as the one of a server started with:
//
//	docker run --rm -p 27017:27017 mongo
//
// Without FLAM_EXAMPLE_MONGO_URI it prints how to run it and exits.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/mongo"
	"github.com/cjdias/flam-in-go/pkg/flam/mongo/connections/standard"
)

// envURI is the environment variable holding the URI of the deployment.
const envURI = "FLAM_EXAMPLE_MONGO_URI"

// collection is the collection of the example, dropped at the end.
const collection = "flam_example_products"

// product is a document of the collection: the bson tags name its
// fields in the documents, "_id" being the primary key MongoDB requires.
type product struct {
	ID    bson.ObjectID `bson:"_id,omitempty"`
	Code  string        `bson:"code"`
	Price int           `bson:"price"`
	Tags  []string      `bson:"tags"`
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the example, so that its deferred cleanups run before main
// exits, even on failure.
func run() error {
	uri := os.Getenv(envURI)
	if uri == "" {
		fmt.Printf("%s is not set: this example needs a MongoDB deployment. Run it with:\n\n", envURI)
		fmt.Printf("  %s=mongodb://127.0.0.1:27017 go run ./examples/mongo/crud\n", envURI)
		return nil
	}

	// As YAML:
	//
	//	flam:
	//	  mongo:
	//	    connections:
	//	      main:
	//	        driver: flam.mongo.connections.driver.standard
	//	        uri: mongodb://127.0.0.1:27017
	//	        database: flam_example
	//	        ping: true
	//	        server_selection_timeout: 5s
	//	        timeout: 10s
	//	        max_pool_size: 20
	//	        close_timeout: 2s
	a := app.New(container.Bag{
		"flam": container.Bag{
			"mongo": container.Bag{
				"connections": container.Bag{
					"main": container.Bag{
						factory.ConfigFieldDriver:    standard.Driver,
						standard.ConfigFieldURI:      uri,
						standard.ConfigFieldDatabase: "flam_example",
						// The creation fails when the deployment cannot
						// be reached within the server selection timeout.
						standard.ConfigFieldPing:                   true,
						standard.ConfigFieldServerSelectionTimeout: "5s",
						// The timeout of every operation, unless its
						// context ends first.
						standard.ConfigFieldTimeout: "10s",
						// The most connections of the pool of a server.
						standard.ConfigFieldMaxPoolSize: 20,
						// The wait of the closing for the operations
						// under way, after which they are cut.
						standard.ConfigFieldCloseTimeout: "2s",
					},
				},
			},
		},
	})
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	for _, b := range []flam.IBundle{mongo.NewBundle(), standard.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	return a.Invoke(func(connections flam.IMongoConnectionFactory) error {
		conn, err := connections.Get("main")
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		fmt.Printf("1. Connected, pinged at creation, to the database %q\n", conn.Database().Name())

		// The collections are those of the driver: flam hands over the
		// client and the default database, and leaves the API of the
		// driver as it is.
		products := conn.Database().Collection(collection)
		defer func() {
			if err := products.Drop(context.Background()); err != nil {
				log.Println("drop:", err)
			}
		}()

		res, err := products.InsertMany(ctx, []any{
			product{Code: "D42", Price: 100, Tags: []string{"tools"}},
			product{Code: "F11", Price: 250, Tags: []string{"tools", "garden"}},
			product{Code: "Z99", Price: 75, Tags: []string{"garden"}},
		})
		if err != nil {
			return err
		}
		fmt.Printf("2. Inserted %d products\n", len(res.InsertedIDs))

		var found product
		if err := products.FindOne(ctx, bson.D{{Key: "code", Value: "F11"}}).Decode(&found); err != nil {
			return err
		}
		fmt.Printf("3. Found %s priced %d, of id %s\n", found.Code, found.Price, found.ID.Hex())

		cursor, err := products.Find(ctx, bson.D{{Key: "tags", Value: "garden"}},
			options.Find().SetSort(bson.D{{Key: "price", Value: 1}}))
		if err != nil {
			return err
		}
		var garden []product
		if err := cursor.All(ctx, &garden); err != nil {
			return err
		}
		fmt.Println("4. The garden products, cheapest first:")
		for _, p := range garden {
			fmt.Printf("   %s at %d\n", p.Code, p.Price)
		}

		updated, err := products.UpdateMany(ctx, bson.D{{Key: "tags", Value: "tools"}},
			bson.D{{Key: "$inc", Value: bson.D{{Key: "price", Value: 10}}}})
		if err != nil {
			return err
		}
		fmt.Printf("5. Raised the price of %d tools\n", updated.ModifiedCount)

		deleted, err := products.DeleteOne(ctx, bson.D{{Key: "code", Value: "Z99"}})
		if err != nil {
			return err
		}
		count, err := products.CountDocuments(ctx, bson.D{})
		if err != nil {
			return err
		}
		fmt.Printf("6. Deleted %d product, %d left\n", deleted.DeletedCount, count)
		return nil
	})
}
