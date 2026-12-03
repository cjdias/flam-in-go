package database

import (
	"path/filepath"
	"testing"

	gormmysql "gorm.io/driver/mysql"
	gormsqlite "gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/utils/tests"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/database"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

type user struct {
	gorm.Model
	Name string
}

func dryRun(t *testing.T) *gorm.DB {
	t.Helper()

	db, e := gorm.Open(tests.DummyDialector{}, &gorm.Config{DryRun: true})
	testutil.NoError(t, e)

	return db
}

func sqlOf(t *testing.T, scope func(*gorm.DB) *gorm.DB) string {
	t.Helper()

	sql, _ := query(t, scope)

	return sql
}

func query(t *testing.T, scope func(*gorm.DB) *gorm.DB) (string, []any) {
	t.Helper()

	stmt := dryRun(t).Model(&user{}).Scopes(scope).Find(&[]user{}).Statement

	return stmt.SQL.String(), stmt.Vars
}

func intPtr(v int) *int {
	return &v
}

func Test_Request_Add(t *testing.T) {
	t.Run("should add filters in order, a field taking several", func(t *testing.T) {
		r := &database.Request{}
		got := r.AddFilter("age", ">", 1).AddFilter("age", "<", 9).AddFilter("name", "=", "x")

		testutil.Equal(t, "chained", got, flam.IRequest(r))
		testutil.Equal(t, "Filters", r.Filters, []database.RequestFilter{
			{Field: "age", Operator: ">", Value: 1},
			{Field: "age", Operator: "<", Value: 9},
			{Field: "name", Operator: "=", Value: "x"},
		})
	})

	t.Run("should fold the text filters of like operators", func(t *testing.T) {
		r := &database.Request{}
		r.AddTextFilter("name", "JoHn").AddTextFilter("code", "AbC", "=").AddTextFilter("mail", "X@Y", " NOT ILIKE ")

		testutil.Equal(t, "Filters", r.Filters, []database.RequestFilter{
			{Field: "lower(name)", Operator: "like", Value: "john"},
			{Field: "code", Operator: "=", Value: "AbC"},
			{Field: "lower(mail)", Operator: " NOT ILIKE ", Value: "x@y"},
		})
	})

	t.Run("should keep the sort order, the last direction winning", func(t *testing.T) {
		r := &database.Request{}
		r.AddSort("kind").AddSort("name", flam.RequestSortDesc).AddSort("kind", flam.RequestSortDesc).AddSort("age", "bogus")

		testutil.Equal(t, "Sorters", r.Sorters, []database.RequestSort{
			{Field: "kind", Dir: flam.RequestSortDesc},
			{Field: "name", Dir: flam.RequestSortDesc},
			{Field: "age", Dir: flam.RequestSortAsc},
		})
	})

	t.Run("should mark the text sorts, the last kind winning", func(t *testing.T) {
		r := &database.Request{}
		got := r.AddTextSort("name").AddSort("kind").AddTextSort("kind", flam.RequestSortDesc).
			AddTextSort("code").AddSort("code", flam.RequestSortDesc)

		testutil.Equal(t, "chained", got, flam.IRequest(r))
		testutil.Equal(t, "Sorters", r.Sorters, []database.RequestSort{
			{Field: "name", Dir: flam.RequestSortAsc, Text: true},
			{Field: "kind", Dir: flam.RequestSortDesc, Text: true},
			{Field: "code", Dir: flam.RequestSortDesc},
		})
	})

	t.Run("should add relations keyed by name", func(t *testing.T) {
		r := &database.Request{}
		r.AddRelation("Orders").AddRelation("Tags", "active = ?")

		testutil.Equal(t, "Relations", r.Relations, map[string]database.RequestRelation{
			"Orders": {Relation: "Orders"},
			"Tags":   {Relation: "Tags", Condition: "active = ?"},
		})
	})

	t.Run("should not write into the caller's option slices", func(t *testing.T) {
		ops := make([]string, 0, 1)
		dirs := make([]flam.RequestSortDirection, 0, 1)
		conds := make([]string, 0, 1)

		r := &database.Request{}
		r.AddTextFilter("name", "x", ops...).AddSort("name", dirs...).AddRelation("Tags", conds...)

		testutil.Equal(t, "ops", ops[:1], []string{""})
		testutil.Equal(t, "dirs", dirs[:1], []flam.RequestSortDirection{""})
		testutil.Equal(t, "conds", conds[:1], []string{""})
	})
}

func Test_Request_MySQL(t *testing.T) {
	t.Run("should leave the escape clause out on mysql", func(t *testing.T) {
		db, err := gorm.Open(gormmysql.New(gormmysql.Config{
			DSN: "root@tcp(127.0.0.1:1)/flam", SkipInitializeWithVersion: true,
		}), &gorm.Config{DryRun: true, DisableAutomaticPing: true})
		testutil.NoError(t, err)

		r := (&database.Request{}).AddTextFilter("mail", "a")
		stmt := db.Model(&user{}).Scopes(r.FilterScope).Find(&[]user{}).Statement
		testutil.Equal(t, "FilterScope", stmt.SQL.String(),
			"SELECT * FROM `users` WHERE lower(mail) like ? AND `users`.`deleted_at` IS NULL")
	})
}

func Test_Request_Scope(t *testing.T) {
	t.Run("should apply nothing for an empty request", func(t *testing.T) {
		r := &database.Request{}

		testutil.Equal(t, "Scope", sqlOf(t, r.Scope),
			"SELECT * FROM `users` WHERE `users`.`deleted_at` IS NULL")
	})

	t.Run("should apply the whole request, in a stable order", func(t *testing.T) {
		r := &database.Request{Offset: intPtr(20), Limit: intPtr(10)}
		r.AddFilter("name", "=", "x").AddFilter("age", ">", 1).AddTextFilter("mail", "a").
			AddSort("name", flam.RequestSortDesc).AddSort("age")

		want := "SELECT * FROM `users` WHERE name = ? AND age > ? AND lower(mail) like ? escape '\\'" +
			" AND `users`.`deleted_at` IS NULL ORDER BY name desc,age asc LIMIT ? OFFSET ?"
		for range 5 {
			sql, vars := query(t, r.Scope)
			testutil.Equal(t, "Scope", sql, want)
			testutil.Equal(t, "Vars", vars, []any{"x", 1, "a", 10, 20})
		}
	})

	t.Run("should apply every filter of a field", func(t *testing.T) {
		r := &database.Request{}
		r.AddFilter("age", ">=", 18).AddFilter("age", "<", 65)

		sql, vars := query(t, r.Scope)
		testutil.Equal(t, "Scope", sql, "SELECT * FROM `users` WHERE age >= ? AND age < ? AND `users`.`deleted_at` IS NULL")
		testutil.Equal(t, "Vars", vars, []any{18, 65})
	})

	t.Run("should collate the text sorts by the collation of the dialect", func(t *testing.T) {
		r := &database.Request{Collations: map[string]string{"dummy": `"pt-PT-x-icu"`, "sqlite": "NOCASE"}}
		r.AddTextSort("name", flam.RequestSortDesc).AddSort("age").AddTextSort("lower(mail)")

		testutil.Equal(t, "Scope", sqlOf(t, r.Scope), "SELECT * FROM `users` WHERE `users`.`deleted_at` IS NULL"+
			` ORDER BY name COLLATE "pt-PT-x-icu" desc,age asc,lower(mail) COLLATE "pt-PT-x-icu" asc`)
	})

	t.Run("should sort the text sorts as they are with no collation of the dialect", func(t *testing.T) {
		for _, tc := range []struct {
			name       string
			collations map[string]string
		}{
			{name: "no collation", collations: nil},
			{name: "collations of other dialects", collations: map[string]string{"postgres": `"pt-PT-x-icu"`}},
			{name: "an empty collation", collations: map[string]string{"dummy": ""}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				r := &database.Request{Collations: tc.collations}
				r.AddTextSort("name").AddSort("age", flam.RequestSortDesc)

				testutil.Equal(t, "Scope", sqlOf(t, r.Scope),
					"SELECT * FROM `users` WHERE `users`.`deleted_at` IS NULL ORDER BY name asc,age desc")
			})
		}
	})

	t.Run("should take a session of no dialector as of the dialect of no name", func(t *testing.T) {
		db, err := gorm.Open(nil, &gorm.Config{})
		testutil.NoError(t, err)
		r := &database.Request{Collations: map[string]string{"": "NOCASE", "dummy": `"pt-PT-x-icu"`}}
		r.AddTextFilter("mail", "a").AddTextSort("name")

		stmt := r.Scope(db).Statement
		testutil.Equal(t, "WHERE", stmt.Clauses["WHERE"].Expression, clause.Expression(clause.Where{Exprs: []clause.Expression{
			clause.Expr{SQL: `lower(mail) like ? escape '\'`, Vars: []any{"a"}},
		}}))
		testutil.Equal(t, "ORDER BY", stmt.Clauses["ORDER BY"].Expression, clause.Expression(clause.OrderBy{Columns: []clause.OrderByColumn{
			{Column: clause.Column{Name: "name COLLATE NOCASE asc", Raw: true}},
		}}))
	})

	t.Run("should leave the collations out of FilterScope", func(t *testing.T) {
		r := &database.Request{Collations: map[string]string{"dummy": "NOCASE"}}
		r.AddFilter("age", ">", 1).AddTextSort("name")

		testutil.Equal(t, "FilterScope", sqlOf(t, r.FilterScope),
			"SELECT * FROM `users` WHERE age > ? AND `users`.`deleted_at` IS NULL")
	})

	t.Run("should bound the offset and the limit", func(t *testing.T) {
		r := &database.Request{Offset: intPtr(-5), Limit: intPtr(0)}

		sql, vars := query(t, r.Scope)
		testutil.Equal(t, "Scope", sql, "SELECT * FROM `users` WHERE `users`.`deleted_at` IS NULL LIMIT ?")
		testutil.Equal(t, "Vars", vars, []any{1})
	})

	t.Run("should include the soft-deleted rows when asked", func(t *testing.T) {
		r := &database.Request{SoftDeleted: true}
		r.AddFilter("age", ">", 1)

		testutil.Equal(t, "Scope", sqlOf(t, r.Scope), "SELECT * FROM `users` WHERE age > ?")
		testutil.Equal(t, "FilterScope", sqlOf(t, r.FilterScope), "SELECT * FROM `users` WHERE age > ?")
	})

	t.Run("should apply only the filters with FilterScope", func(t *testing.T) {
		r := &database.Request{Offset: intPtr(2), Limit: intPtr(3)}
		r.AddFilter("age", ">", 1).AddSort("name").AddRelation("Orders")

		testutil.Equal(t, "FilterScope", sqlOf(t, r.FilterScope),
			"SELECT * FROM `users` WHERE age > ? AND `users`.`deleted_at` IS NULL")
	})

	t.Run("should preload the relations, with their condition", func(t *testing.T) {
		r := &database.Request{}
		r.AddRelation("Tags", "active = ?").AddRelation("Orders")

		preloads := r.Scope(dryRun(t)).Statement.Preloads
		testutil.Equal(t, "Preloads", preloads, map[string][]any{
			"Orders": nil,
			"Tags":   {"active = ?"},
		})
	})
}

func Test_Request_Paginate(t *testing.T) {
	t.Run("should set the offset and the limit", func(t *testing.T) {
		r := &database.Request{}
		testutil.Equal(t, "Paginate()", r.Paginate(40, 20), r)
		testutil.Equal(t, "Offset", r.Offset, intPtr(40))
		testutil.Equal(t, "Limit", r.Limit, intPtr(20))

		sql, vars := query(t, r.Scope)
		testutil.Equal(t, "Scope", sql, "SELECT * FROM `users` WHERE `users`.`deleted_at` IS NULL LIMIT ? OFFSET ?")
		testutil.Equal(t, "Vars", vars, []any{20, 40})
	})

	t.Run("should replace a previous page", func(t *testing.T) {
		r := (&database.Request{}).Paginate(1, 2).Paginate(-1, 0)
		sql, vars := query(t, r.Scope)
		testutil.Equal(t, "Scope", sql, "SELECT * FROM `users` WHERE `users`.`deleted_at` IS NULL LIMIT ?")
		testutil.Equal(t, "Vars", vars, []any{1})
	})
}

func Test_Request_Page(t *testing.T) {
	t.Run("should set the offset and the limit", func(t *testing.T) {
		r := &database.Request{}
		testutil.Equal(t, "Page()", r.Page(40, 20), r)
		testutil.Equal(t, "Offset", r.Offset, intPtr(40))
		testutil.Equal(t, "Limit", r.Limit, intPtr(20))
	})

	t.Run("should bound the page by the most records Find answers", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			start int
			count int
			want  [2]int
		}{
			{name: "no count", start: 0, count: 0, want: [2]int{0, database.FindMaxLimit}},
			{name: "a negative count", start: 3, count: -1, want: [2]int{3, database.FindMaxLimit}},
			{name: "a count above the most", start: 0, count: database.FindMaxLimit + 1, want: [2]int{0, database.FindMaxLimit}},
			{name: "the most", start: 0, count: database.FindMaxLimit, want: [2]int{0, database.FindMaxLimit}},
			{name: "a negative start", start: -5, count: 10, want: [2]int{0, 10}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				r := (&database.Request{}).Page(tc.start, tc.count)
				testutil.Equal(t, "Offset", r.Offset, intPtr(tc.want[0]))
				testutil.Equal(t, "Limit", r.Limit, intPtr(tc.want[1]))
			})
		}
	})
}

func Test_Request_Clone(t *testing.T) {
	t.Run("should copy the whole request", func(t *testing.T) {
		r := &database.Request{Offset: intPtr(4), Limit: intPtr(2), SoftDeleted: true, Collations: map[string]string{"sqlite": "NOCASE"}}
		r.AddFilter("age", ">", 1).AddTextSort("name").AddRelation("Tags", "active = ?")

		clone := r.Clone()
		testutil.Equal(t, "Clone()", clone, r)
		testutil.Equal(t, "not the request", clone == r, false)
	})

	t.Run("should share nothing with the request", func(t *testing.T) {
		r := &database.Request{Offset: intPtr(4), Limit: intPtr(2), Collations: map[string]string{"sqlite": "NOCASE"}}
		r.AddFilter("age", ">", 1).AddSort("name").AddRelation("Tags")
		want := r.Clone()

		clone := r.Clone()
		clone.AddFilter("age", "<", 9).AddSort("name", flam.RequestSortDesc).AddSort("id").AddRelation("Orders")
		clone.Collations["postgres"] = `"pt-PT-x-icu"`
		*clone.Offset, *clone.Limit = 40, 20
		clone.Filters[0].Value = 2

		testutil.Equal(t, "request", r, want)
	})

	t.Run("should not share the backing arrays of its slices", func(t *testing.T) {
		r := &database.Request{Filters: make([]database.RequestFilter, 0, 4), Sorters: make([]database.RequestSort, 0, 4)}
		r.AddFilter("age", ">", 1).AddSort("name")

		a, b := r.Clone(), r.Clone()
		a.AddFilter("name", "=", "a").AddSort("a")
		b.AddFilter("name", "=", "b").AddSort("b")

		testutil.Equal(t, "a filter", a.Filters[1].Value, any("a"))
		testutil.Equal(t, "a sort", a.Sorters[1].Field, "a")
	})

	t.Run("should clone an empty request", func(t *testing.T) {
		testutil.Equal(t, "Clone()", (&database.Request{}).Clone(), &database.Request{})
	})
}

func Test_Request_Query(t *testing.T) {
	db, err := gorm.Open(gormsqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{Logger: logger.Discard})
	testutil.NoError(t, err)
	testutil.NoError(t, db.AutoMigrate(&user{}))
	for _, name := range []string{"bob", "Carol", "alice", "Dave", "eve"} {
		testutil.NoError(t, db.Create(&user{Name: name}).Error)
	}
	names := func(r *database.Request) []string {
		t.Helper()
		var users []user
		testutil.NoError(t, db.Scopes(r.Scope).Find(&users).Error)
		got := make([]string, len(users))
		for i, u := range users {
			got[i] = u.Name
		}
		return got
	}

	t.Run("should select the rows meeting every filter of a field", func(t *testing.T) {
		r := &database.Request{}
		r.AddFilter("id", ">=", 2).AddFilter("id", "<", 5).AddSort("id")

		testutil.Equal(t, "names", names(r), []string{"Carol", "alice", "Dave"})
	})

	t.Run("should sort the text by the collation of the dialect", func(t *testing.T) {
		r := &database.Request{Collations: map[string]string{"sqlite": "NOCASE"}}
		r.AddTextSort("name")

		testutil.Equal(t, "names", names(r), []string{"alice", "bob", "Carol", "Dave", "eve"})
	})

	t.Run("should sort the text by its bytes with no collation of the dialect", func(t *testing.T) {
		r := &database.Request{Collations: map[string]string{"postgres": `"pt-PT-x-icu"`}}
		r.AddTextSort("name")

		testutil.Equal(t, "names", names(r), []string{"Carol", "Dave", "alice", "bob", "eve"})
	})
}
