package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestChatSaveTurnSearchDelete(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	branchID, _ := db.UpsertBranch(ctx, "main", "abc", true)

	convID, err := db.CreateConversation(ctx, Conversation{
		Title: "rate limit task", BranchID: branchID, Model: "mock", Provider: "mock",
	})
	if err != nil {
		t.Fatal(err)
	}
	err = db.SaveTurn(ctx, SaveTurnInput{
		ConversationID:   convID,
		UserContent:      "Add rate limiting to the invoice endpoint",
		ContextItems:     []ContextItem{{ItemKind: "file", DisplayRef: "invoice.go", IncludeMode: "full", PriorityScore: 100, TokenCount: 120}},
		ToolCalls:        []ToolCall{{ToolName: "search_fts", ArgsJSON: `{}`, ResultText: "ok", Status: "ok"}},
		AssistantContent: "Here is a rate limiter using a token bucket.",
		AssistantModel:   "mock",
		InTokens:         40,
		OutTokens:        20,
		LatencyMs:        12,
	})
	if err != nil {
		t.Fatalf("SaveTurn: %v", err)
	}
	err = db.SaveTurn(ctx, SaveTurnInput{
		ConversationID:   convID,
		UserContent:      "Make the limit configurable",
		AssistantContent: "Sure, read it from config.",
		AssistantModel:   "mock",
		InTokens:         10,
		OutTokens:        5,
	})
	if err != nil {
		t.Fatalf("second SaveTurn: %v", err)
	}

	conv, err := db.GetConversation(ctx, convID)
	if err != nil {
		t.Fatal(err)
	}
	if conv.TotalInTokens != 50 || conv.TotalOutTokens != 25 {
		t.Fatalf("totals = %d/%d", conv.TotalInTokens, conv.TotalOutTokens)
	}
	msgs, err := db.ListMessages(ctx, convID)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 4 {
		t.Fatalf("messages = %d, want 4", len(msgs))
	}
	recent, err := db.LoadRecentMessages(ctx, convID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(recent) != 2 || recent[1].Role != "assistant" || recent[1].Seq != 4 {
		t.Fatalf("recent = %+v", recent)
	}

	hits, err := db.SearchMessagesFTS(ctx, "rate limiter", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 || hits[0].ConversationID != convID {
		t.Fatalf("FTS hits = %+v", hits)
	}

	list, err := db.ListConversations(ctx, 5)
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %+v err=%v", list, err)
	}

	if err := db.DeleteConversation(ctx, convID); err != nil {
		t.Fatal(err)
	}
	var convCount, msgCount, ftsCount, ctxCount, toolCount int
	_ = db.SQL.QueryRow(`SELECT COUNT(*) FROM conversations`).Scan(&convCount)
	_ = db.SQL.QueryRow(`SELECT COUNT(*) FROM messages`).Scan(&msgCount)
	_ = db.SQL.QueryRow(`SELECT COUNT(*) FROM messages_fts`).Scan(&ftsCount)
	_ = db.SQL.QueryRow(`SELECT COUNT(*) FROM message_context_items`).Scan(&ctxCount)
	_ = db.SQL.QueryRow(`SELECT COUNT(*) FROM tool_calls`).Scan(&toolCount)
	if convCount != 0 || msgCount != 0 || ftsCount != 0 || ctxCount != 0 || toolCount != 0 {
		t.Fatalf("orphans after delete: conv=%d msg=%d fts=%d ctx=%d tools=%d", convCount, msgCount, ftsCount, ctxCount, toolCount)
	}
}

func TestChatSearchPunctuationSafety(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	convID, _ := db.CreateConversation(ctx, Conversation{Title: "t", Model: "mock", Provider: "mock"})
	_ = db.SaveTurn(ctx, SaveTurnInput{ConversationID: convID, UserContent: "hello", AssistantContent: "world"})
	for _, q := range []string{"rate-limit.service", "!!!", "", "foo() bar.baz"} {
		if _, err := db.SearchMessagesFTS(ctx, q, 5); err != nil {
			t.Errorf("query %q error: %v", q, err)
		}
	}
}

func TestLoadMessagesWithInheritance(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	branchID, _ := db.UpsertBranch(ctx, "main", "abc", true)

	rootID, err := db.CreateConversation(ctx, Conversation{
		Title: "pg_class", BranchID: branchID, Model: "mock", Provider: "mock",
	})
	if err != nil {
		t.Fatal(err)
	}
	t1, _ := db.SaveTurnWithIDs(ctx, SaveTurnInput{ConversationID: rootID, UserContent: "Q1 pg_class", AssistantContent: "A1 pg_class"})
	t2, _ := db.SaveTurnWithIDs(ctx, SaveTurnInput{ConversationID: rootID, UserContent: "Q2 vacuum", AssistantContent: "A2 vacuum"})
	_, _ = db.SaveTurnWithIDs(ctx, SaveTurnInput{ConversationID: rootID, UserContent: "Q3 later main", AssistantContent: "A3 later main"})
	_ = t1

	// Sub-chat branched from Q2 (must inherit Q1,A1,Q2,A2 and exclude Q3,A3).
	subID, err := db.CreateSubConversation(ctx, rootID, t2.UserMessageID, "Q2 vacuum", "vacuum deep dive", branchID, "mock", "mock")
	if err != nil {
		t.Fatal(err)
	}
	st1, _ := db.SaveTurnWithIDs(ctx, SaveTurnInput{ConversationID: subID, UserContent: "SQ1 frozen flag", AssistantContent: "SA1 frozen flag"})

	got, err := db.LoadMessagesWithInheritance(ctx, subID, 12)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 6 {
		t.Fatalf("sub-chat inherited len=%d, want 6 (Q1,A1,Q2,A2,SQ1,SA1): %+v", len(got), got)
	}
	for _, m := range got {
		if m.Content == "Q3 later main" || m.Content == "A3 later main" {
			t.Fatalf("sub-chat must not inherit turns after branch point: %+v", got)
		}
	}

	// Nested grandchild sub-chat branched from SQ1.
	grandID, err := db.CreateSubConversation(ctx, subID, st1.UserMessageID, "SQ1 frozen flag", "txid wraparound", branchID, "mock", "mock")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = db.SaveTurnWithIDs(ctx, SaveTurnInput{ConversationID: grandID, UserContent: "GQ1 wraparound", AssistantContent: "GA1 wraparound"})

	grandMsgs, err := db.LoadMessagesWithInheritance(ctx, grandID, 12)
	if err != nil {
		t.Fatal(err)
	}
	if len(grandMsgs) != 8 {
		t.Fatalf("grandchild inherited len=%d, want 8: %+v", len(grandMsgs), grandMsgs)
	}
	if grandMsgs[0].Content != "Q1 pg_class" || grandMsgs[len(grandMsgs)-1].Content != "GA1 wraparound" {
		t.Fatalf("unexpected grandchild chain bounds: first=%q last=%q", grandMsgs[0].Content, grandMsgs[len(grandMsgs)-1].Content)
	}

	ids, err := db.ListUserMessageIDs(ctx, rootID)
	if err != nil || len(ids) != 3 || ids[1] != t2.UserMessageID {
		t.Fatalf("ListUserMessageIDs = %+v, err=%v", ids, err)
	}
}

func TestGetMessageInfoAndDeleteTurn(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	branchID, _ := db.UpsertBranch(ctx, "main", "abc", true)
	convID, _ := db.CreateConversation(ctx, Conversation{Title: "info test", BranchID: branchID, Model: "mock", Provider: "mock"})
	t1, _ := db.SaveTurnWithIDs(ctx, SaveTurnInput{
		ConversationID: convID, UserContent: "first q", AssistantContent: "first a",
		AssistantModel: "m1", InTokens: 10, OutTokens: 5, LatencyMs: 42,
	})
	t2, _ := db.SaveTurnWithIDs(ctx, SaveTurnInput{
		ConversationID: convID, UserContent: "second q", AssistantContent: "second a",
		AssistantModel: "m2", InTokens: 20, OutTokens: 10, LatencyMs: 88,
	})
	_, _ = db.CreateSubConversation(ctx, convID, t1.UserMessageID, "first q", "sub1", branchID, "mock", "mock")

	info, err := db.GetMessageInfo(ctx, t1.UserMessageID)
	if err != nil {
		t.Fatalf("GetMessageInfo: %v", err)
	}
	if info.Model != "m1" || info.InTokens != 10 || info.OutTokens != 5 || info.LatencyMs != 42 || info.SubChats != 1 {
		t.Fatalf("unexpected MessageInfo: %+v", info)
	}

	if err := db.DeleteTurn(ctx, convID, t1.UserMessageID); err != nil {
		t.Fatalf("DeleteTurn: %v", err)
	}
	msgs, _ := db.ListMessages(ctx, convID)
	if len(msgs) != 2 || msgs[0].ID != t2.UserMessageID {
		t.Fatalf("expected only second turn remaining, got: %+v", msgs)
	}
	conv, _ := db.GetConversation(ctx, convID)
	if conv.TotalInTokens != 20 || conv.TotalOutTokens != 10 {
		t.Fatalf("expected totals decremented to 20/10, got %d/%d", conv.TotalInTokens, conv.TotalOutTokens)
	}
}

func TestChatMigrationV1ToV2(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "v1.db")
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	v1DDL := `
CREATE TABLE conversations (
    id TEXT PRIMARY KEY,
    title TEXT NOT NULL,
    branch_id TEXT,
    parent_conv_id TEXT,
    status TEXT NOT NULL DEFAULT 'active',
    model TEXT NOT NULL,
    provider TEXT NOT NULL,
    pinned INTEGER NOT NULL DEFAULT 0,
    total_in_tokens INTEGER NOT NULL DEFAULT 0,
    total_out_tokens INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);
INSERT INTO conversations(id, title, model, provider, created_at, updated_at)
VALUES('old-1', 'Existing chat', 'mock', 'mock', 1, 1);`
	if _, err := raw.Exec(v1DDL); err != nil {
		raw.Close()
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open v1 db: %v", err)
	}
	defer db.Close()

	c, err := db.GetConversation(context.Background(), "old-1")
	if err != nil {
		t.Fatalf("existing row lost after migration: %v", err)
	}
	if c.Title != "Existing chat" || c.AnchorExcerpt != "" || c.ParentMessageID != "" {
		t.Fatalf("unexpected migrated row: %+v", c)
	}
}

func TestChatNestedTreeIsolationAndDelete(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	branchID, _ := db.UpsertBranch(ctx, "main", "abc", true)

	mainID, err := db.CreateConversation(ctx, Conversation{
		Title: "Main", BranchID: branchID, Model: "mock", Provider: "mock",
	})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := db.SaveTurnWithIDs(ctx, SaveTurnInput{
		ConversationID: mainID, UserContent: "main question", AssistantContent: "main answer",
		AssistantModel: "mock", InTokens: 10, OutTokens: 5,
	})
	if err != nil {
		t.Fatal(err)
	}

	subAID, err := db.CreateSubConversation(ctx, mainID, turn.AssistantMessageID, "TarjanSCC", "SubA", branchID, "mock", "mock")
	if err != nil {
		t.Fatal(err)
	}
	_ = db.SaveTurn(ctx, SaveTurnInput{
		ConversationID: subAID, UserContent: "subA question", AssistantContent: "subA answer",
	})
	subA1ID, err := db.CreateSubConversation(ctx, subAID, "", "cycle", "SubA1", branchID, "mock", "mock")
	if err != nil {
		t.Fatal(err)
	}
	_ = db.SaveTurn(ctx, SaveTurnInput{
		ConversationID: subA1ID, UserContent: "subA1 question", AssistantContent: "subA1 answer",
	})
	subBID, err := db.CreateSubConversation(ctx, mainID, turn.AssistantMessageID, "Redis", "SubB", branchID, "mock", "mock")
	if err != nil {
		t.Fatal(err)
	}
	_ = db.SaveTurn(ctx, SaveTurnInput{
		ConversationID: subBID, UserContent: "subB question", AssistantContent: "subB answer",
	})

	// Breadcrumb order: [Main, SubA, SubA1]
	crumbs, err := db.GetBreadcrumb(ctx, subA1ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(crumbs) != 3 || crumbs[0].ID != mainID || crumbs[1].ID != subAID || crumbs[2].ID != subA1ID {
		t.Fatalf("breadcrumb = %+v", crumbs)
	}

	// Context isolation: SubA has only its own messages.
	subAMsgs, err := db.LoadRecentMessages(ctx, subAID, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(subAMsgs) != 2 || subAMsgs[0].ConversationID != subAID {
		t.Fatalf("SubA leaked messages: %+v", subAMsgs)
	}

	// Tree query loads cleanly without deadlock and preserves depth/counts.
	tree, err := db.ListConversationTree(ctx, mainID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 1 || len(tree[0].Children) != 2 || tree[0].MsgCount != 2 {
		t.Fatalf("tree = %+v", tree)
	}
	if len(tree[0].Children[0].Children) != 1 || tree[0].Children[0].Children[0].ID != subA1ID {
		t.Fatalf("grandchild missing: %+v", tree[0].Children[0])
	}

	// Recursive delete removes all 4 conversations and leaves zero FTS5 orphans.
	if err := db.DeleteConversationTree(ctx, mainID); err != nil {
		t.Fatalf("DeleteConversationTree: %v", err)
	}
	var convCount, msgCount, ftsCount int
	_ = db.SQL.QueryRow(`SELECT COUNT(*) FROM conversations`).Scan(&convCount)
	_ = db.SQL.QueryRow(`SELECT COUNT(*) FROM messages`).Scan(&msgCount)
	_ = db.SQL.QueryRow(`SELECT COUNT(*) FROM messages_fts`).Scan(&ftsCount)
	if convCount != 0 || msgCount != 0 || ftsCount != 0 {
		t.Fatalf("orphans after recursive delete: conv=%d msg=%d fts=%d", convCount, msgCount, ftsCount)
	}
}
