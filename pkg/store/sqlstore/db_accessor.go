package sqlstore

import "github.com/uptrace/bun"

// DB returns the open database, for the code of a registered migration domain that keeps its own
// tables on the same connection pool (see WithMigrationDomain). The main store's own methods stay
// the only way to reach the main tables.
func (s *Store) DB() *bun.DB { return s.db }
