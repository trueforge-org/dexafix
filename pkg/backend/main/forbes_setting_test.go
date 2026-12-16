package mainbackend

import (
	"net/url"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/models"
)

func TestTheForbesPriorSettingIsSavedShownAndSentToTheBodyService(t *testing.T) {
	ts, root, _ := newAuthServer(t)
	srv := serverOf(ts)
	signup(t, ts, root, "root")
	subject := func() bool { return srv.body.subject(models.User{ID: 1}).Params.Forbes }
	shown := func() bool {
		return strings.Contains(string(mustGet(t, root, ts.URL+"/admin")), `name="forbes_prior" value="1" checked`)
	}
	if subject() || shown() {
		t.Fatal("the Forbes prior is on before anybody asked for it")
	}
	if msg := flashOf(t, post(t, root, ts.URL+"/admin/server", url.Values{"forbes_prior": {"1"}})); !strings.Contains(msg, "saved") {
		t.Fatalf("saving: flash %q", msg)
	}
	if !subject() || !shown() || storedSetting(t, srv, settingForbesPrior) != valueEnabled {
		t.Fatalf("on: sent %v, shown %v, stored %q", subject(), shown(), storedSetting(t, srv, settingForbesPrior))
	}
	if srv.body.subject(models.User{ID: 1}).Params.Covariates {
		t.Fatal("turning on the Forbes prior turned on the covariates")
	}
	post(t, root, ts.URL+"/admin/server", url.Values{})
	if subject() || shown() {
		t.Fatal("the Forbes prior stayed on after saving without it")
	}
	if (bodyService{}).subject(models.User{}).Params.Forbes {
		t.Fatal("a body service without the setting has the Forbes prior on")
	}
}
