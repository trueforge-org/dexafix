package cmd

import (
	mainbackend "github.com/trueforge-org/dexafix/pkg/backend/main"
	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
	"github.com/trueforge-org/dexafix/pkg/store/valkeystate"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

// Mount file for the YOW tables (design section 16.3): the main store registers the YOW migration
// domain, so that `dexafix db migrate` and `serve api` migrate it, and the backend is given the YOW
// store, on Valkey for the one-time codes and scale sessions when --valkey-url is set.

func init() { dbDomainOptions = append(dbDomainOptions, yowstore.Options()...) }

// yowBackendOptions gives the backend the YOW tables of the main store. vs is the Valkey client of
// --valkey-url, or nil.
func yowBackendOptions(st *sqlstore.Store, vs *valkeystate.Client) []mainbackend.Option {
	reg := yowstore.NewSQL(st.DB(), st.Sealer())
	if vs != nil {
		return []mainbackend.Option{mainbackend.WithYOW(reg, yowstore.NewValkey(vs.Raw()))}
	}
	return []mainbackend.Option{mainbackend.WithYOW(reg, reg)}
}
