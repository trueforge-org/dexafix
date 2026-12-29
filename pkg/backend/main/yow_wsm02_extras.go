package mainbackend

import (
	matstore "github.com/trueforge-org/dexafix/pkg/withings/wsm02/store"
)

// initWSM02Extras connects the persistent extras repository to the Sleep mat service when the
// registry is the SQL store that implements matstore.Extras. A registry without extras (as in a
// test fake) leaves the extras paths off. The clip body hook is nil until the body storage agent
// supplies the encrypted clip audio store; clip metadata is still recorded.
func (s *Backend) initWSM02Extras() {
	if s.yow == nil || s.yow.mats == nil {
		return
	}
	store, ok := s.yow.mats.Service.Registry.(matstore.Extras)
	if !ok {
		return
	}
	s.yow.mats.Service.ConfigureExtras(store, nil)
}
