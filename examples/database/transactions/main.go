// Command transactions shows the units of work of the database feature:
// a store transaction travelling in the context, so that the services it
// calls join it without being given a transaction; the savepoints of the
// nested transactions; the rollback of a failing unit of work; the
// detached work escaping it; the snapshots; and the plain gorm
// transactions of a connection.
//
// Run it from the root of the repository:
//
//	go run ./examples/database/transactions
//
// It needs no external service: the database is a SQLite file in a
// temporary directory, removed when the program ends.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"gorm.io/gorm"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/database"
	"github.com/cjdias/flam-in-go/pkg/flam/database/configs/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/database/dialects/sqlite"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
)

// account is a bank account, moved money between by the transfers.
type account struct {
	flam.Record
	Owner   string `gorm:"uniqueIndex"`
	Balance int
}

// journal is an entry of the audit journal of the transfers.
type journal struct {
	flam.Record
	Text string
}

// errInsufficientFunds fails a transfer debiting more than the balance.
var errInsufficientFunds = errors.New("insufficient funds")

// accounts is a repository: it runs its statements with store.DB(ctx),
// never opening a transaction itself, so that its statements run in the
// transaction the context carries, if any, and on their own otherwise.
// The repository does not know, and need not know, whether it runs in a
// unit of work.
type accounts struct {
	store flam.IDatabaseStore
}

// move adds the amount to the balance of the owner, failing when the
// balance would go below zero.
func (r accounts) move(
	ctx context.Context,
	owner string,
	amount int,
) error {
	var acc account
	if err := r.store.DB(ctx).First(&acc, "owner = ?", owner).Error; err != nil {
		return err
	}
	if acc.Balance+amount < 0 {
		return fmt.Errorf("%s: %w", owner, errInsufficientFunds)
	}
	return r.store.DB(ctx).Model(&acc).Update("balance", acc.Balance+amount).Error
}

// balances returns the balances of the accounts, by owner.
func (r accounts) balances(
	ctx context.Context,
) (map[string]int, error) {
	var all []account
	if err := r.store.DB(ctx).Find(&all).Error; err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, a := range all {
		out[a.Owner] = a.Balance
	}
	return out, nil
}

// journals is the repository of the audit journal.
type journals struct {
	store flam.IDatabaseStore
}

// write adds an entry to the journal.
func (r journals) write(
	ctx context.Context,
	text string,
) error {
	return r.store.DB(ctx).Create(&journal{Text: text}).Error
}

// texts returns the texts of the entries of the journal, in order.
func (r journals) texts(
	ctx context.Context,
) ([]string, error) {
	var texts []string
	err := r.store.DB(ctx).Model(&journal{}).Order("id").Pluck("text", &texts).Error
	return texts, err
}

// bank is the service running the transfers, each a unit of work: the
// debit, the credit and the journal entry are committed together, or not
// at all.
type bank struct {
	store    flam.IDatabaseStore
	accounts accounts
	journals journals
}

// transfer moves the amount from one account to the other in a
// transaction.
func (b bank) transfer(
	ctx context.Context,
	from, to string,
	amount int,
) error {
	// The attempt is journaled whatever the transfer does: DetachContext
	// returns the context carrying no transaction, so that the write
	// runs on its own and is committed at once, even when the caller of
	// transfer runs it in a transaction of its own that rolls back.
	if err := b.journals.write(database.DetachContext(ctx), fmt.Sprintf("attempt %s->%s %d", from, to, amount)); err != nil {
		return err
	}

	// Transaction runs the function in a transaction, committed when it
	// returns nil and rolled back when it fails or panics. The function
	// is given the context carrying the transaction: the repositories
	// called with it run their statements in it.
	return b.store.Transaction(ctx, func(ctx context.Context) error {
		fmt.Printf("   in a transaction: %v\n", b.store.IsTransaction(ctx))
		if err := b.accounts.move(ctx, from, -amount); err != nil {
			return err
		}
		if err := b.accounts.move(ctx, to, amount); err != nil {
			return err
		}

		// A nested Transaction runs in a savepoint of the transaction of
		// the context: its failure rolls back its own statements only,
		// leaving the outer transaction usable. Here the journal entry
		// is optional: the transfer goes on without it.
		err := b.store.Transaction(ctx, func(ctx context.Context) error {
			if err := b.journals.write(ctx, fmt.Sprintf("transfer %s->%s %d", from, to, amount)); err != nil {
				return err
			}
			if amount > 100 {
				return errors.New("the journal refuses large amounts")
			}
			return nil
		})
		if err != nil {
			fmt.Println("   the savepoint of the journal entry rolled back:", err)
		}
		return nil
	})
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run holds the example, so that its deferred cleanups run before main
// exits, even on failure.
func run() error {
	dir, err := os.MkdirTemp("", "flam-example-transactions-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	// As YAML:
	//
	//	flam:
	//	  database:
	//	    dialects:
	//	      main:
	//	        driver: flam.database.dialects.driver.sqlite
	//	        path: <dir>/bank.db
	//	        params: {_journal_mode: WAL, _busy_timeout: "5000"}
	//	    connections:
	//	      main: {dialect: main}
	a := app.New(container.Bag{
		"flam": container.Bag{
			"database": container.Bag{
				"dialects": container.Bag{
					"main": container.Bag{
						factory.ConfigFieldDriver: sqlite.Driver,
						sqlite.ConfigFieldPath:    filepath.Join(dir, "bank.db"),
						// SQLite has a single writer at a time. In WAL
						// mode the readers never block the writer, so
						// that the detached journal write of a transfer
						// is not blocked by the transaction reading the
						// accounts; the busy timeout makes a writer wait
						// for another rather than fail at once.
						sqlite.ConfigFieldParams: container.Bag{
							"_journal_mode": "WAL",
							"_busy_timeout": "5000",
						},
					},
				},
				"connections": container.Bag{
					"main": container.Bag{database.ConfigFieldDialect: "main"},
				},
			},
		},
	})
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	for _, b := range []flam.IBundle{database.NewBundle(), standard.NewBundle(), sqlite.NewBundle()} {
		if err := a.RegisterBundle(b); err != nil {
			return err
		}
	}

	// The store, and the services built on it, are provided to the
	// container: each is created once, when first needed.
	for _, provider := range []any{
		func(connections flam.IDatabaseConnectionFactory, clock flam.IClock) (flam.IDatabaseStore, error) {
			conn, err := connections.Get("main")
			if err != nil {
				return nil, err
			}
			return database.NewStore(conn, clock, nil)
		},
		func(store flam.IDatabaseStore) bank {
			return bank{store: store, accounts: accounts{store: store}, journals: journals{store: store}}
		},
	} {
		if err := a.Provide(provider); err != nil {
			return err
		}
	}

	return a.Invoke(func(store flam.IDatabaseStore, b bank) error {
		ctx := context.Background()
		if err := store.Connection().AutoMigrate(&account{}, &journal{}); err != nil {
			return err
		}
		if err := store.DB(ctx).Create([]account{{Owner: "ann", Balance: 300}, {Owner: "bob", Balance: 50}}).Error; err != nil {
			return err
		}
		show := func() error {
			balances, err := b.accounts.balances(ctx)
			if err != nil {
				return err
			}
			fmt.Printf("   balances: ann=%d bob=%d\n", balances["ann"], balances["bob"])
			return nil
		}
		fmt.Println("1. Two accounts are opened:")
		if err := show(); err != nil {
			return err
		}

		fmt.Println("2. A transfer of 50 commits its debit, credit and journal entry:")
		if err := b.transfer(ctx, "ann", "bob", 50); err != nil {
			return err
		}
		if err := show(); err != nil {
			return err
		}

		fmt.Println("3. A transfer of 200 commits without its journal entry, rolled back to its savepoint:")
		if err := b.transfer(ctx, "ann", "bob", 200); err != nil {
			return err
		}
		if err := show(); err != nil {
			return err
		}

		fmt.Println("4. A transfer of 500 fails: its debit and credit are rolled back:")
		if err := b.transfer(ctx, "bob", "ann", 500); errors.Is(err, errInsufficientFunds) {
			fmt.Println("   the transfer failed:", err)
		}
		if err := show(); err != nil {
			return err
		}

		// The journal holds the attempts, written detached, even the one
		// of the failed transfer, and the entry of the first transfer
		// only, the second one being rolled back to its savepoint.
		texts, err := b.journals.texts(ctx)
		if err != nil {
			return err
		}
		fmt.Println("5. The journal:")
		for _, t := range texts {
			fmt.Println("  ", t)
		}

		// A transfer in a unit of work of the caller: the transfer joins
		// the transaction of the context, rather than committing on its
		// own, so that the failure of the caller rolls it back too. Its
		// detached journal write still commits on its own.
		//
		// On SQLite, a detached write waits for the transaction of the
		// caller once that transaction has written, as SQLite has a
		// single writer: the caller would then wait for itself until the
		// busy timeout. Here the caller has not written yet when the
		// transfer journals its attempt. PostgreSQL and MySQL lock rows,
		// not the whole database, and have no such limit.
		fmt.Println("6. A transfer in a transaction of the caller, which then fails:")
		err = store.Transaction(ctx, func(ctx context.Context) error {
			if err := b.transfer(ctx, "bob", "ann", 10); err != nil {
				return err
			}
			return errors.New("the caller changed its mind")
		})
		fmt.Println("   the transaction failed:", err)
		if err := show(); err != nil {
			return err
		}
		texts, err = b.journals.texts(ctx)
		if err != nil {
			return err
		}
		fmt.Println("   the last journal entry, detached, is kept:", texts[len(texts)-1])

		// Snapshot runs a read only transaction whose reads all see the
		// same moment, of repeatable read isolation on PostgreSQL and
		// MySQL, as for a report reading several tables consistently.
		fmt.Println("7. A snapshot reads the total consistently:")
		if err := store.Snapshot(ctx, func(ctx context.Context) error {
			balances, err := b.accounts.balances(ctx)
			if err != nil {
				return err
			}
			fmt.Println("   the bank holds", balances["ann"]+balances["bob"])
			return nil
		}); err != nil {
			return err
		}

		// The connection is a gorm connection: its Transaction method
		// runs a plain gorm transaction, given the *gorm.DB of the
		// transaction. WithConnection wraps that *gorm.DB as a flam
		// connection of the same id, and database.WithContext puts it in
		// a context, so that the stores of the connection join it too.
		fmt.Println("8. A plain gorm transaction, joined by the store through the context:")
		conn := store.Connection()
		return conn.Transaction(func(tx *gorm.DB) error {
			txCtx := database.WithContext(ctx, conn.WithConnection(tx))
			fmt.Printf("   the store sees the transaction: %v\n", store.IsTransaction(txCtx))
			return b.accounts.move(txCtx, "bob", 1)
		})
	})
}
