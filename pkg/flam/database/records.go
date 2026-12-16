package database

import (
	"context"
	"errors"
	"reflect"
	"slices"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/schema"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

// FindMaxLimit is the most records [Find] answers, the limit of a request
// setting none, or a greater one.
const FindMaxLimit = 500

// Find returns the records of kind T the request selects, a page of
// [FindMaxLimit] records at most, sorted, last, by their primary key, when
// of a single column and not sorted by it already, so that the records of a
// page are always the same ones, along with the number of records the
// filters of the request select. The request is left as it is.
func Find[T any](
	ctx context.Context,
	store flam.IDatabaseStore,
	request *Request,
) ([]T, int64, error) {
	db := store.DB(ctx)

	var total int64
	if err := request.FilterScope(db.Model(new(T))).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	request = request.Clone()
	if request.Limit == nil || *request.Limit > FindMaxLimit {
		limit := FindMaxLimit
		request.Limit = &limit
	}
	if column := primaryColumn[T](db); column != "" && !slices.ContainsFunc(request.Sorters, func(sorter RequestSort) bool {
		return sorter.Field == column
	}) {
		request.AddSort(column)
	}

	list := []T{}
	if err := request.Scope(db.Model(new(T))).Find(&list).Error; err != nil {
		return nil, 0, err
	}
	return list, total, nil
}

// Get returns the first record of kind T the request selects, by its
// sorters, then by its primary key, or nil when it selects none.
func Get[T any](
	ctx context.Context,
	store flam.IDatabaseStore,
	request *Request,
) (*T, error) {
	var model T
	err := request.Scope(store.DB(ctx)).First(&model).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return nil, nil
	case err != nil:
		return nil, err
	}
	return &model, nil
}

// Exists tells whether the filters of the request select a record of kind
// T, such as one holding a value to be unique, the soft deleted ones
// included when the request includes them. A record to leave out, such as
// the one being checked, is left out by a filter of the request, such as
// on "id <>".
func Exists[T any](
	ctx context.Context,
	store flam.IDatabaseStore,
	request *Request,
) (bool, error) {
	var found []int
	res := request.FilterScope(store.DB(ctx).Model(new(T))).Select("1").Limit(1).Find(&found)
	if res.Error != nil {
		return false, res.Error
	}
	return len(found) > 0, nil
}

// ExistsOther tells whether the filters of the request select a record of
// kind T other than the one of the primary key id, the soft deleted ones
// included, such as one holding a value the record checked is to hold
// alone. A zero or nil id leaves out no record, as for a record not stored
// yet. It fails with [ErrNoPrimaryKey] when given an id and the records of
// kind T have no primary key of a single column. The request is left as it
// is.
func ExistsOther[T any](
	ctx context.Context,
	store flam.IDatabaseStore,
	request *Request,
	id any,
) (bool, error) {
	request = request.Clone()
	request.SoftDeleted = true
	if id != nil && !reflect.ValueOf(id).IsZero() {
		column := primaryColumn[T](store.DB(ctx))
		if column == "" {
			return false, ErrNoPrimaryKey
		}
		request.AddFilter(column, "<>", id)
	}
	return Exists[T](ctx, store, request)
}

// Create stores the record, without its relations, setting its primary key
// and its timestamps, in a transaction of its own, or in a savepoint of
// the transaction the context carries, so that a failing write leaves that
// transaction usable, as PostgreSQL leaves none it fails a statement of.
//
// The savepoints are those of gorm, which opens none when the gorm
// configuration of the connection sets DisableNestedTransaction, as the
// "disable_nested_transaction" field of
// [github.com/cjdias/flam-in-go/pkg/flam/database/configs/standard] does:
// the write then runs in the transaction the context carries as it is, so
// that a failing one is not rolled back on its own and, on PostgreSQL,
// leaves that transaction aborted, failing its later statements until it
// is rolled back. The same holds for Update, Remove, RemoveWhere and the
// Transaction and Snapshot methods of a store, the guarantee of a usable
// transaction requiring the savepoints to stay enabled.
func Create[T any](
	ctx context.Context,
	store flam.IDatabaseStore,
	model *T,
) error {
	return store.DB(ctx).Transaction(func(tx *gorm.DB) error {
		return tx.Omit(clause.Associations).Create(model).Error
	})
}

// Update stores the fields of the record, by their names in the model,
// without its relations, along with its fields of update time, soft
// deleted or not, in a transaction of its own, or in a savepoint of the
// transaction the context carries, as Create does. Its zero values are
// stored too. It fails with [ErrNoRecord] when no record of its primary key
// is stored, and with gorm.ErrMissingWhereClause when its primary key is
// zero. A record of no fields to update, nor of update time, is left as it
// is.
//
// On MySQL, whose drivers count the rows changed rather than those
// found, unless asked to count those found with the "clientFoundRows"
// parameter, a write leaving every field as it was fails with ErrNoRecord.
func Update[T any](
	ctx context.Context,
	store flam.IDatabaseStore,
	model *T,
	fields []string,
) error {
	db := store.DB(ctx)
	fields = append(slices.Clone(fields), updateTimeFields[T](db)...)
	if len(fields) == 0 {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		res := tx.Unscoped().Model(model).Omit(clause.Associations).Select(fields).Updates(model)
		switch {
		case res.Error != nil:
			return res.Error
		case res.RowsAffected == 0:
			return ErrNoRecord
		}
		return nil
	})
}

// Remove soft deletes the record, or deletes it for good when permanent or
// when its kind is not soft deleted, in a transaction of its own, or in a
// savepoint of the transaction the context carries, as Create does.
// Removing a record stored no more, or soft deleted already, does nothing.
// It fails with gorm.ErrMissingWhereClause when its primary key is zero.
func Remove[T any](
	ctx context.Context,
	store flam.IDatabaseStore,
	model *T,
	permanent bool,
) error {
	return store.DB(ctx).Transaction(func(tx *gorm.DB) error {
		if permanent {
			tx = tx.Unscoped()
		}
		return tx.Delete(model).Error
	})
}

// Recover restores the soft deleted record, clearing its gorm.DeletedAt
// field, along with its fields of update time, as [Update] does, failing
// as it does. Recovering a record not soft deleted leaves it as it is. It
// fails with [ErrNotSoftDeleted] when the records of kind T have no
// gorm.DeletedAt field.
func Recover[T any](
	ctx context.Context,
	store flam.IDatabaseStore,
	model *T,
) error {
	field := deletedAtField[T](store.DB(ctx))
	if field == nil {
		return ErrNotSoftDeleted
	}
	value := field.ReflectValueOf(ctx, reflect.ValueOf(model).Elem())
	deletedAt, _ := value.Interface().(gorm.DeletedAt)
	if !deletedAt.Valid {
		return nil
	}
	value.Set(reflect.ValueOf(gorm.DeletedAt{}))
	return Update(ctx, store, model, []string{field.Name})
}

// RemoveWhere deletes for good the records of kind T the filters of the
// request select, soft deleted or not, in a transaction of its own, or in
// a savepoint of the transaction the context carries, as Create does,
// returning their number. It fails with gorm.ErrMissingWhereClause when
// the request has no filter, rather than deleting every record.
func RemoveWhere[T any](
	ctx context.Context,
	store flam.IDatabaseStore,
	request *Request,
) (int64, error) {
	var removed int64
	err := store.DB(ctx).Transaction(func(tx *gorm.DB) error {
		res := request.FilterScope(tx.Unscoped()).Delete(new(T))
		removed = res.RowsAffected
		return res.Error
	})
	if err != nil {
		return 0, err
	}
	return removed, nil
}

// primaryColumn returns the column of the primary key of the records of
// kind T, empty when they have none of a single column.
func primaryColumn[T any](
	db *gorm.DB,
) string {
	stmt := &gorm.Statement{DB: db}
	if err := stmt.Parse(new(T)); err != nil || stmt.Schema == nil {
		return ""
	}
	if field := stmt.Schema.PrioritizedPrimaryField; field != nil && len(stmt.Schema.PrimaryFields) == 1 {
		return field.DBName
	}
	return ""
}

// deletedAtField returns the gorm.DeletedAt field of the records of kind
// T, nil when they have none.
func deletedAtField[T any](
	db *gorm.DB,
) *schema.Field {
	stmt := &gorm.Statement{DB: db}
	if err := stmt.Parse(new(T)); err != nil || stmt.Schema == nil {
		return nil
	}
	for _, field := range stmt.Schema.Fields {
		if field.FieldType == reflect.TypeFor[gorm.DeletedAt]() {
			return field
		}
	}
	return nil
}

// updateTimeFields returns the names of the fields of the records of kind
// T gorm sets to the time of their update, such as UpdatedAt.
func updateTimeFields[T any](
	db *gorm.DB,
) []string {
	stmt := &gorm.Statement{DB: db}
	if err := stmt.Parse(new(T)); err != nil || stmt.Schema == nil {
		return nil
	}
	var fields []string
	for _, field := range stmt.Schema.Fields {
		if field.AutoUpdateTime > 0 {
			fields = append(fields, field.Name)
		}
	}
	return fields
}
