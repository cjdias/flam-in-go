package database

import (
	"path/filepath"
	"testing"

	gormsqlite "gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/cjdias/flam-in-go/pkg/flam/database"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

func Test_SearchTerm(t *testing.T) {
	t.Run("should wrap the term in wildcards, escaping its like characters", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			term string
			want string
		}{
			{name: "empty term", term: "", want: `%%`},
			{name: "plain term", term: "john", want: `%john%`},
			{name: "percent", term: "50%", want: `%50\%%`},
			{name: "underscore", term: "a_b", want: `%a\_b%`},
			{name: "backslash", term: `c:\dir`, want: `%c:\\dir%`},
			{name: "every like character", term: `\%_`, want: `%\\\%\_%`},
			{name: "already escaped", term: `already\%`, want: `%already\\\%%`},
		} {
			t.Run(tc.name, func(t *testing.T) {
				testutil.Equal(t, "SearchTerm("+tc.term+")", database.SearchTerm(tc.term), tc.want)
			})
		}
	})
}

func Test_SearchTerm_Query(t *testing.T) {
	db, err := gorm.Open(gormsqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{Logger: logger.Discard})
	testutil.NoError(t, err)
	testutil.NoError(t, db.AutoMigrate(&user{}))
	for _, name := range []string{"50% off", "500 off", "a_b", "axb", `c:\dir`, "c:dir", "John"} {
		testutil.NoError(t, db.Create(&user{Name: name}).Error)
	}

	t.Run("should match the term literally, ignoring case", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			term string
			want []string
		}{
			{name: "percent", term: "50%", want: []string{"50% off"}},
			{name: "underscore", term: "_", want: []string{"a_b"}},
			{name: "backslash", term: `\`, want: []string{`c:\dir`}},
			{name: "other case", term: "JOHN", want: []string{"John"}},
			{name: "empty term", term: "", want: []string{"50% off", "500 off", "a_b", "axb", `c:\dir`, "c:dir", "John"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				r := &database.Request{}
				r.AddTextFilter("name", database.SearchTerm(tc.term)).AddSort("id")
				var users []user
				testutil.NoError(t, db.Scopes(r.Scope).Find(&users).Error)
				names := make([]string, len(users))
				for i, u := range users {
					names[i] = u.Name
				}
				testutil.Equal(t, "names", names, tc.want)
			})
		}
	})
}
