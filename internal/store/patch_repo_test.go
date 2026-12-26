package store

import (
	"context"
	"testing"
)

func TestPatchLifecycle(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	convID, _ := db.CreateConversation(ctx, Conversation{Title: "t", Model: "mock", Provider: "mock"})
	if err := db.SaveTurn(ctx, SaveTurnInput{ConversationID: convID, UserContent: "hi", AssistantContent: "yo"}); err != nil {
		t.Fatal(err)
	}
	msgs, _ := db.ListMessages(ctx, convID)
	assistantID := msgs[len(msgs)-1].ID

	id, err := db.SavePatch(ctx, PatchRecord{
		MessageID:        assistantID,
		UnifiedDiff:      "diff --git a/a.go b/a.go\n",
		TargetFilesJSON:  `["a.go"]`,
		VerifyStatus:     "passed",
		VerifyErrorsJSON: "[]",
	})
	if err != nil {
		t.Fatal(err)
	}
	var decision string
	_ = db.SQL.QueryRow(`SELECT user_decision, verify_status FROM patches WHERE id = ?`, id).Scan(&decision, new(string))
	if decision != "pending" {
		t.Fatalf("decision = %q", decision)
	}
	if err := db.UpdatePatchDecision(ctx, id, "applied"); err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertCommit(ctx, CommitRecord{SHA: "c0ffee", AuthorName: "A", AuthorEmail: "a@x.com", Message: "m", CommittedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if err := db.LinkLatestAppliedPatchToCommit(ctx, "c0ffee"); err != nil {
		t.Fatal(err)
	}
	var committedSHA string
	var decidedAt *int64
	_ = db.SQL.QueryRow(`SELECT committed_sha, decided_at FROM patches WHERE id = ?`, id).Scan(&committedSHA, &decidedAt)
	if committedSHA != "c0ffee" {
		t.Fatalf("committed_sha = %q", committedSHA)
	}
	if decidedAt == nil {
		t.Fatal("decided_at not set")
	}
}
