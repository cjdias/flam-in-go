package database

import (
	"gorm.io/gorm"
	"gorm.io/plugin/dbresolver"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/migration"
)

// Row is the gorm model of the [Table] table, holding the bucket of a key.
type Row struct {
	// ID is the key of the bucket, or "sha256:" followed by the hex
	// SHA-256 hash of the key when it is longer than 191 bytes, or
	// starts with "sha256:".
	ID string `gorm:"primaryKey;size:191"`

	// FullAt is the time the bucket is full again, in microseconds since
	// the Unix epoch.
	FullAt int64 `gorm:"not null;index"`
}

// TableName returns [Table], the table of the model.
func (Row) TableName() string {
	return Table
}

// Migrate creates or updates the [Table] table of the database, as the
// stores do when created unless their [ConfigFieldMigrate] field is false,
// failing with the error wrapping [ErrMigrate]. It reads the schema from
// the write sources, never from a read replica.
func Migrate(
	db *gorm.DB,
) error {
	if err := db.Clauses(dbresolver.Write).AutoMigrate(&Row{}); err != nil {
		return newErrMigrate(migrateMessage, err)
	}
	return nil
}

// NewMigration returns the [flam.IMigration] of the id, group and
// dependencies creating the [Table] table with [Migrate] and dropping it,
// for the applications migrating their databases with
// [github.com/cjdias/flam-in-go/pkg/flam/migration], whose stores then set
// [ConfigFieldMigrate] to false.
func NewMigration(
	id string,
	group string,
	dependencies ...string,
) flam.IMigration {
	return migration.NewMigration(id, migrationDescription, group, dependencies,
		func(connection flam.IDatabaseConnection) error {
			return Migrate(connection.Gorm())
		},
		func(connection flam.IDatabaseConnection) error {
			return connection.Migrator().DropTable(Table)
		})
}

// Messages and descriptions of Migrate and NewMigration.
const (
	migrateMessage       = "unable to migrate rate limit table"
	migrationDescription = "create the " + Table + " table"
)
