// Command gcs shows a disk over a bucket of Google Cloud Storage, or of an
// emulator of its JSON API: configuring the bucket, the prefix of the disk
// inside it, the endpoint and the credentials, then using the bucket as a
// file system, the files being the objects whose names start with the
// prefix.
//
// Run it from the root of the repository, against an emulator such as
// fake-gcs-server:
//
//	docker run --rm -p 4443:4443 fsouza/fake-gcs-server -scheme http
//	FLAM_EXAMPLE_GCS_ENDPOINT=http://localhost:4443/storage/v1/ go run ./examples/disk/gcs
//
// It needs the JSON API of a storage, whose URL it reads from the
// FLAM_EXAMPLE_GCS_ENDPOINT environment variable, and creates the bucket
// named by FLAM_EXAMPLE_GCS_BUCKET, "flam-example" by default, when
// missing. Without FLAM_EXAMPLE_GCS_ENDPOINT, it prints how to run it and
// exits successfully. The requests are sent without credentials, as an
// emulator expects; a real bucket is reached with a credentials file or
// JSON, or with the application default credentials of Google Cloud.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"cloud.google.com/go/storage"
	"github.com/spf13/afero"
	"google.golang.org/api/option"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/disk"
	"github.com/cjdias/flam-in-go/pkg/flam/disk/disks/gcs"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
)

func main() {
	endpoint := os.Getenv("FLAM_EXAMPLE_GCS_ENDPOINT")
	if endpoint == "" {
		fmt.Println("This example needs the JSON API of a Google Cloud Storage emulator, such as:")
		fmt.Println("  docker run --rm -p 4443:4443 fsouza/fake-gcs-server -scheme http")
		fmt.Println("  FLAM_EXAMPLE_GCS_ENDPOINT=http://localhost:4443/storage/v1/ go run ./examples/disk/gcs")
		return
	}
	bucket := os.Getenv("FLAM_EXAMPLE_GCS_BUCKET")
	if bucket == "" {
		bucket = "flam-example"
	}
	if err := createBucket(endpoint, bucket); err != nil {
		log.Fatal(err)
	}

	// The gcs driver is registered by app.New, along with the other disk
	// drivers. The disk "media" is the "media" prefix of the bucket. In
	// YAML:
	//
	//	flam:
	//	  disk:
	//	    disks:
	//	      media:
	//	        driver: flam.disk.disks.driver.gcs
	//	        bucket: flam-example
	//	        prefix: media
	//	        endpoint: http://localhost:4443/storage/v1/
	//	        anonymous: true
	//
	// For a real bucket, leave the endpoint out, and either leave the
	// credentials out, for the application default credentials, or set
	// credentials_file (or credentials_json) and credentials_type, such
	// as "service_account".
	a := app.New(container.Bag{
		disk.DiskConfigPath: container.Bag{
			"media": container.Bag{
				factory.ConfigFieldDriver: gcs.Driver,
				gcs.ConfigFieldBucket:     bucket,
				gcs.ConfigFieldPrefix:     "media",
				gcs.ConfigFieldEndpoint:   endpoint,
				gcs.ConfigFieldAnonymous:  true,
			},
		},
	})
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	if err := a.Invoke(run); err != nil {
		log.Fatal(err)
	}
}

// run uses the disk as any other: it is an afero.Fs. Each gcs disk holds
// its own client, closed with the disk when the application closes the
// disk factory.
func run(disks flam.IDiskFactory) error {
	d, err := disks.Get("media")
	if err != nil {
		return err
	}
	fmt.Printf("1. Disk %q is a %s\n", d.Id(), d.Name())

	if err := afero.WriteFile(d, "/covers/2026.jpg", []byte("jpg"), 0o644); err != nil {
		return err
	}
	if err := afero.WriteFile(d, "/covers/2027.jpg", []byte("jpeg"), 0o644); err != nil {
		return err
	}
	fmt.Println("2. Wrote /covers/2026.jpg and /covers/2027.jpg")

	entries, err := afero.ReadDir(d, "/covers")
	if err != nil {
		return err
	}
	for _, e := range entries {
		fmt.Printf("3. /covers holds %s, %d bytes\n", e.Name(), e.Size())
	}

	if err := d.Remove("/covers/2027.jpg"); err != nil {
		return err
	}
	content, err := afero.ReadFile(d, "/covers/2026.jpg")
	if err != nil {
		return err
	}
	fmt.Printf("4. Removed /covers/2027.jpg; /covers/2026.jpg = %q\n", content)
	return d.RemoveAll("/covers")
}

// createBucket creates the bucket on the emulator, unless it exists, with
// the client library of Google Cloud Storage, as the disk does not create
// buckets.
func createBucket(endpoint, bucket string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client, err := storage.NewClient(ctx, option.WithEndpoint(endpoint), option.WithoutAuthentication())
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()

	_, err = client.Bucket(bucket).Attrs(ctx)
	if !errors.Is(err, storage.ErrBucketNotExist) {
		return err
	}
	err = client.Bucket(bucket).Create(ctx, "flam-example", nil)
	if err != nil && strings.Contains(err.Error(), "already") {
		return nil
	}
	return err
}
