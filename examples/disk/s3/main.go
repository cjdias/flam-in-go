// Command s3 shows a disk over a bucket of Amazon S3, or of a storage
// speaking its API, such as MinIO or localstack: configuring the bucket,
// the prefix of the disk inside it, the endpoint, the path style and the
// credentials, then using the bucket as a file system. The keys of the
// objects are the paths of the files under the prefix, and the
// directories are the common prefixes of the keys.
//
// Run it from the root of the repository:
//
//	go run ./examples/disk/s3
//
// It needs no external service: it starts an in-process fake S3 storage
// (github.com/johannesboyne/gofakes3) on a free local port. To use a real
// bucket, give the disk its bucket and region, and no endpoint, the
// credentials coming from the default chain of AWS (environment, shared
// files, roles of the platform) unless set in its configuration.
package main

import (
	"fmt"
	"io/fs"
	"log"
	"net/http/httptest"
	"os"
	"path/filepath"

	"github.com/johannesboyne/gofakes3"
	"github.com/johannesboyne/gofakes3/backend/s3mem"
	"github.com/spf13/afero"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/disk"
	"github.com/cjdias/flam-in-go/pkg/flam/disk/disks/s3"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
)

// bucket is the bucket of the fake storage.
const bucket = "flam-example"

func main() {
	// The fake storage, holding an empty bucket. backend is kept to list
	// the keys of the bucket at the end, as S3 itself sees them.
	backend := s3mem.New()
	if err := backend.CreateBucket(bucket); err != nil {
		log.Fatal(err)
	}
	server := httptest.NewServer(gofakes3.New(backend).Server())
	defer server.Close()

	// The disk would otherwise look up the region and credentials of the
	// machine; the instance metadata service only exists on EC2.
	if err := os.Setenv("AWS_EC2_METADATA_DISABLED", "true"); err != nil {
		log.Fatal(err)
	}

	// The s3 driver is registered by app.New, along with the other disk
	// drivers. The disk "uploads" is the "uploads" prefix of the bucket.
	// In YAML:
	//
	//	flam:
	//	  disk:
	//	    disks:
	//	      uploads:
	//	        driver: flam.disk.disks.driver.s3
	//	        bucket: flam-example
	//	        prefix: uploads
	//	        region: us-east-1
	//	        endpoint: http://127.0.0.1:54321
	//	        path_style: true
	//	        access_key: example
	//	        secret_key: example
	a := app.New(container.Bag{
		disk.DiskConfigPath: container.Bag{
			"uploads": container.Bag{
				factory.ConfigFieldDriver: s3.Driver,
				s3.ConfigFieldBucket:      bucket,
				s3.ConfigFieldPrefix:      "uploads",
				s3.ConfigFieldRegion:      "us-east-1",
				// the endpoint replaces the one of AWS, as for MinIO
				s3.ConfigFieldEndpoint: server.URL,
				// the bucket in the path of the requests, rather than in
				// the host name, as most S3 compatible storages expect
				s3.ConfigFieldPathStyle: true,
				// static credentials, rather than those of the AWS chain
				s3.ConfigFieldAccessKey: "example",
				s3.ConfigFieldSecretKey: "example",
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

	// The objects of the bucket, as S3 holds them: the files of the disk
	// under its prefix.
	list, err := backend.ListBucket(bucket, &gofakes3.Prefix{}, gofakes3.ListBucketPage{})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("5. The keys of the objects of the bucket:")
	for _, item := range list.Contents {
		fmt.Println("  ", item.Key)
	}
}

// run uses the disk as any other: it is an afero.Fs.
func run(disks flam.IDiskFactory) error {
	d, err := disks.Get("uploads")
	if err != nil {
		return err
	}
	fmt.Printf("1. Disk %q is a %s\n", d.Id(), d.Name())

	// 2. Writing files stores objects; the directories need no creation,
	// as a key holding slashes makes its directories exist, but MkdirAll
	// works, as the code written for other disks expects.
	if err := d.MkdirAll("/avatars", 0o755); err != nil {
		return err
	}
	for path, content := range map[string]string{
		"/avatars/ada.png":   "png of ada",
		"/avatars/alan.png":  "png of alan",
		"/docs/contract.pdf": "pdf",
	} {
		if err := afero.WriteFile(d, path, []byte(content), 0o644); err != nil {
			return err
		}
	}
	fmt.Println("2. Wrote three files")

	// 3. Reading, listing and stating them.
	content, err := afero.ReadFile(d, "/avatars/ada.png")
	if err != nil {
		return err
	}
	fmt.Printf("3. /avatars/ada.png = %q\n", content)
	entries, err := afero.ReadDir(d, "/avatars")
	if err != nil {
		return err
	}
	for _, e := range entries {
		fmt.Printf("   /avatars holds %s, %d bytes\n", e.Name(), e.Size())
	}
	if err := afero.Walk(d, "/", func(path string, info fs.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			fmt.Println("   walk:", filepath.ToSlash(path))
		}
		return nil
	}); err != nil {
		return err
	}

	// 4. Renaming copies the object to its new key, then removes the old
	// one, as S3 has no rename; removing deletes the object.
	if err := d.Rename("/docs/contract.pdf", "/docs/signed.pdf"); err != nil {
		return err
	}
	if err := d.Remove("/avatars/alan.png"); err != nil {
		return err
	}
	fmt.Println("4. Renamed /docs/contract.pdf to /docs/signed.pdf, removed /avatars/alan.png")
	return nil
}
