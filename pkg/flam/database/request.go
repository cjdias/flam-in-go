package database

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"gorm.io/gorm"

	"github.com/cjdias/flam-in-go/pkg/flam"
)

// Request aggregates filters, sorters and relations for a data query. A
// *Request is a [flam.IRequest]. Its methods change the request they are
// called on: [Request.Clone] copies a request to build another from it.
//
// Sorters is a slice rather than a map because their order is what they mean:
// "by kind, then by name" is a different query from "by name, then by kind", and
// a map cannot say which was asked for. Filters is a slice so that a field
// takes several filters, such as the two bounds of a range. Relations carry no
// such need, so they stay keyed by relation.
type Request struct {
	// Filters are the filters rows must all meet, in the order they were added,
	// a field taking as many as given.
	Filters []RequestFilter
	// Sorters are the sorts applied, in the order they were added.
	Sorters []RequestSort
	// Collations are the collations the text sorters sort by, keyed by the name
	// of the gorm dialector, such as "postgres" or "sqlite", and written into
	// the query as given, such as `"pt-PT-x-icu"` or "NOCASE", so they must
	// never come from user input. The text sorters of a dialect of none sort as
	// the other sorters do.
	Collations map[string]string
	// Relations are the associations to preload, keyed by relation name.
	Relations map[string]RequestRelation
	// Offset is the number of rows to skip. Nil skips none, and a negative value
	// is treated as 0.
	Offset *int
	// Limit is the most rows answered. Nil answers every row, and a value below 1
	// is treated as 1.
	Limit *int
	// SoftDeleted includes soft-deleted rows when true. They are left out by
	// default.
	SoftDeleted bool
}

var _ flam.IRequest = (*Request)(nil)

// RequestFilter defines a single field filter applied to a request.
type RequestFilter struct {
	// Field is the column, or SQL expression such as "lower(name)", to filter on.
	// It is written into the query as given, so it must never come from user input.
	Field string
	// Operator is the SQL comparison, such as "=", "in" or "like". It is written
	// into the query as given; like operators escape with '\', through an
	// escape '\' clause but on MySQL, whose default it is.
	Operator string
	// Value is the operand. It is the only part bound as a query parameter.
	Value any
}

// RequestSort defines a single field sort applied to a request.
type RequestSort struct {
	// Field is the column to sort by. It is written into the query as given, so it
	// must never come from user input.
	Field string
	// Dir is the direction rows are sorted in.
	Dir flam.RequestSortDirection
	// Text tells the sort is of text, sorted by the collation of the dialect,
	// if [Request] Collations holds one.
	Text bool
}

// RequestRelation defines a related resource to include in a request.
type RequestRelation struct {
	// Relation is the name of the association to preload.
	Relation string
	// Condition is an optional SQL condition the preloaded rows must meet, such as
	// "state = 'active'". Empty preloads every related row.
	Condition string
}

// AddFilter adds a field filter to the request and returns the request. A
// field filtered already takes the filter along with the others, so that
// rows meet them all, such as "age >= 18" and "age < 65".
func (r *Request) AddFilter(
	field string,
	operator string,
	value any,
) flam.IRequest {
	r.Filters = append(r.Filters, RequestFilter{
		Field:    field,
		Operator: operator,
		Value:    value,
	})

	return r
}

// AddTextFilter adds a text filter to the request and returns the request.
func (r *Request) AddTextFilter(
	field string,
	value string,
	op ...string,
) flam.IRequest {
	operator := requestOption(op, "like")

	if !r.folds(operator) {
		return r.AddFilter(field, operator, value)
	}

	return r.AddFilter("lower("+field+")", operator, strings.ToLower(value))
}

// AddSort adds a field sorter to the request and returns the request.
//
// Sorters are applied in the order they are added, so the first one added is the
// one rows are ordered by first. A field added twice keeps the place it was first
// given and takes the direction it was last given, which is what it did when these
// were keyed by field. It is a sort of text no more, if added by
// AddTextSort before.
func (r *Request) AddSort(
	field string,
	direction ...flam.RequestSortDirection,
) flam.IRequest {
	r.addSort(field, false, direction)

	return r
}

// AddTextSort adds a text field sorter to the request and returns the
// request: as AddSort, but sorting by the collation [Request] Collations
// holds for the dialect of the query, such as one of the language of the
// users, ignoring case and accents.
func (r *Request) AddTextSort(
	field string,
	direction ...flam.RequestSortDirection,
) flam.IRequest {
	r.addSort(field, true, direction)

	return r
}

// AddRelation adds a related resource to the request and returns the request.
func (r *Request) AddRelation(
	relation string,
	condition ...string,
) flam.IRequest {
	if r.Relations == nil {
		r.Relations = make(map[string]RequestRelation)
	}

	r.Relations[relation] = RequestRelation{
		Relation:  relation,
		Condition: requestOption(condition, ""),
	}

	return r
}

// Scope returns tx narrowed by the whole request: its filters, then its
// sorters, in the order they were added, its relations, its offset, its
// limit and its soft-deleted rows. The relations are applied in the order
// of their keys, so that the same request always gives the same query.
func (r *Request) Scope(
	tx *gorm.DB,
) *gorm.DB {
	tx = r.FilterScope(tx)

	collation := r.Collations[dialectName(tx)]
	for _, sorter := range r.Sorters {
		field := sorter.Field
		if sorter.Text && collation != "" {
			field += " COLLATE " + collation
		}
		tx = tx.Order(field + " " + string(sorter.Dir))
	}

	for _, key := range slices.Sorted(maps.Keys(r.Relations)) {
		relation := r.Relations[key]
		if relation.Condition == "" {
			tx = tx.Preload(relation.Relation)
		} else {
			tx = tx.Preload(relation.Relation, relation.Condition)
		}
	}

	if r.Offset != nil {
		tx = tx.Offset(max(*r.Offset, 0))
	}

	if r.Limit != nil {
		tx = tx.Limit(max(*r.Limit, 1))
	}

	return tx
}

// FilterScope returns tx narrowed by the filters of the request, in the
// order they were added, and its soft-deleted rows, only, as for counting
// the rows of a page.
func (r *Request) FilterScope(
	tx *gorm.DB,
) *gorm.DB {
	for _, filter := range r.Filters {
		tx = tx.Where(r.predicate(tx, filter), filter.Value)
	}

	if r.SoftDeleted {
		tx = tx.Unscoped()
	}

	return tx
}

// Paginate sets the offset and the limit of the request to the start and
// the count of a page, such as the one of
// [github.com/cjdias/flam-in-go/pkg/flam/rest.Page], and returns the
// request. As for Offset and Limit, a negative start skips no row, and a
// count below 1 answers one row.
func (r *Request) Paginate(
	start int,
	count int,
) *Request {
	r.Offset = &start
	r.Limit = &count

	return r
}

// Page sets the offset and the limit of the request to the start and the
// count of a page of [Find], and returns the request. Unlike Paginate, a
// count below 1, as of a request asking for no size, or above
// [FindMaxLimit], is a page of [FindMaxLimit] records, the most Find
// answers, and a negative start is 0.
func (r *Request) Page(
	start int,
	count int,
) *Request {
	if count < 1 || count > FindMaxLimit {
		count = FindMaxLimit
	}

	return r.Paginate(max(start, 0), count)
}

// Clone returns a copy of the request sharing nothing with it, so that
// requests built from the same one never change each other. The values of
// the filters are copied as they are.
func (r *Request) Clone() *Request {
	clone := *r
	clone.Filters = slices.Clone(r.Filters)
	clone.Sorters = slices.Clone(r.Sorters)
	clone.Collations = maps.Clone(r.Collations)
	clone.Relations = maps.Clone(r.Relations)
	if r.Offset != nil {
		offset := *r.Offset
		clone.Offset = &offset
	}
	if r.Limit != nil {
		limit := *r.Limit
		clone.Limit = &limit
	}

	return &clone
}

// predicate returns the SQL condition of the filter, its value bound as a
// parameter, a like operator escaping with '\'. MySQL escapes with '\'
// by default, and reads the '\' literal as an unterminated string, so the
// escape clause is left out for it.
func (r *Request) predicate(
	tx *gorm.DB,
	filter RequestFilter,
) string {
	predicate := fmt.Sprintf("%s %s ?", filter.Field, filter.Operator)
	if r.folds(filter.Operator) && dialectName(tx) != "mysql" {
		predicate += ` escape '\'`
	}

	return predicate
}

// addSort adds the sorter of the field, of text or not, in the direction,
// ascending unless descending, or changes the one of the field, keeping its
// place.
func (r *Request) addSort(
	field string,
	text bool,
	direction []flam.RequestSortDirection,
) {
	dir := requestOption(direction, flam.RequestSortAsc)
	if dir != flam.RequestSortDesc {
		dir = flam.RequestSortAsc
	}

	for index, sorter := range r.Sorters {
		if sorter.Field == field {
			r.Sorters[index].Dir = dir
			r.Sorters[index].Text = text

			return
		}
	}

	r.Sorters = append(r.Sorters, RequestSort{
		Field: field,
		Dir:   dir,
		Text:  text,
	})
}

// folds reports whether the operator is a like operator, whose text filters
// ignore case.
func (r *Request) folds(
	operator string,
) bool {
	switch strings.ToLower(strings.TrimSpace(operator)) {
	case "like", "not like", "ilike", "not ilike":
		return true
	default:
		return false
	}
}

// dialectName returns the name of the gorm dialector of tx, empty when it
// has none.
func dialectName(
	tx *gorm.DB,
) string {
	if tx.Dialector == nil {
		return ""
	}

	return tx.Dialector.Name()
}

// requestOption returns the first of the optional values, or def when none
// is given, without appending to the caller's slice.
func requestOption[T any](
	values []T,
	def T,
) T {
	if len(values) == 0 {
		return def
	}

	return values[0]
}
