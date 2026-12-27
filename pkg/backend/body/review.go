package bodybackend

import (
	"errors"
	"net/http"

	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/bodyapi"
	"github.com/trueforge-org/dexafix/pkg/store"
)

// deleteReviewData removes the made-up data of a review user and nothing else: what carries the
// source models.SourceReview, and the scans with the facility models.ReviewScanFacility. There is no
// parameter, so this call cannot be used to remove other data.
func (s *Service) deleteReviewData(w http.ResponseWriter, r *http.Request, c bodyapi.Claims) {
	ctx := r.Context()
	defer s.est.drop(c.Subject)
	if err := s.store.DeleteBodyDataFromSource(ctx, c.Subject, models.SourceReview); err != nil {
		storeError(w, err)
		return
	}
	scans, err := s.store.ListDexaScans(ctx, c.Subject)
	if err != nil {
		storeError(w, err)
		return
	}
	for _, sc := range scans {
		if sc.Facility != models.ReviewScanFacility {
			continue
		}
		// Gone already is as good as removed.
		if err := s.store.DeleteDexaScan(ctx, c.Subject, sc.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
			storeError(w, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
