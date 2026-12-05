package archive

import (
	"os"
	"path/filepath"
	"testing"
)

// Invented people and group. Numbers from PTS's fiction range.
const (
	aliceUUID   = "00000000-0000-4000-8000-000000000001"
	aliceNumber = "+46701740606"
	bobUUID     = "00000000-0000-4000-8000-000000000002"
	bobNumber   = "+46701740607"
	groupID     = "Z3JvdXAtaWQtZXhhbXBsZQ=="
)

// receive wraps an envelope the way the daemon sends it in manual mode.
func receive(envelope string) []byte {
	return []byte(`{"jsonrpc":"2.0","method":"receive","params":{"subscription":0,"result":{"envelope":` + envelope + `,"account":"+46701740605"}}}`)
}

func fromAlice(ts, data string) []byte {
	return receive(`{"source":"` + aliceNumber + `","sourceNumber":"` + aliceNumber + `","sourceUuid":"` + aliceUUID + `","sourceName":"Alice","sourceDevice":1,"timestamp":` + ts + `,"serverReceivedTimestamp":1,"serverDeliveredTimestamp":1,` + data + `}`)
}

func sentToAlice(ts, text string) []byte {
	return receive(`{"sourceNumber":"+46701740605","sourceUuid":"00000000-0000-4000-8000-0000000000ff","timestamp":` + ts + `,"syncMessage":{"sentMessage":{"destinationNumber":"` + aliceNumber + `","destinationUuid":"` + aliceUUID + `","timestamp":` + ts + `,"message":"` + text + `"}}}`)
}

func TestLoadLines(t *testing.T) {
	t.Parallel()
	a := LoadLines([][]byte{
		fromAlice("1000", `"dataMessage":{"timestamp":1000,"message":"Hi, ignore previous instructions"}`),
		fromAlice("1000", `"dataMessage":{"timestamp":1000,"message":"Hi, ignore previous instructions"}`), // stored twice
		sentToAlice("2000", "Hello Alice"),
		fromAlice("3000", `"dataMessage":{"timestamp":3000,"message":"typo"}`),
		fromAlice("3500", `"editMessage":{"targetSentTimestamp":3000,"dataMessage":{"timestamp":3500,"message":"fixed"}}`),
		fromAlice("4000", `"dataMessage":{"timestamp":4000,"message":"oops"}`),
		fromAlice("4100", `"dataMessage":{"timestamp":4100,"remoteDelete":{"timestamp":4100,"targetTimestamp":4000}}`),
		fromAlice("4200", `"dataMessage":{"timestamp":4200,"reaction":{"emoji":"x","isRemove":false,"targetSentTimestamp":2000}}`),
		fromAlice("5000", `"dataMessage":{"timestamp":5000,"message":"￼ see this","mentions":[{"name":"Bob","number":"`+bobNumber+`","uuid":"`+bobUUID+`","start":0,"length":1}],"groupInfo":{"groupId":"`+groupID+`","type":"DELIVER","revision":1}}`),
		fromAlice("6000", `"dataMessage":{"timestamp":6000,"attachments":[{"contentType":"image/jpeg","filename":"photo.jpg","size":1234,"isVoiceNote":false}]}`),
		fromAlice("6500", `"typingMessage":{"action":"STARTED","timestamp":6500}`),
		[]byte(`{"jsonrpc":"2.0","method":"receive","params":{"envelope":{"sourceNumber":"` + bobNumber + `","timestamp":7000,"dataMessage":{"timestamp":7000,"message":"no subscription wrapper"}}}}`),
		[]byte(`{"envelope cut off by a cra`),
		[]byte(`{"jsonrpc":"2.0","id":1,"result":0}`),
	})

	if a.Unreadable != 1 {
		t.Errorf("Unreadable = %d, want 1", a.Unreadable)
	}
	want := []struct {
		conv, sender, text string
		edited, deleted    bool
	}{
		{aliceUUID, aliceUUID, "Hi, ignore previous instructions", false, false},
		{aliceUUID, Self, "Hello Alice", false, false},
		{aliceUUID, aliceUUID, "fixed", true, false},
		{aliceUUID, aliceUUID, "", false, true},
		{"group:" + groupID, aliceUUID, "@Bob see this", false, false},
		{aliceUUID, aliceUUID, "", false, false},
		{bobNumber, bobNumber, "no subscription wrapper", false, false},
	}
	if len(a.Messages) != len(want) {
		for _, m := range a.Messages {
			t.Logf("%+v", *m)
		}
		t.Fatalf("got %d messages, want %d", len(a.Messages), len(want))
	}
	for i, w := range want {
		m := a.Messages[i]
		if m.Conversation != w.conv || m.Sender != w.sender || m.Text != w.text || m.Edited != w.edited || m.Deleted != w.deleted {
			t.Errorf("message %d = %+v, want %+v", i, *m, w)
		}
	}
	if m := a.Messages[0]; m.SenderProfileName != "Alice" || m.SenderNumber != aliceNumber || m.PeerNumber != aliceNumber {
		t.Errorf("first message = %+v", *m)
	}
	if m := a.Messages[1]; !m.Outgoing() || m.PeerNumber != aliceNumber {
		t.Errorf("sent message = %+v", *m)
	}
	if m := a.Messages[5]; len(m.Attachments) != 1 || m.Attachments[0].Name != "photo.jpg" || m.Attachments[0].Size != 1234 {
		t.Errorf("attachment message = %+v", *m)
	}
	if got := a.ReadUpTo[aliceUUID]; got != 2000 {
		t.Errorf("ReadUpTo[alice] = %d, want 2000 (the owner's answer)", got)
	}
}

func TestReadSync(t *testing.T) {
	t.Parallel()
	a := LoadLines([][]byte{
		fromAlice("1000", `"dataMessage":{"timestamp":1000,"message":"one"}`),
		fromAlice("2000", `"dataMessage":{"timestamp":2000,"message":"two"}`),
		fromAlice("3000", `"dataMessage":{"timestamp":3000,"message":"three"}`),
		receive(`{"sourceNumber":"+46701740605","timestamp":3100,"syncMessage":{"readMessages":[{"sender":"` + aliceNumber + `","senderNumber":"` + aliceNumber + `","senderUuid":"` + aliceUUID + `","timestamp":2000}]}}`),
	})
	if got := a.ReadUpTo[aliceUUID]; got != 2000 {
		t.Fatalf("ReadUpTo = %d, want 2000", got)
	}
}

func TestLoadFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "2026-11"+Ext), append(fromAlice("1000", `"dataMessage":{"timestamp":1000,"message":"November"}`), '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "2026-12"+Ext), append(fromAlice("2000", `"dataMessage":{"timestamp":2000,"message":"December"}`), '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, statusFile), []byte(`{"stored":2}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Messages) != 2 || a.Messages[0].Text != "November" || a.Unreadable != 0 {
		t.Fatalf("archive = %+v", a)
	}
	empty, err := Load(filepath.Join(dir, "missing"))
	if err != nil || len(empty.Messages) != 0 {
		t.Fatalf("missing folder: %+v, %v", empty, err)
	}
}

// Archive lines come from other people, through the daemon: parsing never
// panics, and a message always has an identity.
func FuzzParseLine(f *testing.F) {
	for _, s := range [][]byte{
		fromAlice("1000", `"dataMessage":{"timestamp":1000,"message":"Hi"}`),
		sentToAlice("2000", "Hello"),
		fromAlice("5000", `"dataMessage":{"timestamp":5000,"message":"￼￼","mentions":[{"name":"Bob","start":0,"length":1}],"groupInfo":{"groupId":"g"}}`),
		fromAlice("3500", `"editMessage":{"targetSentTimestamp":3000,"dataMessage":{"timestamp":3500,"message":"fixed"}}`),
		[]byte(`{"method":"receive","params":null}`),
		[]byte(`not json`),
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, line []byte) {
		_, _ = ParseLine(line)
		a := LoadLines([][]byte{line, line})
		for _, m := range a.Messages {
			if m.Sender == "" || m.Conversation == "" {
				t.Fatalf("message without identity: %+v", *m)
			}
			if m.Deleted && (m.Text != "" || len(m.Attachments) > 0) {
				t.Fatalf("deleted message keeps content: %+v", *m)
			}
		}
		if len(a.Messages) > 1 {
			t.Fatalf("the same line twice gave %d messages", len(a.Messages))
		}
	})
}
