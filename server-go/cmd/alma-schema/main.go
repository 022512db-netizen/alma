// Command alma-schema is the schema golden's tool (G18b): it migrates a
// database the way the Go server does, dumps a schema, and makes the
// old-shape fixture.
//
//	alma-schema migrate <db>     create/migrate (internal/schema.Migrate)
//	alma-schema dump <db>        print the schema dump (schema.Dump)
//	alma-schema oldfixture <db>  turn a migrated db into the old shape
package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/yetone/alma/server-go/internal/schema"
	"github.com/yetone/alma/server-go/internal/store"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: alma-schema migrate|dump|oldfixture <db>")
		os.Exit(2)
	}
	ctx := context.Background()
	path := os.Args[2]
	switch os.Args[1] {
	case "migrate":
		res, err := schema.Migrate(ctx, path)
		if err != nil {
			fail(err)
		}
		if len(res.Pending) > 0 {
			fmt.Println("pending: " + strings.Join(res.Pending, ", "))
		}
	case "dump", "oldfixture":
		db, err := store.Open(path)
		if err != nil {
			fail(err)
		}
		defer db.Close()
		if os.Args[1] == "oldfixture" {
			err = schema.OldFixture(ctx, db)
		} else {
			var out string
			out, err = schema.Dump(ctx, db)
			fmt.Print(out)
		}
		if err != nil {
			fail(err)
		}
	default:
		fail(fmt.Errorf("unknown command %q", os.Args[1]))
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "alma-schema:", err)
	os.Exit(1)
}
