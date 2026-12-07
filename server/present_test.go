package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"shelley.exe.dev/db"
	"shelley.exe.dev/db/generated"
	"shelley.exe.dev/llm"
)

func TestParsePresent(t *testing.T) {
	for in, want := range map[string]string{"/present": "", " /present for the team ": "for the team", "/present\nx": "x"} {
		if got, ok := parsePresent(in); !ok || got != want {
			t.Errorf("parsePresent(%q) = %q, %v", in, got, ok)
		}
	}
	for _, in := range []string{"/presenter", "present", "say /present"} {
		if _, ok := parsePresent(in); ok {
			t.Errorf("parsePresent(%q) matched", in)
		}
	}
}

func postPresent(t *testing.T, server *Server, parentID, text string) (presenterJSON, int) {
	t.Helper()
	w := postBtwChat(t, server, parentID, ChatRequest{Message: text, Model: "predictable"})
	var out struct {
		Presenter presenterJSON `json:"presenter"`
	}
	if w.Code == http.StatusAccepted {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
	}
	return out.Presenter, w.Code
}

func TestPresenterStartsAndIsUpdated(t *testing.T) {
	server, database, held, parent := newBtwTest(t)
	ctx := t.Context()
	add := func(text string) {
		t.Helper()
		if _, err := database.CreateMessage(ctx, db.CreateMessageParams{
			ConversationID: parent.ConversationID, Type: db.MessageTypeUser, LLMData: llm.UserStringMessage(text),
		}); err != nil {
			t.Fatal(err)
		}
	}
	add("FINDING_ONE")

	presenter, code := postPresent(t, server, parent.ConversationID, "/present for the platform team")
	if code != http.StatusAccepted || presenter.ConversationID == "" {
		t.Fatalf("/present: %d %+v", code, presenter)
	}
	sent := func() string {
		t.Helper()
		rows, err := database.ListMessages(ctx, presenter.ConversationID)
		if err != nil {
			t.Fatal(err)
		}
		for i := len(rows) - 1; i >= 0; i-- {
			if rows[i].Type == string(db.MessageTypeUser) {
				m, err := convertToLLMMessage(rows[i])
				if err != nil {
					t.Fatal(err)
				}
				return m.Content[0].Text
			}
		}
		t.Fatal("the presenter was sent nothing")
		return ""
	}
	if !strings.Contains(sent(), "for the platform team") {
		t.Fatalf("brief: %q", sent())
	}
	call := held.waitCall(t, sent())
	if !requestHasText(call.request, "FINDING_ONE") || !requestHasText(call.request, btwFrozenReferenceBegin) ||
		!requestHasText(call.request, "shelley skill cat presenting") {
		t.Fatalf("the presenter was not given its source and brief: %#v", call.request)
	}
	if requestHasText(call.request, btwReaderRestrictionPrompt) {
		t.Fatal("the presenter got a BTW reader's restrictions")
	}
	names := map[string]bool{}
	for _, tool := range call.request.Tools {
		names[tool.Name] = true
	}
	if !names["bash"] || !names["patch"] || names["message_parent"] {
		t.Fatalf("presenter tools: %v", names)
	}
	releaseAndWaitIdle(t, server, presenter.ConversationID, call)

	// The parent is not held up by it, and it is listed as the presenter.
	child, err := server.presenterOf(ctx, parent.ConversationID)
	if err != nil || child == nil || child.ConversationID != presenter.ConversationID || !isDetachedChild(*child) {
		t.Fatalf("presenterOf: %+v %v", child, err)
	}

	// Nothing new and nothing said: refused.
	if _, code := postPresent(t, server, parent.ConversationID, "/present"); code != http.StatusBadRequest {
		t.Fatalf("empty update: %d", code)
	}

	// An update carries only what the parent added.
	add("FINDING_TWO")
	again, code := postPresent(t, server, parent.ConversationID, "/present lead with two")
	if code != http.StatusAccepted || again.ConversationID != presenter.ConversationID {
		t.Fatalf("update: %d %+v", code, again)
	}
	update := sent()
	call = held.waitCall(t, update)
	if !strings.Contains(update, "FINDING_TWO") || strings.Contains(update, "FINDING_ONE") || !strings.Contains(update, "lead with two") {
		t.Fatalf("update message: %q", update)
	}
	releaseAndWaitIdle(t, server, presenter.ConversationID, call)
	if _, code := postPresent(t, server, parent.ConversationID, "/present"); code != http.StatusBadRequest {
		t.Fatalf("second empty update: %d", code)
	}

	// An update whose turn breaks off is in the presenter's conversation
	// all the same: it is not sent twice, and a word from the user carries on.
	add("FINDING_THREE")
	if _, code := postPresent(t, server, parent.ConversationID, "/present"); code != http.StatusAccepted {
		t.Fatalf("third update: %d", code)
	}
	call = held.waitCall(t, sent())
	endAndWaitIdle(t, server, presenter.ConversationID, func() { call.Fail(errors.New("LLM credits exhausted")) })
	if _, code := postPresent(t, server, parent.ConversationID, "/present"); code != http.StatusBadRequest {
		t.Fatalf("empty update after a failure: %d", code)
	}
	if _, code := postPresent(t, server, parent.ConversationID, "/present carry on"); code != http.StatusAccepted {
		t.Fatalf("carry on: %d", code)
	}
	if again := sent(); strings.Contains(again, "FINDING_THREE") || !strings.Contains(again, "carry on") {
		t.Fatalf("carry on: %q", again)
	}
	releaseAndWaitIdle(t, server, presenter.ConversationID, held.waitCall(t, sent()))

	// A presenter cannot have one of its own.
	if _, code := postPresent(t, server, presenter.ConversationID, "/present x"); code != http.StatusBadRequest {
		t.Fatalf("nested: %d", code)
	}
}

func TestSpokenAfter(t *testing.T) {
	row := func(seq int64, kind db.MessageType, content ...llm.Content) generated.Message {
		data, err := json.Marshal(llm.Message{Content: content})
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		return generated.Message{SequenceID: seq, Type: string(kind), LlmData: &text}
	}
	say := llm.Content{Type: llm.ContentTypeText, Text: "words"}
	rows := []generated.Message{
		row(1, db.MessageTypeUser, say),
		row(2, db.MessageTypeAgent, say),
		row(3, db.MessageTypeUser, say),
		{SequenceID: 4, Type: "slug"},
		row(5, db.MessageTypeAgent, say, llm.Content{Type: llm.ContentTypeToolUse, ID: "t"}),
		row(6, db.MessageTypeUser, llm.Content{Type: llm.ContentTypeToolResult, ToolUseID: "t"}),
		row(7, db.MessageTypeAgent, say),
	}
	// One exchange with a tool call in it is two messages, not five rows.
	for after, want := range map[int64]int{0: 4, 2: 2, 3: 1, 7: 0} {
		got, err := spokenAfter(rows, after)
		if err != nil || got != want {
			t.Errorf("spokenAfter(rows, %d) = %d, %v; want %d", after, got, err, want)
		}
	}
}
