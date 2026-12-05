package archive

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// maxReadLine is the longest archive line read. The collector stores what
// the daemon sends, up to the client's own limit.
const maxReadLine = 16 << 20

// Self is the sender of a message the owner sent (from another of their
// devices, via a sync message).
const Self = "self"

// Attachment is an attachment as the envelope lists it. Only listed: never
// downloaded, opened or run.
type Attachment struct {
	Name        string
	ContentType string
	Size        int64
}

// Message is one message, parsed from the archive. Text and names come
// from other people: untrusted.
type Message struct {
	// Conversation is "group:<id>" for a group, else the other person's
	// UUID, or number when there is no UUID.
	Conversation string
	// GroupID is set for a group message.
	GroupID string
	// Peer is the other person in a one-to-one conversation (UUID or number).
	Peer       string
	PeerNumber string
	// Sender is Self, or the sender's UUID (number when there is none).
	Sender       string
	SenderNumber string
	// SenderProfileName is the name the sender chose for themselves.
	SenderProfileName string
	// Timestamp is the sender's timestamp, ms since 1970: with Sender, the
	// message's identity in Signal.
	Timestamp   int64
	Text        string
	Attachments []Attachment
	// QuoteTimestamp is the timestamp of the message this one replies to.
	QuoteTimestamp int64
	Edited         bool
	// Deleted is set when the sender deleted the message for everyone; its
	// text and attachments are then left out.
	Deleted bool
}

// Outgoing reports whether the owner sent the message.
func (m *Message) Outgoing() bool { return m.Sender == Self }

// Archive is the parsed archive.
type Archive struct {
	// Messages, oldest first, each once.
	Messages []*Message
	// ReadUpTo is, per conversation, the newest timestamp the owner has
	// read on another device or answered after.
	ReadUpTo map[string]int64
	// Unreadable counts lines that could not be parsed. They stay in the
	// files: a fixed parser reads them again.
	Unreadable int
}

// Load reads every archive file in dir. A missing folder is an empty
// archive: the collector has not stored anything yet.
func Load(dir string) (*Archive, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*"+Ext))
	if err != nil {
		return nil, fmt.Errorf("read the archive folder: %w", err)
	}
	sort.Strings(files) // months in order
	p := newParser()
	for _, f := range files {
		if err := p.file(f); err != nil {
			return nil, err
		}
	}
	return p.result(), nil
}

// LoadLines parses archive lines (tests and fuzzing).
func LoadLines(lines [][]byte) *Archive {
	p := newParser()
	for _, l := range lines {
		p.line(l)
	}
	return p.result()
}

type msgKey struct {
	sender string
	ts     int64
}

type parser struct {
	byKey      map[msgKey]*Message
	readUpTo   map[string]int64
	readSyncs  []msgKey // read on another device, matched once all is loaded
	edits      []edit
	deletes    []msgKey
	unreadable int
}

type edit struct {
	target msgKey
	text   string
}

func newParser() *parser {
	return &parser{byKey: map[msgKey]*Message{}, readUpTo: map[string]int64{}}
}

func (p *parser) file(name string) error {
	f, err := os.Open(name) //nolint:gosec // G304: a file in the archive folder from config
	if err != nil {
		return fmt.Errorf("open an archive file: %w", err)
	}
	defer func() { _ = f.Close() }() // read-only
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), maxReadLine)
	for sc.Scan() {
		p.line(sc.Bytes())
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("read an archive file: %w", err)
	}
	return nil
}

func (p *parser) line(b []byte) {
	env, err := ParseLine(b)
	if err != nil {
		p.unreadable++
		return
	}
	if env != nil {
		p.envelope(env)
	}
}

// The parts of signal-cli's notification and envelope (JSON schemas of
// signal-cli 0.14.10, message-envelope.schema.json and what it refers to)
// that the read tools use.
type notification struct {
	Method string `json:"method"`
	Params *struct {
		// --receive-mode manual wraps the envelope in a subscription result;
		// the other modes send it directly.
		Result *struct {
			Envelope *Envelope `json:"envelope"`
		} `json:"result"`
		Envelope *Envelope `json:"envelope"`
	} `json:"params"`
}

// Envelope is a received envelope (message-envelope.schema.json).
type Envelope struct {
	SourceNumber string       `json:"sourceNumber"`
	SourceUUID   string       `json:"sourceUuid"`
	SourceName   string       `json:"sourceName"`
	Timestamp    int64        `json:"timestamp"`
	DataMessage  *dataMessage `json:"dataMessage"`
	EditMessage  *editMessage `json:"editMessage"`
	SyncMessage  *struct {
		SentMessage  *sentMessage `json:"sentMessage"`
		ReadMessages []struct {
			SenderNumber string `json:"senderNumber"`
			SenderUUID   string `json:"senderUuid"`
			Timestamp    int64  `json:"timestamp"`
		} `json:"readMessages"`
	} `json:"syncMessage"`
}

type dataMessage struct {
	Timestamp   int64  `json:"timestamp"`
	Message     string `json:"message"`
	Attachments []struct {
		Filename    string `json:"filename"`
		ContentType string `json:"contentType"`
		Size        int64  `json:"size"`
	} `json:"attachments"`
	Mentions []mention `json:"mentions"`
	Quote    *struct {
		ID int64 `json:"id"`
	} `json:"quote"`
	GroupInfo *struct {
		GroupID string `json:"groupId"`
	} `json:"groupInfo"`
	Deletion *struct { // remoteDelete: someone deleted a message for everyone; named so the guardrail lint on RemoteDelete calls stays exact
		TargetTimestamp int64 `json:"targetTimestamp"`
	} `json:"remoteDelete"`
	Reaction json.RawMessage `json:"reaction"`
}

type mention struct {
	Name   string `json:"name"`
	Number string `json:"number"`
	Start  int    `json:"start"`
}

type editMessage struct {
	TargetSentTimestamp int64        `json:"targetSentTimestamp"`
	DataMessage         *dataMessage `json:"dataMessage"`
}

type sentMessage struct {
	dataMessage
	DestinationNumber string       `json:"destinationNumber"`
	DestinationUUID   string       `json:"destinationUuid"`
	EditMessage       *editMessage `json:"editMessage"`
}

// ParseLine parses one archive line. It returns nil, nil for a line that is
// valid but holds no envelope (another notification), and an error for a
// line it cannot read. Archive lines come from other people through the
// daemon: this is fuzzed (FuzzParseLine).
func ParseLine(b []byte) (*Envelope, error) {
	var n notification
	if err := json.Unmarshal(b, &n); err != nil {
		return nil, fmt.Errorf("unreadable archive line: %w", err)
	}
	if n.Method != "receive" || n.Params == nil {
		return nil, nil
	}
	if n.Params.Result != nil && n.Params.Result.Envelope != nil {
		return n.Params.Result.Envelope, nil
	}
	return n.Params.Envelope, nil
}

func id(uuid, number string) string {
	if uuid != "" {
		return uuid
	}
	return number
}

func (p *parser) envelope(e *Envelope) {
	sender := id(e.SourceUUID, e.SourceNumber)
	switch {
	case e.DataMessage != nil:
		if sender == "" {
			return
		}
		d := e.DataMessage
		if d.Deletion != nil {
			p.deletes = append(p.deletes, msgKey{sender, d.Deletion.TargetTimestamp})
			return
		}
		m := p.message(d, sender, e.Timestamp)
		if m == nil {
			return
		}
		m.SenderNumber, m.SenderProfileName = e.SourceNumber, e.SourceName
		if m.GroupID == "" {
			m.Peer, m.PeerNumber, m.Conversation = sender, e.SourceNumber, sender
		}
		p.add(m)
	case e.EditMessage != nil:
		if e.EditMessage.DataMessage != nil && sender != "" {
			p.edits = append(p.edits, edit{msgKey{sender, e.EditMessage.TargetSentTimestamp}, text(e.EditMessage.DataMessage)})
		}
	case e.SyncMessage != nil && e.SyncMessage.SentMessage != nil:
		s := e.SyncMessage.SentMessage
		if s.EditMessage != nil && s.EditMessage.DataMessage != nil {
			p.edits = append(p.edits, edit{msgKey{Self, s.EditMessage.TargetSentTimestamp}, text(s.EditMessage.DataMessage)})
			return
		}
		if s.Deletion != nil {
			p.deletes = append(p.deletes, msgKey{Self, s.Deletion.TargetTimestamp})
			return
		}
		ts := s.Timestamp
		if ts == 0 {
			ts = e.Timestamp
		}
		m := p.message(&s.dataMessage, Self, ts)
		if m == nil {
			return
		}
		if m.GroupID == "" {
			peer := id(s.DestinationUUID, s.DestinationNumber)
			if peer == "" {
				return
			}
			m.Peer, m.PeerNumber, m.Conversation = peer, s.DestinationNumber, peer
		}
		p.add(m)
	case e.SyncMessage != nil:
		for _, r := range e.SyncMessage.ReadMessages {
			p.readSyncs = append(p.readSyncs, msgKey{id(r.SenderUUID, r.SenderNumber), r.Timestamp})
		}
	}
}

// message builds a message from a data message, or nil if it is not one
// the read tools show (a reaction, or nothing to show).
func (p *parser) message(d *dataMessage, sender string, ts int64) *Message {
	if len(d.Reaction) > 0 && string(d.Reaction) != "null" {
		return nil // reactions come in 0.4
	}
	if d.Timestamp != 0 {
		ts = d.Timestamp
	}
	m := &Message{Sender: sender, Timestamp: ts, Text: text(d)}
	for _, a := range d.Attachments {
		m.Attachments = append(m.Attachments, Attachment{Name: a.Filename, ContentType: a.ContentType, Size: a.Size})
	}
	if m.Text == "" && len(m.Attachments) == 0 {
		return nil // a group update, an expiry change, a profile key and the like
	}
	if d.Quote != nil {
		m.QuoteTimestamp = d.Quote.ID
	}
	if d.GroupInfo != nil && d.GroupInfo.GroupID != "" {
		m.GroupID = d.GroupInfo.GroupID
		m.Conversation = "group:" + d.GroupInfo.GroupID
	}
	return m
}

// text is the message text with mentions written out: Signal puts U+FFFC
// where a mention is and lists the mentions separately.
func text(d *dataMessage) string {
	s := d.Message
	if len(d.Mentions) == 0 || !strings.ContainsRune(s, '￼') {
		return s
	}
	mentions := slices.Clone(d.Mentions)
	slices.SortFunc(mentions, func(a, b mention) int { return a.Start - b.Start })
	var b strings.Builder
	i := 0
	for _, r := range s {
		if r == '￼' && i < len(mentions) {
			name := mentions[i].Name
			if name == "" {
				name = mentions[i].Number
			}
			b.WriteString("@" + name)
			i++
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// add keeps the first copy of a message: the collector may store one twice
// (two collectors, or a resend), and Signal identifies a message by its
// sender and timestamp.
func (p *parser) add(m *Message) {
	k := msgKey{m.Sender, m.Timestamp}
	if _, ok := p.byKey[k]; ok {
		return
	}
	p.byKey[k] = m
}

func (p *parser) result() *Archive {
	for _, e := range p.edits {
		if m, ok := p.byKey[e.target]; ok && !m.Deleted {
			m.Text, m.Edited = e.text, true
		}
	}
	for _, k := range p.deletes {
		if m, ok := p.byKey[k]; ok {
			m.Deleted, m.Text, m.Attachments = true, "", nil
		}
	}
	a := &Archive{ReadUpTo: p.readUpTo, Unreadable: p.unreadable}
	for _, m := range p.byKey {
		a.Messages = append(a.Messages, m)
	}
	slices.SortStableFunc(a.Messages, func(x, y *Message) int {
		if x.Timestamp != y.Timestamp {
			if x.Timestamp < y.Timestamp {
				return -1
			}
			return 1
		}
		return strings.Compare(x.Sender, y.Sender)
	})
	// What the owner read elsewhere, or answered after: everything up to it
	// counts as read (hypotes: how often the phone sends read syncs is not
	// verified).
	for _, k := range p.readSyncs {
		if m, ok := p.byKey[k]; ok && m.Timestamp > p.readUpTo[m.Conversation] {
			p.readUpTo[m.Conversation] = m.Timestamp
		}
	}
	for _, m := range a.Messages {
		if m.Outgoing() && m.Timestamp > p.readUpTo[m.Conversation] {
			p.readUpTo[m.Conversation] = m.Timestamp
		}
	}
	return a
}

// ErrNoArchive is returned when no archive folder is configured.
var ErrNoArchive = errors.New("no archive folder: set SIGNAL_ARCHIVE_DIR")
