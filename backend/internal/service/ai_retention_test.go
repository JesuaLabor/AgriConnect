package service

import (
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestAssistantTextIsStoredWithoutAddressesAndNumbers(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	a.connect(admin)
	a.fake.fn = say("Sure, write to juan@example.ph or call 0917 123 4567.")
	_, res, err := a.ask(admin, "", "My number is 09171234567 and my mail is maria@example.ph, how much is 20 kg of rice at 1,500?")
	if err != nil {
		t.Fatal(err)
	}
	stored, _ := a.repo.Messages(a.ctx, mustOID(t, res.ConversationID), 50)
	all := ""
	for _, m := range stored {
		all += m.Text + "\n"
	}
	for _, leak := range []string{"09171234567", "maria@", "juan@", "0917 123 4567"} {
		if strings.Contains(all, leak) {
			t.Errorf("the stored conversation holds %q: %s", leak, all)
		}
	}
	if !strings.Contains(all, "20 kg of rice at 1,500") {
		t.Errorf("ordinary words were changed: %s", all)
	}
	conv, _ := a.repo.Conversation(a.ctx, mustOID(t, res.ConversationID), a.tenantA.ID, admin.ID)
	if strings.Contains(conv.Title, "09171234567") || strings.Contains(conv.Title, "maria@") {
		t.Errorf("the title holds personal data: %q", conv.Title)
	}
}

func TestAMunicipalityMayKeepConversationsShorterNeverLonger(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	a.connect(admin)
	id := admin.ID.Hex()
	for _, bad := range []int{0, -1, 91, 1000} {
		if _, err := a.set.Save(a.ctx, id, models.AISettingsRequest{RetentionDays: &bad}); err == nil {
			t.Errorf("%d days accepted (the platform maximum is 90)", bad)
		}
	}
	v, err := a.set.Save(a.ctx, id, models.AISettingsRequest{RetentionDays: ip(7)})
	if err != nil || v.RetentionDays != 7 || v.MaxRetentionDays != 90 {
		t.Fatalf("view: %+v %v", v, err)
	}
	a.fake.fn = say("ok")
	_, res, err := a.ask(admin, "", "hello")
	if err != nil {
		t.Fatal(err)
	}
	conv, _ := a.repo.Conversation(a.ctx, mustOID(t, res.ConversationID), a.tenantA.ID, admin.ID)
	if days := time.Until(conv.ExpiresAt).Hours() / 24; days < 6.9 || days > 7.1 {
		t.Errorf("the conversation expires in %.1f days, want 7", days)
	}
	// another municipality is unaffected
	if got := a.set.retentionOf(nil); got != 90 {
		t.Errorf("default %d", got)
	}
}

func ip(n int) *int { return &n }

func TestRetentionSweepDeletesOldChatAndNotificationsOnly(t *testing.T) {
	e := newAuditEnv(t)
	now := time.Now()
	db := e.db
	_, _ = db.Collection("chat_messages").InsertMany(e.ctx, []interface{}{
		bson.M{"content": "old", "created_at": now.AddDate(0, 0, -800)},
		bson.M{"content": "recent", "created_at": now.AddDate(0, 0, -100)},
	})
	_, _ = db.Collection("notifications").InsertMany(e.ctx, []interface{}{
		bson.M{"user_id": e.farmerA.ID, "title": "old", "created_at": now.AddDate(0, 0, -91)},
		bson.M{"user_id": e.farmerA.ID, "title": "new", "created_at": now.AddDate(0, 0, -10)},
	})
	job := RetentionJob(repository.NewChatRepository(db), repository.NewNotificationRepository(db), 730, 90)
	out, err := job.Run(e.ctx, now)
	if err != nil || out["chat"] != 1 || out["notifications"] != 1 {
		t.Fatalf("sweep: %v %v", out, err)
	}
	if e.countIn("chat_messages", bson.M{"content": "recent"}) != 1 || e.countIn("notifications", bson.M{"title": "new"}) != 1 {
		t.Error("a recent record was deleted")
	}
	if out, _ := job.Run(e.ctx, now); out["chat"] != 0 || out["notifications"] != 0 {
		t.Error("a repeat run deleted more")
	}
	// 0 days keeps everything
	keep := RetentionJob(repository.NewChatRepository(db), repository.NewNotificationRepository(db), 0, 0)
	_, _ = db.Collection("chat_messages").InsertOne(e.ctx, bson.M{"content": "ancient", "created_at": now.AddDate(-5, 0, 0)})
	if out, _ := keep.Run(e.ctx, now); len(out) != 0 || e.countIn("chat_messages", bson.M{"content": "ancient"}) != 1 {
		t.Error("retention of 0 days deleted data")
	}
}
