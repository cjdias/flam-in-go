# disk

A disk is a file system, an `afero.Fs`, held by the `flam.IDiskFactory` of
the application, which creates each disk configured at
`flam.disk.disks` on first use. Code written against a disk runs unchanged
on the local file system, in memory in its tests, or on a bucket. The
`disk` bundle and the drivers of `disk/disks` (memory, local, s3, gcs) are
core bundles registered by `app.New`, which also configure two disks:
`memory` and `local`, the whole file system.

| Folder | What it shows | Needs |
|---|---|---|
| [basics](basics) | the default memory and local disks, a local disk restricted to a root directory (paths escaping it refused), the file operations of a disk (`MkdirAll`, write, read, `Stat`, `Rename`, `Walk`) | nothing (temporary directory) |
| [factory](factory) | several disks of several drivers: `Available`, `Stored`, `Get`, `Generate`, `Store`, `Remove`, copying files between disks, a custom read-only disk driver provided in `disk.DiskCreatorGroup`, the factory errors | nothing (temporary directories) |
| [s3](s3) | a disk over an S3 bucket: bucket, prefix, region, endpoint, path style, static credentials; the keys of the objects behind the files | nothing (in-process fake S3, gofakes3) |
| [gcs](gcs) | a disk over a Google Cloud Storage bucket: bucket, prefix, endpoint, anonymous access; credentials for a real bucket | a GCS emulator: `FLAM_EXAMPLE_GCS_ENDPOINT` (optional `FLAM_EXAMPLE_GCS_BUCKET`); exits 0 without it |
