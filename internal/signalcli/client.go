// Package signalcli is a JSON-RPC 2.0 client for the signal-cli daemon
// (`signal-cli -a <number> daemon --tcp 127.0.0.1:<port>`): one JSON object
// per line over TCP.
//
// Design decisions:
//
//   - One connection per call. The daemon pushes "receive" notifications to
//     every connection that has subscribed; a short-lived connection that
//     never subscribes keeps this client out of the receive path entirely.
//     That only holds when the daemon runs with --receive-mode manual: in the
//     other modes signal-cli subscribes every new connection itself
//     (SignalJsonRpcDispatcherHandler.handleConnection), and messages fetched
//     for a connection that then closes are lost for this device. Notifications
//     that arrive anyway are skipped, never stored or returned.
//   - A method allow-list enforced here, not only in tests: the client refuses
//     any method that is not in [allowedMethods] before anything is sent. No
//     account-changing method is or may be on it (STANDARDS.md#never).
//   - The "account" parameter is not sent: the daemon runs in single-account
//     mode (started with -a), where signal-cli ignores it.
package signalcli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync/atomic"
	"time"
)

// DefaultTimeout bounds one call when the context has no earlier deadline.
const DefaultTimeout = 10 * time.Second

// maxLine is the longest response line accepted. A contact list of a few
// thousand entries is well under it.
const maxLine = 16 << 20

// allowedMethods is every JSON-RPC method this program may call. Adding one
// is a guardrail change: it needs the owner's approval and a test.
var allowedMethods = map[string]bool{
	"version":      true,
	"listContacts": true,
	"listGroups":   true,
}

// Errors the daemon reports with its own codes (signal-cli
// SignalJsonRpcCommandHandler).
var (
	ErrMethodNotAllowed = errors.New("method not allowed by signal-mcp")
	ErrUntrustedKey     = errors.New("a safety number has changed; verify it on the phone")
	ErrRateLimited      = errors.New("signal rate limit reached; wait before trying again")
	ErrCaptcha          = errors.New("signal asks for a captcha; solve it on the phone or wait")
)

// RPCError is an error object returned by the daemon.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *RPCError) Error() string {
	return fmt.Sprintf("signal-cli error %d: %s", e.Code, e.Message)
}

// Unwrap maps signal-cli's codes to the sentinel errors above.
func (e *RPCError) Unwrap() error {
	switch e.Code {
	case -4:
		return ErrUntrustedKey
	case -5:
		return ErrRateLimited
	case -6:
		return ErrCaptcha
	}
	return nil
}

// Client calls the signal-cli daemon. It is safe for concurrent use: every
// call has its own connection.
type Client struct {
	addr    string
	timeout time.Duration
	nextID  atomic.Int64
}

// New returns a client for the daemon at addr (host:port, loopback only;
// config validates that).
func New(addr string) *Client {
	return &Client{addr: addr, timeout: DefaultTimeout}
}

type request struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int64  `json:"id"`
	Method  string `json:"method"`
}

type response struct {
	ID     *int64          `json:"id"`
	Method string          `json:"method"`
	Result json.RawMessage `json:"result"`
	Error  *RPCError       `json:"error"`
}

// call sends one request and decodes the result into out.
func (c *Client) call(ctx context.Context, method string, out any) error {
	if !allowedMethods[method] {
		return fmt.Errorf("%s: %w", method, ErrMethodNotAllowed)
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", c.addr)
	if err != nil {
		return fmt.Errorf("connect to signal-cli at %s (is the daemon running?): %w", c.addr, err)
	}
	defer func() { _ = conn.Close() }() // one connection per call; nothing to flush
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl) // best effort; AfterFunc closes the conn anyway
	}

	id := c.nextID.Add(1)
	line, err := json.Marshal(request{JSONRPC: "2.0", ID: id, Method: method})
	if err != nil {
		return fmt.Errorf("%s: encode request: %w", method, err)
	}
	if _, err := conn.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("%s: send: %w", method, ctxErr(ctx, err))
	}

	if err := readResponse(conn, id, method, out); err != nil {
		return ctxErr(ctx, err)
	}
	return nil
}

// errNoAnswer is returned when the daemon closes the connection before
// answering.
var errNoAnswer = errors.New("signal-cli closed the connection without answering")

// readResponse reads lines from r until the response with id, skipping
// notifications, and decodes its result into out. Everything it reads comes
// from the daemon, and through it from other people, so it is fuzzed
// (FuzzReadResponse).
func readResponse(r io.Reader, id int64, method string, out any) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), maxLine)
	for sc.Scan() {
		var resp response
		if err := json.Unmarshal(sc.Bytes(), &resp); err != nil {
			return fmt.Errorf("%s: unreadable answer from signal-cli: %w", method, err)
		}
		if resp.ID == nil || *resp.ID != id {
			continue // a notification, or not ours: never stored or returned
		}
		if resp.Error != nil {
			return fmt.Errorf("%s: %w", method, resp.Error)
		}
		if out == nil {
			return nil
		}
		if err := json.Unmarshal(resp.Result, out); err != nil {
			return fmt.Errorf("%s: unexpected result shape (signal-cli version?): %w", method, err)
		}
		return nil
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("%s: read: %w", method, err)
	}
	return fmt.Errorf("%s: %w", method, errNoAnswer)
}

// ctxErr prefers the context's error (timeout, cancel) over the network
// error it caused by closing the connection. The connection's deadline is the
// context's, and its timer can fire before the context's own: then ctx.Err()
// is still nil and the read fails with os.ErrDeadlineExceeded, which is the
// same timeout.
func ctxErr(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return fmt.Errorf("%w: %w", context.DeadlineExceeded, err)
	}
	return err
}

// Version returns signal-cli's version string.
func (c *Client) Version(ctx context.Context) (string, error) {
	var out struct {
		Version string `json:"version"`
	}
	if err := c.call(ctx, "version", &out); err != nil {
		return "", err
	}
	return out.Version, nil
}

// Contact is an entry in the owner's contact list, as signal-cli reports it
// (JsonContact). Only the fields signal-mcp uses are decoded.
type Contact struct {
	Number    string `json:"number"`
	UUID      string `json:"uuid"`
	Username  string `json:"username"`
	Name      string `json:"name"`
	NickName  string `json:"nickName"`
	IsBlocked bool   `json:"isBlocked"`
	IsHidden  bool   `json:"isHidden"`
	Profile   *struct {
		GivenName  string `json:"givenName"`
		FamilyName string `json:"familyName"`
	} `json:"profile"`
}

// ProfileName is the name the contact set for themselves: written by them,
// so untrusted.
func (c Contact) ProfileName() string {
	if c.Profile == nil {
		return ""
	}
	switch {
	case c.Profile.GivenName == "":
		return c.Profile.FamilyName
	case c.Profile.FamilyName == "":
		return c.Profile.GivenName
	}
	return c.Profile.GivenName + " " + c.Profile.FamilyName
}

// Contacts returns the owner's contacts.
func (c *Client) Contacts(ctx context.Context) ([]Contact, error) {
	var out []Contact
	if err := c.call(ctx, "listContacts", &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Member is a group member.
type Member struct {
	Number string `json:"number"`
	UUID   string `json:"uuid"`
}

// Group is a group the owner's account knows (JsonGroup). Only the fields
// signal-mcp uses are decoded.
type Group struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	IsMember  bool     `json:"isMember"`
	IsBlocked bool     `json:"isBlocked"`
	Members   []Member `json:"members"`
}

// Groups returns the groups the owner's account knows.
func (c *Client) Groups(ctx context.Context) ([]Group, error) {
	var out []Group
	if err := c.call(ctx, "listGroups", &out); err != nil {
		return nil, err
	}
	return out, nil
}
