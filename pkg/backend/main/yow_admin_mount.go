package mainbackend

import (
	"net/http"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// Audit actions of the Admin -> Scales page (design section 21.6).
const (
	auditYowEnroll  = "yow.enroll"
	auditYowCapture = "yow.capture"
	auditYowScale   = "yow.scale_changed"
	auditYowDeleted = "yow.scale_deleted"
	auditYowSlots   = "yow.slots"

	auditYowBound      = "yow.scale_bound"
	auditYowAttempt    = "yow.enroll_attempt"
	auditYowNewScale   = "yow.scale_new"
	auditYowElsewhere  = "yow.scale_elsewhere"
	auditYowCaptureAsk = "yow.capture_asked"
)

func init() {
	auditLabels[auditYowEnroll] = "YOW scale enrolled"
	auditLabels[auditYowCapture] = "YOW scale capture"
	auditLabels[auditYowScale] = "YOW scale changed"
	auditLabels[auditYowDeleted] = "YOW scale deleted"
	auditLabels[auditYowSlots] = "YOW scale slots changed"
	auditLabels[auditYowBound] = "YOW scale put in a household"
	auditLabels[auditYowAttempt] = "YOW scale enrolment tried"
	auditLabels[auditYowNewScale] = "New YOW scale for a household"
	auditLabels[auditYowElsewhere] = "Enrolment of a YOW scale of another household refused"
	auditLabels[auditYowCaptureAsk] = "YOW scale capture asked"
}

// yowAdminRoutes mounts the scale management routes (design section 8). They exist only where the
// YOW tables do (WithYOW); each is behind internalAdmin, the administrator's step-up.
func (s *Backend) yowAdminRoutes(mux *http.ServeMux) {
	s.yowBridgeRoutes(mux)
	s.yowFirmwareRoutes(mux)
	s.yowPatchRoutes(mux)
	mux.HandleFunc("GET "+apiclient.Prefix+"/admin/yow/scale-observations", s.internalAdmin(s.yowAdminScaleObservations))
	mux.HandleFunc("GET "+apiclient.Prefix+"/admin/yow/unsupported-calls", s.internalAdmin(s.yowAdminUnsupportedCalls))
	mux.HandleFunc("POST "+apiclient.Prefix+"/admin/yow/unsupported-calls/settings", s.internalAdmin(s.internalAdminSaveYowUnsupportedCalls))
	mux.HandleFunc("POST "+apiclient.Prefix+"/admin/yow/unsupported-calls/clear", s.internalAdmin(s.internalAdminClearYowUnsupportedCalls))
	p := apiclient.Prefix + "/admin/yow/scales"
	mux.HandleFunc("GET "+p, s.internalAdmin(s.yowAdminList))
	mux.HandleFunc("POST "+p+"/enroll", s.internalAdmin(s.yowAdminEnroll))
	mux.HandleFunc("POST "+p+"/{id}", s.internalAdmin(s.yowAdminSave))
	mux.HandleFunc("DELETE "+p+"/{id}", s.internalAdmin(s.yowAdminDelete))
	mux.HandleFunc("POST "+p+"/{id}/slots", s.internalAdmin(s.yowAdminSlots))
	mux.HandleFunc("POST "+p+"/{id}/setup", s.internalAdmin(s.yowAdminSetup))
	mux.HandleFunc("POST "+p+"/{id}/capture", s.internalAdmin(s.yowAdminCapture))
	mux.HandleFunc("POST "+p+"/{id}/household", s.internalAdmin(s.yowAdminBind))
}
