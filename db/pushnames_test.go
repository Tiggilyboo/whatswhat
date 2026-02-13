package db_test

import (
	"context"
	"testing"
	"time"

	"github.com/tiggilyboo/whatswhat/db"
	"go.mau.fi/whatsmeow/types"
)

func TestPushNamePutGetUpsertAndDeleteByDevice(t *testing.T) {
	chatDB := GivenAChatDb(t)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	deviceA := types.NewJID("device-a", types.DefaultUserServer)
	deviceB := types.NewJID("device-b", types.DefaultUserServer)
	contact := types.NewJID("contact", types.DefaultUserServer)

	if err := chatDB.PushName.Put(ctx, deviceA, []*db.PushName{{JID: contact, Name: "Alice"}}); err != nil {
		t.Fatalf("put device A first name: %v", err)
	}
	if err := chatDB.PushName.Put(ctx, deviceA, []*db.PushName{{JID: contact, Name: "Alice Updated"}}); err != nil {
		t.Fatalf("upsert device A name: %v", err)
	}
	if err := chatDB.PushName.Put(ctx, deviceB, []*db.PushName{{JID: contact, Name: "Bob Device"}}); err != nil {
		t.Fatalf("put device B name: %v", err)
	}

	deviceAPushNames, err := chatDB.PushName.Get(ctx, deviceA)
	if err != nil {
		t.Fatalf("get device A push names: %v", err)
	}
	if len(deviceAPushNames) != 1 {
		t.Fatalf("expected one push name for device A, got %d", len(deviceAPushNames))
	}
	if got := deviceAPushNames[contact].Name; got != "Alice Updated" {
		t.Fatalf("expected upserted name for device A to be %q, got %q", "Alice Updated", got)
	}

	deviceBPushNames, err := chatDB.PushName.Get(ctx, deviceB)
	if err != nil {
		t.Fatalf("get device B push names: %v", err)
	}
	if len(deviceBPushNames) != 1 {
		t.Fatalf("expected one push name for device B, got %d", len(deviceBPushNames))
	}
	if got := deviceBPushNames[contact].Name; got != "Bob Device" {
		t.Fatalf("expected isolated name for device B to be %q, got %q", "Bob Device", got)
	}

	if err := chatDB.PushName.DeleteAll(ctx, deviceA); err != nil {
		t.Fatalf("delete all for device A: %v", err)
	}

	deviceAPushNames, err = chatDB.PushName.Get(ctx, deviceA)
	if err != nil {
		t.Fatalf("get device A push names after delete: %v", err)
	}
	if len(deviceAPushNames) != 0 {
		t.Fatalf("expected no push names for device A after delete, got %d", len(deviceAPushNames))
	}

	deviceBPushNames, err = chatDB.PushName.Get(ctx, deviceB)
	if err != nil {
		t.Fatalf("get device B push names after device A delete: %v", err)
	}
	if len(deviceBPushNames) != 1 {
		t.Fatalf("expected device B rows to remain after device A delete, got %d", len(deviceBPushNames))
	}
}
