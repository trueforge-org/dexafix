package cmd

import (
	mainbackend "github.com/trueforge-org/dexafix/pkg/backend/main"
	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
	"github.com/trueforge-org/dexafix/pkg/store/valkeystate"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

// Mount file for the YOW tables (design section 16.3): the main store registers the YOW migration
// domain, so that `dexafix db migrate` and `serve api` migrate it, and the backend is given the YOW
// store, on Valkey for the one-time codes and scale sessions when --valkey-url is set. The WSM02
// Sleep mat tables are a migration domain of their own, registered beside it.

func init() {
	dbDomainOptions = append(dbDomainOptions, yowstore.Options()...)
	dbDomainOptions = append(dbDomainOptions, matstore.Options()...)
}

// yowBackendOptions gives the backend the YOW tables of the main store. vs is the Valkey client of
// --valkey-url, or nil.
func yowBackendOptions(st *sqlstore.Store, vs *valkeystate.Client) []mainbackend.Option {
	mats := matstore.NewSQL(st.DB(), st.Sealer())
	reg := yowstore.NewSQL(st.DB(), st.Sealer())
	if vs != nil {
		return []mainbackend.Option{mainbackend.WithYOW(reg, yowstore.NewValkey(vs.Raw())), mainbackend.WithWSM02(mats, matstore.NewValkey(vs.Raw()))}
	}
	return []mainbackend.Option{mainbackend.WithYOW(reg, reg), mainbackend.WithWSM02(mats, mats)}
}
