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
	auditYowMember  = "yow.member_added"
)

func init() {
	auditLabels[auditYowEnroll] = "YOW scale enrolled"
	auditLabels[auditYowCapture] = "YOW scale capture"
	auditLabels[auditYowScale] = "YOW scale changed"
	auditLabels[auditYowDeleted] = "YOW scale deleted"
	auditLabels[auditYowSlots] = "YOW scale slots changed"
	auditLabels[auditYowMember] = "Member added to a scale by an administrator"
}

// yowAdminRoutes mounts the scale management routes (design section 8). They exist only where the
// YOW tables do (WithYOW); each is behind internalAdmin, the administrator's step-up. Enrolling
// and deleting also ask for the password again (checkReauth), because a record holds a secret.
func (s *Backend) yowAdminRoutes(mux *http.ServeMux) {
	s.yowBridgeRoutes(mux)
	p := apiclient.Prefix + "/admin/yow/scales"
	mux.HandleFunc("GET "+p, s.internalAdmin(s.yowAdminList))
	mux.HandleFunc("POST "+p+"/enroll", s.internalAdmin(s.yowAdminEnroll))
	mux.HandleFunc("POST "+p+"/{id}", s.internalAdmin(s.yowAdminSave))
	mux.HandleFunc("DELETE "+p+"/{id}", s.internalAdmin(s.yowAdminDelete))
	mux.HandleFunc("POST "+p+"/{id}/slots", s.internalAdmin(s.yowAdminSlots))
	mux.HandleFunc("POST "+p+"/{id}/capture", s.internalAdmin(s.yowAdminCapture))
}
