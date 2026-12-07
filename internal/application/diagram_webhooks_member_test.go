package application

import (
	"testing"

	"github.com/IWillBeGoogler/iwillbegoogler-monolith-go/internal/domain/diagram"
)

// A webhook belongs to the member who made it: once that member can no longer
// edit the project, their webhooks stop sending.
func TestWebhooksOfMemberWhoLostEditAccessAreDeactivated(t *testing.T) {
	active := func(e hookEnv, id string) bool {
		t.Helper()
		for _, h := range must1[[]diagram.Webhook](t)(e.Diagrams.Webhooks.Webhooks(dctx, e.pid)) {
			if h.ID == id {
				return h.Active
			}
		}
		t.Fatalf("webhook %s not listed", id)
		return false
	}
	setup := func() (hookEnv, diagram.Webhook, diagram.Webhook) {
		e := newHooks(t)
		must1[diagram.Member](t)(e.AddMember(dctx, alice, e.pid, "bob@example.com", diagram.RoleEditor))
		bobs := must1[diagram.Webhook](t)(e.CreateWebhook(dctx, bob, e.pid, "https://bob.example.com/in", []string{diagram.WebhookFileUpdated}))
		return e, bobs, e.hook(t, diagram.WebhookFileUpdated)
	}

	t.Run("removed", func(t *testing.T) {
		e, bobs, owners := setup()
		if err := e.RemoveMember(dctx, alice, e.pid, bob); err != nil {
			t.Fatal(err)
		}
		if active(e, bobs.ID) {
			t.Error("removed member's webhook is still active")
		}
		if !active(e, owners.ID) {
			t.Error("the owner's webhook was deactivated")
		}
		must1[DiagramFile](t)(e.SaveFile(dctx, alice, e.fid, nil, docOf("a"), `"1"`))
		if n := len(must1[[]diagram.Delivery](t)(e.WebhookDeliveries(dctx, alice, e.pid, bobs.ID))); n != 0 {
			t.Errorf("removed member's webhook got %d deliveries", n)
		}
	})

	t.Run("demoted to viewer", func(t *testing.T) {
		e, bobs, _ := setup()
		if err := e.SetMemberRole(dctx, alice, e.pid, bob, diagram.RoleViewer); err != nil {
			t.Fatal(err)
		}
		if active(e, bobs.ID) {
			t.Error("demoted member's webhook is still active")
		}
	})

	t.Run("still an editor", func(t *testing.T) {
		e, bobs, _ := setup()
		if err := e.SetMemberRole(dctx, alice, e.pid, bob, diagram.RoleEditor); err != nil {
			t.Fatal(err)
		}
		if !active(e, bobs.ID) {
			t.Error("an editor's webhook was deactivated")
		}
	})
}
