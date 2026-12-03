package database

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/database"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

// owner is the soft deleted model of the tests of the records, of a
// relation.
type owner struct {
	gorm.Model
	Name string
	Size int
	Pets []pet
}

// pet is the related model of owner.
type pet struct {
	gorm.Model
	OwnerID uint
	Name    string
}

// tag is the model of the tests of no time field.
type tag struct {
	ID   uint
	Name string
}

// pair is the model of the tests of a primary key of two columns.
type pair struct {
	A    int `gorm:"primaryKey;autoIncrement:false"`
	B    int `gorm:"primaryKey;autoIncrement:false"`
	Name string
}

// newRecordStore returns the store over a new SQLite database holding the
// tables of the models of the tests of the records.
func newRecordStore(t *testing.T) flam.IDatabaseStore {
	t.Helper()
	s, _ := newStore(t, "main")
	testutil.NoError(t, s.Connection().AutoMigrate(&owner{}, &pet{}, &tag{}, &pair{}))
	return s
}

// tableStore is the store whose sessions select the column of the table,
// such as for the records of a kind gorm cannot parse, of no schema.
type tableStore struct {
	flam.IDatabaseStore
	table  string
	column string
}

// DB returns the session of the store, on the table, selecting the column.
func (s tableStore) DB(ctx context.Context) *gorm.DB {
	return s.IDatabaseStore.DB(ctx).Table(s.table).Select(s.column)
}

// addOwners stores the owners of the names, in order.
func addOwners(t *testing.T, s flam.IDatabaseStore, names ...string) []owner {
	t.Helper()
	owners := make([]owner, len(names))
	for i, name := range names {
		owners[i] = owner{Name: name, Size: i + 1}
		testutil.NoError(t, s.DB(context.Background()).Create(&owners[i]).Error)
	}
	return owners
}

// ownerNames returns the names of the owners.
func ownerNames(owners []owner) []string {
	names := []string{}
	for _, o := range owners {
		names = append(names, o.Name)
	}
	return names
}

// canceled returns a context already canceled.
func canceled() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

func Test_Find(t *testing.T) {
	t.Run("should answer the page along with the number of records of the filters", func(t *testing.T) {
		s := newRecordStore(t)
		addOwners(t, s, "a", "b", "c", "d", "x")
		r := &database.Request{}
		r.Paginate(1, 2).AddFilter("name", "<>", "x").AddSort("name", flam.RequestSortDesc)
		want := r.Clone()

		list, total, err := database.Find[owner](context.Background(), s, r)
		testutil.NoError(t, err)
		testutil.Equal(t, "names", ownerNames(list), []string{"c", "b"})
		testutil.Equal(t, "total", total, int64(4))
		testutil.Equal(t, "request", r, want)
	})

	t.Run("should answer an empty list for no record", func(t *testing.T) {
		list, total, err := database.Find[owner](context.Background(), newRecordStore(t), &database.Request{})
		testutil.NoError(t, err)
		testutil.Equal(t, "list", list, []owner{})
		testutil.Equal(t, "total", total, int64(0))
	})

	t.Run("should bound the page by the most records it answers", func(t *testing.T) {
		s := newRecordStore(t)
		tags := make([]tag, database.FindMaxLimit+1)
		testutil.NoError(t, s.DB(context.Background()).CreateInBatches(tags, 100).Error)

		for _, tc := range []struct {
			name  string
			limit *int
		}{
			{name: "no limit", limit: nil},
			{name: "a greater limit", limit: intPtr(database.FindMaxLimit + 1)},
		} {
			t.Run(tc.name, func(t *testing.T) {
				list, total, err := database.Find[tag](context.Background(), s, &database.Request{Limit: tc.limit})
				testutil.NoError(t, err)
				testutil.Equal(t, "list", len(list), database.FindMaxLimit)
				testutil.Equal(t, "total", total, int64(database.FindMaxLimit+1))
			})
		}
	})

	t.Run("should sort by the primary key last, unless sorted by it already", func(t *testing.T) {
		s := newRecordStore(t)
		owners := addOwners(t, s, "b", "a", "b", "a")

		r := &database.Request{}
		r.AddSort("name", flam.RequestSortDesc)
		list, _, err := database.Find[owner](context.Background(), s, r)
		testutil.NoError(t, err)
		ids := []uint{}
		for _, o := range list {
			ids = append(ids, o.ID)
		}
		testutil.Equal(t, "ids", ids, []uint{owners[0].ID, owners[2].ID, owners[1].ID, owners[3].ID})

		r = &database.Request{}
		r.AddSort("id", flam.RequestSortDesc)
		list, _, err = database.Find[owner](context.Background(), s, r)
		testutil.NoError(t, err)
		testutil.Equal(t, "by id", ownerNames(list), []string{"a", "b", "a", "b"})
	})

	t.Run("should sort records of a primary key of two columns as asked", func(t *testing.T) {
		s := newRecordStore(t)
		for _, p := range []pair{{A: 2, B: 1, Name: "x"}, {A: 1, B: 2, Name: "y"}} {
			testutil.NoError(t, s.DB(context.Background()).Create(&p).Error)
		}
		r := &database.Request{}
		r.AddSort("name", flam.RequestSortDesc)

		list, _, err := database.Find[pair](context.Background(), s, r)
		testutil.NoError(t, err)
		testutil.Equal(t, "list", list, []pair{{A: 1, B: 2, Name: "y"}, {A: 2, B: 1, Name: "x"}})
	})

	t.Run("should not sort by a primary key a kind gorm cannot parse, such as of a table the store names", func(t *testing.T) {
		s := newRecordStore(t)
		for _, name := range []string{"b", "a"} {
			testutil.NoError(t, s.DB(context.Background()).Create(&tag{Name: name}).Error)
		}
		r := &database.Request{}
		r.AddFilter("name", "<>", "z")

		list, total, err := database.Find[string](context.Background(), tableStore{IDatabaseStore: s, table: "tags", column: "name"}, r)
		testutil.NoError(t, err)
		testutil.Equal(t, "list", list, []string{"b", "a"})
		testutil.Equal(t, "total", total, int64(2))
	})

	t.Run("should leave the soft deleted records out, unless asked", func(t *testing.T) {
		s := newRecordStore(t)
		owners := addOwners(t, s, "a", "b")
		testutil.NoError(t, s.DB(context.Background()).Delete(&owners[0]).Error)

		list, total, err := database.Find[owner](context.Background(), s, &database.Request{})
		testutil.NoError(t, err)
		testutil.Equal(t, "names", ownerNames(list), []string{"b"})
		testutil.Equal(t, "total", total, int64(1))

		list, total, err = database.Find[owner](context.Background(), s, &database.Request{SoftDeleted: true})
		testutil.NoError(t, err)
		testutil.Equal(t, "names with soft deleted", ownerNames(list), []string{"a", "b"})
		testutil.Equal(t, "total with soft deleted", total, int64(2))
	})

	t.Run("should fail with the error of the database", func(t *testing.T) {
		list, total, err := database.Find[owner](canceled(), newRecordStore(t), &database.Request{})
		testutil.Equal(t, "canceled", errors.Is(err, context.Canceled), true)
		testutil.Equal(t, "list", list, []owner(nil))
		testutil.Equal(t, "total", total, int64(0))
	})

	t.Run("should fail with the error of the page", func(t *testing.T) {
		r := &database.Request{}
		r.AddRelation("Unknown")

		_, _, err := database.Find[owner](context.Background(), newRecordStore(t), r)
		testutil.Equal(t, "failed", err != nil, true)
	})
}

func Test_Get(t *testing.T) {
	t.Run("should answer the first record of the request", func(t *testing.T) {
		s := newRecordStore(t)
		addOwners(t, s, "a", "b", "c")
		r := &database.Request{}
		r.AddFilter("name", "<>", "c").AddSort("name", flam.RequestSortDesc)

		got, err := database.Get[owner](context.Background(), s, r)
		testutil.NoError(t, err)
		testutil.Equal(t, "name", got.Name, "b")
	})

	t.Run("should answer nil for no record", func(t *testing.T) {
		got, err := database.Get[owner](context.Background(), newRecordStore(t), &database.Request{})
		testutil.NoError(t, err)
		testutil.Equal(t, "record", got, (*owner)(nil))
	})

	t.Run("should fail with the error of the database", func(t *testing.T) {
		got, err := database.Get[owner](canceled(), newRecordStore(t), &database.Request{})
		testutil.Equal(t, "canceled", errors.Is(err, context.Canceled), true)
		testutil.Equal(t, "record", got, (*owner)(nil))
	})
}

func Test_Exists(t *testing.T) {
	s := newRecordStore(t)
	owners := addOwners(t, s, "a", "b")
	testutil.NoError(t, s.DB(context.Background()).Delete(&owners[1]).Error)

	t.Run("should tell whether the filters select a record", func(t *testing.T) {
		for _, tc := range []struct {
			name        string
			filters     [][3]any
			softDeleted bool
			want        bool
		}{
			{name: "a record", filters: [][3]any{{"name", "=", "a"}}, want: true},
			{name: "no record", filters: [][3]any{{"name", "=", "z"}}},
			{name: "the record left out", filters: [][3]any{{"name", "=", "a"}, {"id", "<>", owners[0].ID}}},
			{name: "a soft deleted record", filters: [][3]any{{"name", "=", "b"}}},
			{name: "a soft deleted record asked", filters: [][3]any{{"name", "=", "b"}}, softDeleted: true, want: true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				r := &database.Request{SoftDeleted: tc.softDeleted}
				for _, f := range tc.filters {
					r.AddFilter(f[0].(string), f[1].(string), f[2])
				}
				got, err := database.Exists[owner](context.Background(), s, r)
				testutil.NoError(t, err)
				testutil.Equal(t, "exists", got, tc.want)
			})
		}
	})

	t.Run("should fail with the error of the database", func(t *testing.T) {
		got, err := database.Exists[owner](canceled(), s, &database.Request{})
		testutil.Equal(t, "canceled", errors.Is(err, context.Canceled), true)
		testutil.Equal(t, "exists", got, false)
	})
}

func Test_Create(t *testing.T) {
	t.Run("should store the record, setting its id and timestamps", func(t *testing.T) {
		s := newRecordStore(t)
		o := owner{Name: "a"}

		testutil.NoError(t, database.Create(context.Background(), s, &o))
		testutil.Equal(t, "id", o.ID != 0, true)
		testutil.Equal(t, "CreatedAt", o.CreatedAt, storeNow)
		var stored owner
		testutil.NoError(t, s.DB(context.Background()).First(&stored, o.ID).Error)
		testutil.Equal(t, "name", stored.Name, "a")
	})

	t.Run("should store the record without its relations", func(t *testing.T) {
		s := newRecordStore(t)
		o := owner{Name: "a", Pets: []pet{{Name: "rex"}}}

		testutil.NoError(t, database.Create(context.Background(), s, &o))
		var pets int64
		testutil.NoError(t, s.DB(context.Background()).Model(&pet{}).Count(&pets).Error)
		testutil.Equal(t, "pets", pets, int64(0))
	})

	t.Run("should join the transaction of the context", func(t *testing.T) {
		s := newRecordStore(t)
		failure := errors.New("failure")
		err := s.Transaction(context.Background(), func(ctx context.Context) error {
			testutil.NoError(t, database.Create(ctx, s, &owner{Name: "a"}))
			return failure
		})

		testutil.Equal(t, "error", err, failure)
		list, _, err := database.Find[owner](context.Background(), s, &database.Request{})
		testutil.NoError(t, err)
		testutil.Equal(t, "list", list, []owner{})
	})

	t.Run("should keep the transaction of the context going when it fails", func(t *testing.T) {
		s := newRecordStore(t)
		existing := addOwners(t, s, "a")[0]

		testutil.NoError(t, s.Transaction(context.Background(), func(ctx context.Context) error {
			err := database.Create(ctx, s, &owner{Model: gorm.Model{ID: existing.ID}, Name: "b"})
			testutil.Equal(t, "duplicate", err != nil, true)
			return database.Create(ctx, s, &owner{Name: "c"})
		}))

		list, _, err := database.Find[owner](context.Background(), s, &database.Request{})
		testutil.NoError(t, err)
		testutil.Equal(t, "names", ownerNames(list), []string{"a", "c"})
	})
}

func Test_Update(t *testing.T) {
	t.Run("should store the fields, zero values included, and its update time", func(t *testing.T) {
		s := newRecordStore(t)
		o := addOwners(t, s, "a")[0]
		o.Name, o.Size = "b", 0
		o.UpdatedAt = time.Time{}

		testutil.NoError(t, database.Update(context.Background(), s, &o, []string{"Size"}))
		var stored owner
		testutil.NoError(t, s.DB(context.Background()).First(&stored, o.ID).Error)
		testutil.Equal(t, "name", stored.Name, "a")
		testutil.Equal(t, "size", stored.Size, 0)
		testutil.Equal(t, "UpdatedAt", stored.UpdatedAt, storeNow)
	})

	t.Run("should store a soft deleted record, such as to restore it", func(t *testing.T) {
		s := newRecordStore(t)
		o := addOwners(t, s, "a")[0]
		testutil.NoError(t, s.DB(context.Background()).Delete(&o).Error)
		o.DeletedAt = gorm.DeletedAt{}

		testutil.NoError(t, database.Update(context.Background(), s, &o, []string{"DeletedAt"}))
		got, err := database.Get[owner](context.Background(), s, &database.Request{})
		testutil.NoError(t, err)
		testutil.Equal(t, "restored", got != nil && got.ID == o.ID, true)
	})

	t.Run("should store the record without its relations", func(t *testing.T) {
		s := newRecordStore(t)
		o := addOwners(t, s, "a")[0]
		o.Name, o.Pets = "b", []pet{{Name: "rex"}}

		testutil.NoError(t, database.Update(context.Background(), s, &o, []string{"Name"}))
		var pets int64
		testutil.NoError(t, s.DB(context.Background()).Model(&pet{}).Count(&pets).Error)
		testutil.Equal(t, "pets", pets, int64(0))
	})

	t.Run("should store a record of no time field", func(t *testing.T) {
		s := newRecordStore(t)
		tg := tag{Name: "a"}
		testutil.NoError(t, s.DB(context.Background()).Create(&tg).Error)
		tg.Name = "b"

		testutil.NoError(t, database.Update(context.Background(), s, &tg, []string{"Name"}))
		var stored tag
		testutil.NoError(t, s.DB(context.Background()).First(&stored, tg.ID).Error)
		testutil.Equal(t, "name", stored.Name, "b")
	})

	t.Run("should leave a record of nothing to update as it is", func(t *testing.T) {
		s := newRecordStore(t)
		tg := tag{Name: "a"}
		testutil.NoError(t, s.DB(context.Background()).Create(&tg).Error)
		tg.Name = "b"

		testutil.NoError(t, database.Update(context.Background(), s, &tg, nil))
		var stored tag
		testutil.NoError(t, s.DB(context.Background()).First(&stored, tg.ID).Error)
		testutil.Equal(t, "name", stored.Name, "a")
	})

	t.Run("should take a kind gorm cannot parse as of no update time", func(t *testing.T) {
		value := 1

		testutil.NoError(t, database.Update(context.Background(), newRecordStore(t), &value, nil))
		testutil.Equal(t, "value", value, 1)
	})

	t.Run("should fail with ErrNoRecord for a record stored no more", func(t *testing.T) {
		s := newRecordStore(t)
		o := addOwners(t, s, "a")[0]
		testutil.NoError(t, s.DB(context.Background()).Unscoped().Delete(&o).Error)

		err := database.Update(context.Background(), s, &o, []string{"Name"})
		testutil.Equal(t, "ErrNoRecord", errors.Is(err, database.ErrNoRecord), true)
		testutil.Equal(t, "ErrRecordNotFound", errors.Is(err, gorm.ErrRecordNotFound), true)
	})

	t.Run("should fail with no primary key rather than store a record", func(t *testing.T) {
		s := newRecordStore(t)

		err := database.Update(context.Background(), s, &owner{Name: "a"}, []string{"Name"})
		testutil.Equal(t, "ErrMissingWhereClause", errors.Is(err, gorm.ErrMissingWhereClause), true)
		list, _, err := database.Find[owner](context.Background(), s, &database.Request{SoftDeleted: true})
		testutil.NoError(t, err)
		testutil.Equal(t, "list", list, []owner{})
	})

	t.Run("should not change the fields given", func(t *testing.T) {
		s := newRecordStore(t)
		o := addOwners(t, s, "a")[0]
		fields := make([]string, 1, 4)
		fields[0] = "Name"

		testutil.NoError(t, database.Update(context.Background(), s, &o, fields))
		testutil.Equal(t, "fields", fields[:2], []string{"Name", ""})
	})
}

func Test_Remove(t *testing.T) {
	t.Run("should soft delete the record", func(t *testing.T) {
		s := newRecordStore(t)
		o := addOwners(t, s, "a")[0]

		testutil.NoError(t, database.Remove(context.Background(), s, &o, false))
		list, _, _ := database.Find[owner](context.Background(), s, &database.Request{})
		testutil.Equal(t, "list", list, []owner{})
		list, _, _ = database.Find[owner](context.Background(), s, &database.Request{SoftDeleted: true})
		testutil.Equal(t, "soft deleted", ownerNames(list), []string{"a"})
	})

	t.Run("should delete the record for good when permanent", func(t *testing.T) {
		s := newRecordStore(t)
		o := addOwners(t, s, "a")[0]

		testutil.NoError(t, database.Remove(context.Background(), s, &o, true))
		list, _, _ := database.Find[owner](context.Background(), s, &database.Request{SoftDeleted: true})
		testutil.Equal(t, "list", list, []owner{})
	})

	t.Run("should delete a record not soft deleted for good", func(t *testing.T) {
		s := newRecordStore(t)
		tg := tag{Name: "a"}
		testutil.NoError(t, s.DB(context.Background()).Create(&tg).Error)

		testutil.NoError(t, database.Remove(context.Background(), s, &tg, false))
		list, _, _ := database.Find[tag](context.Background(), s, &database.Request{})
		testutil.Equal(t, "list", list, []tag{})
	})

	t.Run("should do nothing for a record stored no more", func(t *testing.T) {
		s := newRecordStore(t)
		o := addOwners(t, s, "a")[0]
		testutil.NoError(t, database.Remove(context.Background(), s, &o, true))

		testutil.NoError(t, database.Remove(context.Background(), s, &o, false))
	})

	t.Run("should fail with no primary key rather than delete every record", func(t *testing.T) {
		s := newRecordStore(t)
		addOwners(t, s, "a")

		err := database.Remove(context.Background(), s, &owner{}, true)
		testutil.Equal(t, "ErrMissingWhereClause", errors.Is(err, gorm.ErrMissingWhereClause), true)
		list, _, _ := database.Find[owner](context.Background(), s, &database.Request{})
		testutil.Equal(t, "names", ownerNames(list), []string{"a"})
	})
}

func Test_RemoveWhere(t *testing.T) {
	t.Run("should delete for good the records of the filters, soft deleted or not", func(t *testing.T) {
		s := newRecordStore(t)
		owners := addOwners(t, s, "a", "b", "c")
		testutil.NoError(t, s.DB(context.Background()).Delete(&owners[0]).Error)
		r := &database.Request{}
		r.Paginate(0, 1).AddFilter("name", "<>", "c").AddSort("name")

		removed, err := database.RemoveWhere[owner](context.Background(), s, r)
		testutil.NoError(t, err)
		testutil.Equal(t, "removed", removed, int64(2))
		list, _, _ := database.Find[owner](context.Background(), s, &database.Request{SoftDeleted: true})
		testutil.Equal(t, "names", ownerNames(list), []string{"c"})
	})

	t.Run("should fail with no filter rather than delete every record", func(t *testing.T) {
		s := newRecordStore(t)
		addOwners(t, s, "a")

		removed, err := database.RemoveWhere[owner](context.Background(), s, &database.Request{})
		testutil.Equal(t, "ErrMissingWhereClause", errors.Is(err, gorm.ErrMissingWhereClause), true)
		testutil.Equal(t, "removed", removed, int64(0))
		list, _, _ := database.Find[owner](context.Background(), s, &database.Request{})
		testutil.Equal(t, "names", ownerNames(list), []string{"a"})
	})

	t.Run("should join the transaction of the context", func(t *testing.T) {
		s := newRecordStore(t)
		addOwners(t, s, "a")
		failure := errors.New("failure")
		err := s.Transaction(context.Background(), func(ctx context.Context) error {
			r := &database.Request{}
			r.AddFilter("name", "=", "a")
			removed, err := database.RemoveWhere[owner](ctx, s, r)
			testutil.NoError(t, err)
			testutil.Equal(t, "removed", removed, int64(1))
			return failure
		})

		testutil.Equal(t, "error", err, failure)
		list, _, _ := database.Find[owner](context.Background(), s, &database.Request{})
		testutil.Equal(t, "names", ownerNames(list), []string{"a"})
	})
}

func Test_ExistsOther(t *testing.T) {
	s := newRecordStore(t)
	owners := addOwners(t, s, "a", "b")
	testutil.NoError(t, s.DB(context.Background()).Delete(&owners[1]).Error)

	t.Run("should tell whether the filters select a record other than the one of the id", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			term string
			id   any
			want bool
		}{
			{name: "a record", term: "a", id: uint(0), want: true},
			{name: "a record of no id", term: "a", id: nil, want: true},
			{name: "the record left out", term: "a", id: owners[0].ID},
			{name: "a record other than the one left out", term: "a", id: owners[1].ID, want: true},
			{name: "a soft deleted record", term: "b", id: uint(0), want: true},
			{name: "no record", term: "z", id: uint(0)},
		} {
			t.Run(tc.name, func(t *testing.T) {
				r := &database.Request{}
				r.AddFilter("name", "=", tc.term)
				want := r.Clone()

				got, err := database.ExistsOther[owner](context.Background(), s, r, tc.id)
				testutil.NoError(t, err)
				testutil.Equal(t, "exists", got, tc.want)
				testutil.Equal(t, "request", r, want)
			})
		}
	})

	t.Run("should fail with no primary key of a single column when given an id", func(t *testing.T) {
		got, err := database.ExistsOther[pair](context.Background(), s, &database.Request{}, 1)
		testutil.Equal(t, "ErrNoPrimaryKey", errors.Is(err, database.ErrNoPrimaryKey), true)
		testutil.Equal(t, "exists", got, false)
	})

	t.Run("should fail with the error of the database", func(t *testing.T) {
		got, err := database.ExistsOther[owner](canceled(), s, &database.Request{}, uint(0))
		testutil.Equal(t, "canceled", errors.Is(err, context.Canceled), true)
		testutil.Equal(t, "exists", got, false)
	})
}

func Test_Recover(t *testing.T) {
	t.Run("should restore the soft deleted record", func(t *testing.T) {
		s := newRecordStore(t)
		o := addOwners(t, s, "a")[0]
		testutil.NoError(t, database.Remove(context.Background(), s, &o, false))
		testutil.NoError(t, s.DB(context.Background()).Unscoped().First(&o, o.ID).Error)

		testutil.NoError(t, database.Recover(context.Background(), s, &o))
		testutil.Equal(t, "deleted at", o.DeletedAt.Valid, false)
		list, _, _ := database.Find[owner](context.Background(), s, &database.Request{})
		testutil.Equal(t, "names", ownerNames(list), []string{"a"})
	})

	t.Run("should leave a record not soft deleted as it is", func(t *testing.T) {
		s := newRecordStore(t)
		o := addOwners(t, s, "a")[0]
		updated := o.UpdatedAt

		testutil.NoError(t, database.Recover(context.Background(), s, &o))
		testutil.Equal(t, "updated at", o.UpdatedAt, updated)
	})

	t.Run("should fail for records not soft deleted", func(t *testing.T) {
		s := newRecordStore(t)
		tg := tag{Name: "a"}
		testutil.NoError(t, s.DB(context.Background()).Create(&tg).Error)

		err := database.Recover(context.Background(), s, &tg)
		testutil.Equal(t, "ErrNotSoftDeleted", errors.Is(err, database.ErrNotSoftDeleted), true)
	})

	t.Run("should fail for records of a kind of no schema", func(t *testing.T) {
		value := 1
		err := database.Recover(context.Background(), newRecordStore(t), &value)
		testutil.Equal(t, "ErrNotSoftDeleted", errors.Is(err, database.ErrNotSoftDeleted), true)
	})

	t.Run("should fail with no record for a record stored no more", func(t *testing.T) {
		s := newRecordStore(t)
		o := addOwners(t, s, "a")[0]
		testutil.NoError(t, database.Remove(context.Background(), s, &o, false))
		testutil.NoError(t, s.DB(context.Background()).Unscoped().First(&o, o.ID).Error)
		testutil.NoError(t, database.Remove(context.Background(), s, &o, true))

		err := database.Recover(context.Background(), s, &o)
		testutil.Equal(t, "ErrNoRecord", errors.Is(err, database.ErrNoRecord), true)
	})
}
