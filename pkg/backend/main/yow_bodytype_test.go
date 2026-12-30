package mainbackend

import (
	"context"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
)

// The body type is kept with a person's slot, set by an administrator or an owner of the household,
// and offered only for the models that calculate body fat by it.
func TestAdminAndOwnerSetTheBodyTypeOfASlot(t *testing.T) {
	admin := newAdminRig(t)
	r := &devRig{adminRig: admin, scale: admin.enroll("WBS05", devScaleMAC, "Bathroom").ID}
	alex, sam, _ := r.household()
	ctx := context.Background()

	res, err := r.api.AdminYOWSaveSlots(r.ctx(), r.scale, []apiclient.YOWSlot{{UserID: sam.ID, ShortName: "SA", BodyType: "athlete"}})
	if err != nil || res.Scale == nil || !res.Scale.CanBodyType || res.Scale.Slots[0].BodyType != "athlete" {
		t.Fatal(res, err)
	}
	if r.slotOf(sam).BodyType != "athlete" {
		t.Fatalf("%+v", r.slotOf(sam))
	}
	if res, err = r.api.AdminYOWSaveSlots(r.ctx(), r.scale, []apiclient.YOWSlot{{UserID: sam.ID, ShortName: "SA", BodyType: "giant"}}); err != nil || res.Message != "The body type is standard or athlete." {
		t.Fatal(res, err)
	}

	done, err := r.api.DeviceSlot(alex.ctx, alex.ID, r.scale, apiclient.DeviceSlotForm{UserID: sam.ID, ShortName: "SA", BodyType: "standard"})
	want(t, "an owner's choice", done, err, 0, false)
	view, err := r.api.OwnerDevice(alex.ctx, alex.ID, r.scale, "", "")
	if err != nil || !view.CanBodyType || r.slotOf(sam).BodyType != "standard" {
		t.Fatal(view, err)
	}
	mine, err := r.api.Devices(sam.ctx, sam.ID)
	if err != nil || len(mine.Devices) != 1 || mine.Devices[0].BodyType != "standard" {
		t.Fatal(mine, err)
	}
	// A save that does not name one clears it.
	done, err = r.api.DeviceSlot(alex.ctx, alex.ID, r.scale, apiclient.DeviceSlotForm{UserID: sam.ID, ShortName: "SA"})
	want(t, "no choice", done, err, 0, false)
	if r.slotOf(sam).BodyType != "" {
		t.Fatalf("%+v", r.slotOf(sam))
	}
	if can, err := (yowDevices{r.b}).BodyTypes(ctx, 9999); err != nil || can {
		t.Fatal(can, err)
	}
	r.faults.set("ScaleByDevice", 2) // the first finds who is left out
	_, err = r.api.OwnerDevice(alex.ctx, alex.ID, r.scale, "", "")
	r.faults.set("none", 1)
	if err == nil {
		t.Fatal("the failure was not reported")
	}
}

func TestPacemakerChoicesRoundTripAndOtherSlotsArePreserved(t *testing.T) {
	admin := newAdminRig(t)
	r := &devRig{adminRig: admin, scale: admin.enroll("WBS08", devScaleMAC, "Bathroom").ID}
	alex, sam, _ := r.household()
	res, err := r.api.AdminYOWSaveSlots(r.ctx(), r.scale, []apiclient.YOWSlot{{UserID: alex.ID, ShortName: "AL", Pacemaker: true}, {UserID: sam.ID, ShortName: "SA", Pacemaker: true}})
	if err != nil || res.Scale == nil || !res.Scale.CanPacemaker || !res.Scale.Slots[0].Pacemaker || !res.Scale.Slots[1].Pacemaker {
		t.Fatal(res, err)
	}
	done, err := r.api.DeviceSlot(alex.ctx, alex.ID, r.scale, apiclient.DeviceSlotForm{UserID: sam.ID, ShortName: "SA"})
	want(t, "owner clears one choice", done, err, 0, false)
	if !r.slotOf(alex).Pacemaker || r.slotOf(sam).Pacemaker {
		t.Fatal("owner change did not preserve the other slot")
	}
	view, err := r.api.OwnerDevice(alex.ctx, alex.ID, r.scale, "", "")
	if err != nil || !view.CanPacemaker {
		t.Fatal(view, err)
	}
	found := false
	for _, member := range view.Members {
		if member.UserID == alex.ID {
			found = member.Pacemaker
		}
	}
	if !found {
		t.Fatal(view)
	}
	if can, err := (yowDevices{r.b}).Pacemakers(context.Background(), 9999); err != nil || can {
		t.Fatal(can, err)
	}
}

func TestUnsupportedScaleRefusesPacemakerSetting(t *testing.T) {
	r := newDevRig(t)
	alex, sam, _ := r.household()
	done, err := r.api.DeviceSlot(alex.ctx, alex.ID, r.scale, apiclient.DeviceSlotForm{UserID: sam.ID, ShortName: "SA", Pacemaker: true})
	want(t, "unsupported owner setting", done, err, 0, true)
	if !strings.Contains(done.Message, "no pacemaker feature") {
		t.Fatal(done.Message)
	}
	res, err := r.api.AdminYOWSaveSlots(r.ctx(), r.scale, []apiclient.YOWSlot{{UserID: sam.ID, ShortName: "SA", Pacemaker: true}})
	if err != nil || !strings.Contains(res.Message, "no pacemaker feature") {
		t.Fatal(res, err)
	}
}

func TestAModelWithoutBodyTypesRefusesOne(t *testing.T) {
	r := newDevRig(t) // a WBS13
	alex, sam, _ := r.household()
	res, err := r.api.DeviceSlot(alex.ctx, alex.ID, r.scale, apiclient.DeviceSlotForm{UserID: sam.ID, ShortName: "SA", BodyType: "athlete"})
	want(t, "a body type on a WBS13", res, err, 0, true)
	if !strings.Contains(res.Message, "no choice of body type") {
		t.Fatal(res.Message)
	}
	view, err := r.api.OwnerDevice(alex.ctx, alex.ID, r.scale, "", "")
	if err != nil || view.CanBodyType {
		t.Fatal(view, err)
	}
}
