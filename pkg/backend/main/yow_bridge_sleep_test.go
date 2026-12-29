package mainbackend

import (
	"context"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	bridgeproto "github.com/trueforge-org/dexafix/pkg/yow/bridge/proto"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

func TestSleepCommandsRequireTypedConfirmationAndOwner(t *testing.T) {
	r := newOwnerRig(t, nil)
	ann, root, sso := r.person("ann", true), r.root(), r.person("sso", false)
	h := r.household("Home", ann)
	r.join(h, root, sso, false)
	b := r.bridgeNode.b
	ctx := context.Background()
	if err := r.st.PutSetting(ctx, "wsm02_enabled", "enabled"); err != nil {
		t.Fatal(err)
	}
	if err := r.st.PutSetting(ctx, "wsm02_host", "mat.example"); err != nil {
		t.Fatal(err)
	}
	if b.yowSleepOwner(ctx, ann.u.ID, 0) || b.yowSleepHost(ctx) != "mat.example" {
		t.Fatal("wrong owner/host")
	}
	if err := r.st.PutSetting(ctx, "wsm02_enabled", "false"); err != nil {
		t.Fatal(err)
	}
	if b.yowSleepHost(ctx) != "" || b.yowSleepOwner(ctx, ann.u.ID, h.ID) {
		t.Fatal("disabled host/owner allowed", b.yowSleepHost(ctx), b.cfg().yow.enabled, b.yowSleepOwner(ctx, ann.u.ID, h.ID))
	}
	pin, _ := yowprofile.SleepFirmwareFor(bridgeproto.SleepModel)
	cmd := func(word string) string {
		return `{"id":"i","operationId":"o","name":"sleep.install","parameters":{"artifactId":"a","sha256":"` + pin.Builds[0].SHA256 + `","confirmation":"` + word + `"}}`
	}
	for _, word := range []string{"", "flash", "FLASH UNKNOWN"} {
		if _, err := yowBrowserCommand([]byte(cmd(word)), ann.u, time.Now()); err == nil {
			t.Fatal("untyped confirmation accepted", word)
		}
	}
	if c, err := yowBrowserCommand([]byte(cmd("FLASH")), ann.u, time.Now()); err != nil || string(c.Parameters) != `{"artifactId":"a","sha256":"`+pin.Builds[0].SHA256+`"}` {
		t.Fatal(err, string(c.Parameters))
	}
	// A household where the user is not an active owner (wrong household).
	wrong := r.household("Other", root)
	if b.yowSleepOwner(ctx, root.u.ID, wrong.ID) || b.yowSleepOwner(ctx, ann.u.ID, wrong.ID) {
		t.Fatal("administrator allowed without household ownership")
	}
	if b.yowSleepOwner(ctx, sso.u.ID, wrong.ID) {
		t.Fatal("wrong household allowed")
	}
	_ = apiclient.CodeForbidden
}
