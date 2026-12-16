package database

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/plugin/dbresolver"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/ratelimit/stores/internal/base"
)

// backend holds the buckets of a database store in the [Table] table of
// its connection, one row per key.
type backend struct {
	conn    flam.IDatabaseConnection
	cleanup time.Duration

	mu          sync.Mutex // guards nextCleanup
	nextCleanup time.Time
}

// Take takes a token at now from the bucket of the key, in microseconds,
// under the id of the key returned by backendID. It pushes the time the row of the key holds by
// an update conditioned on a token being left, so that the database
// takes it atomically, and, when no row is updated, reads the row to
// report the wait, or inserts it, ignoring a conflicting row, when
// missing, trying again when the row changed in between, up to
// backendMaxAttempts times. The rows of the buckets full again are deleted
// beforehand, once per cleanup interval.
func (b *backend) Take(
	ctx context.Context,
	key string,
	now time.Time,
	bucket base.Bucket,
) (bool, time.Duration, error) {
	db := b.conn.Clauses(dbresolver.Write).WithContext(ctx)
	b.deleteFull(db, now)

	key = backendID(key)
	at := now.UnixMicro()
	interval := bucket.Interval.Microseconds()
	tolerance := bucket.Tolerance.Microseconds()
	for range backendMaxAttempts {
		res := db.Model(&Row{}).
			Where("id = ? AND "+backendFullAt+" <= ?", key, at, at, at+tolerance).
			Update("full_at", gorm.Expr(backendFullAt+" + ?", at, at, interval))
		if res.Error != nil {
			return false, 0, res.Error
		}
		if res.RowsAffected == 1 {
			return true, 0, nil
		}

		var rows []Row
		if err := db.Where("id = ?", key).Limit(1).Find(&rows).Error; err != nil {
			return false, 0, err
		}
		if len(rows) == 1 {
			if wait := max(rows[0].FullAt, at) - at - tolerance; wait > 0 {
				return false, time.Duration(wait) * time.Microsecond, nil
			}
			continue
		}

		res = db.Clauses(clause.OnConflict{DoNothing: true}).Create(&Row{ID: key, FullAt: at + interval})
		if res.Error != nil {
			return false, 0, res.Error
		}
		if res.RowsAffected == 1 {
			return true, 0, nil
		}
	}
	return false, 0, errContention
}

// deleteFull deletes the rows of the buckets full again at now, when the
// cleanup interval elapsed since the last time. A failing delete is tried
// again at the next interval, the rows left being harmless, as they hold
// full buckets.
func (b *backend) deleteFull(
	db *gorm.DB,
	now time.Time,
) {
	b.mu.Lock()
	if now.Before(b.nextCleanup) {
		b.mu.Unlock()
		return
	}
	b.nextCleanup = now.Add(b.cleanup)
	b.mu.Unlock()

	_ = db.Where("full_at <= ?", now.UnixMicro()).Delete(&Row{}).Error
}

// backendID returns the id of the row of the key: the key itself, or,
// when longer than the id column holds or starting as a hashed id does,
// backendHashPrefix followed by the hex SHA-256 hash of the key, so that
// two keys never share a row.
func backendID(
	key string,
) string {
	if len(key) <= backendMaxIDLength && !strings.HasPrefix(key, backendHashPrefix) {
		return key
	}
	sum := sha256.Sum256([]byte(key))
	return backendHashPrefix + hex.EncodeToString(sum[:])
}

// backendFullAt is the SQL expression of the time the bucket of a row is
// full again, or of now when before, taking now twice, as the portable
// form of the greatest of the two.
const backendFullAt = "CASE WHEN full_at > ? THEN full_at ELSE ? END"
