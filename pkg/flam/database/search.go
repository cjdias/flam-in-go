package database

import (
	"strings"
)

// SearchTerm returns the pattern of the SQL LIKE filters matching the
// values holding the term, such as "%50\%%" for "50%": the term is
// wrapped in '%' wildcards, its '\', '%' and '_' characters escaped with
// '\', the escape character of the like filters of a [Request], so that
// they match themselves only. An empty term gives "%%", matching every
// value: leave the filter out for it instead.
//
//	request.AddTextFilter("name", database.SearchTerm(search))
func SearchTerm(
	term string,
) string {
	return "%" + searchTermEscaper.Replace(term) + "%"
}

// searchTermEscaper escapes the characters of a like pattern in a single
// pass, so that the escapes it adds are never escaped again.
var searchTermEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
