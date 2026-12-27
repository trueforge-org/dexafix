package frontend

import (
	"github.com/trueforge-org/dexafix/pkg/models"
	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// The views of the settings and estimates pages are built by the backend and sent to the frontend
// as apiclient types; these names keep the page code short.
type (
	integrationView = apiclient.IntegrationView
	securityView    = apiclient.SecurityView
	slView          = apiclient.SLView
)

// sourceName is how a list names where a reading came from.
func sourceName(source string) string {
	if source == models.SourceYOW {
		return "YOW scale"
	}
	return source
}
