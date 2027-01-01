package google

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"html"
	"io"
	"mime"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/kongken/mono/internal/mail/provider"
	"golang.org/x/net/html/charset"
)

// scopeGmailRead is the only scope mail is read with. It cannot send, mark, move or delete.
const scopeGmailRead = "https://www.googleapis.com/auth/gmail.readonly"

var _ provider.Reader = (*Client)(nil)

const (
	// maxBody bounds one readable body, maxBodies all bodies of a conversation: the answer has to
	// fit into one internal gRPC message.
	maxBody   = 2 << 20
	maxBodies = 8 << 20
	// maxThread bounds what is read from Google for one conversation.
	maxThread = 48 << 20
	// listConcurrency bounds the parallel lookups behind a page of conversations.
	listConcurrency = 6
)

// read sends a GET to the mailbox of a, acting as its owner.
func (c *Client) read(ctx context.Context, a provider.Account, op, path string, query url.Values, out any) error {
	g, err := c.authorize(ctx, a.Email)
	if err != nil {
		return err
	}
	return c.readUnder(ctx, g, a, op, path, query, out)
}

// readUnder is read for an operation of several calls, which needs one grant for all of them.
func (c *Client) readUnder(ctx context.Context, g grant, a provider.Account, op, path string, query url.Values, out any) error {
	return c.send(ctx, g, call{op: op, method: http.MethodGet, scope: scopeGmailRead, subject: a.Email, url: c.gmailURL(path, query), out: out})
}

func (c *Client) gmailURL(path string, query url.Values) string {
	return c.endpoints.Gmail + "/users/me/" + path + "?" + query.Encode()
}

// systemLabels are Gmail's own labels worth showing, in the order to show them.
var systemLabels = []string{"INBOX", "STARRED", "IMPORTANT", "SENT", "DRAFT", "SPAM", "TRASH"}

func (c *Client) ListLabels(ctx context.Context, a provider.Account) ([]provider.Label, error) {
	var res struct {
		Labels []struct {
			ID         string `json:"id"`
			Name       string `json:"name"`
			Type       string `json:"type"`
			Visibility string `json:"labelListVisibility"`
		} `json:"labels"`
	}
	if err := c.read(ctx, a, "labels.list", "labels", nil, &res); err != nil {
		return nil, err
	}
	present := map[string]bool{}
	var own []provider.Label
	for _, l := range res.Labels {
		if l.Type == "user" {
			if l.Visibility != "labelHide" {
				own = append(own, provider.Label{ID: l.ID, Name: l.Name})
			}
			continue
		}
		present[l.ID] = true
	}
	var out []provider.Label
	for _, id := range systemLabels {
		if present[id] {
			out = append(out, provider.Label{ID: id, Name: id, System: true})
		}
	}
	return append(out, own...), nil
}

type gmailHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type gmailPart struct {
	PartID   string        `json:"partId"`
	MimeType string        `json:"mimeType"`
	Filename string        `json:"filename"`
	Headers  []gmailHeader `json:"headers"`
	Body     struct {
		AttachmentID string `json:"attachmentId"`
		Size         int64  `json:"size"`
		Data         string `json:"data"`
	} `json:"body"`
	Parts []gmailPart `json:"parts"`
}

type gmailMessage struct {
	ID           string    `json:"id"`
	LabelIDs     []string  `json:"labelIds"`
	Snippet      string    `json:"snippet"`
	InternalDate string    `json:"internalDate"`
	Payload      gmailPart `json:"payload"`
}

func (p gmailPart) header(name string) string {
	for _, h := range p.Headers {
		if strings.EqualFold(h.Name, name) {
			return h.Value
		}
	}
	return ""
}

func (m gmailMessage) unread() bool {
	for _, l := range m.LabelIDs {
		if l == "UNREAD" {
			return true
		}
	}
	return false
}

func (m gmailMessage) date() time.Time {
	ms, err := strconv.ParseInt(m.InternalDate, 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.UnixMilli(ms).UTC()
}

var words = mime.WordDecoder{CharsetReader: func(label string, in io.Reader) (io.Reader, error) { return charset.NewReaderLabel(label, in) }}

func decodeHeader(v string) string {
	if d, err := words.DecodeHeader(v); err == nil {
		v = d
	}
	return strings.ToValidUTF8(v, "\uFFFD")
}

func addresses(v string) []provider.Address {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	parser := mail.AddressParser{WordDecoder: &words}
	list, err := parser.ParseList(v)
	if err != nil {
		// Not every sender writes valid headers; show what is there.
		return []provider.Address{{Name: decodeHeader(v)}}
	}
	out := make([]provider.Address, len(list))
	for i, a := range list {
		out[i] = provider.Address{Name: strings.ToValidUTF8(a.Name, "\uFFFD"), Email: strings.ToValidUTF8(a.Address, "\uFFFD")}
	}
	return out
}

func sender(v string) string {
	if a := addresses(v); len(a) > 0 {
		if a[0].Name != "" {
			return a[0].Name
		}
		return a[0].Email
	}
	return ""
}

func (c *Client) ListThreads(ctx context.Context, a provider.Account, q provider.ThreadQuery) ([]provider.ThreadSummary, string, error) {
	g, err := c.authorize(ctx, a.Email)
	if err != nil {
		return nil, "", err
	}
	query := url.Values{"maxResults": {strconv.Itoa(q.PageSize)}, "fields": {"threads(id),nextPageToken"}}
	if q.LabelID != "" {
		query.Set("labelIds", q.LabelID)
		if q.LabelID == "SPAM" || q.LabelID == "TRASH" {
			query.Set("includeSpamTrash", "true")
		}
	}
	if q.Query != "" {
		query.Set("q", q.Query)
	}
	if q.PageToken != "" {
		query.Set("pageToken", q.PageToken)
	}
	var page struct {
		Threads []struct {
			ID string `json:"id"`
		} `json:"threads"`
		Next string `json:"nextPageToken"`
	}
	if err = c.readUnder(ctx, g, a, "threads.list", "threads", query, &page); err != nil {
		return nil, "", err
	}
	// The list holds IDs only; what a line shows is looked up per conversation.
	found := make([]*provider.ThreadSummary, len(page.Threads))
	errs := make([]error, len(page.Threads))
	slots := make(chan struct{}, listConcurrency)
	var wg sync.WaitGroup
	for i, t := range page.Threads {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			found[i], errs[i] = c.summary(ctx, g, a, t.ID)
		})
	}
	wg.Wait()
	var out []provider.ThreadSummary
	for i, s := range found {
		switch {
		case errors.Is(errs[i], provider.ErrNotFound): // deleted meanwhile
		case errs[i] != nil:
			return nil, "", errs[i]
		case s != nil:
			out = append(out, *s)
		}
	}
	return out, page.Next, nil
}

func (c *Client) summary(ctx context.Context, g grant, a provider.Account, id string) (*provider.ThreadSummary, error) {
	var t struct {
		Messages []gmailMessage `json:"messages"`
	}
	err := c.readUnder(ctx, g, a, "threads.get", "threads/"+seg(id), url.Values{
		"format": {"metadata"}, "metadataHeaders": {"Subject", "From"}, "fields": {"messages(labelIds,snippet,internalDate,payload(headers))"},
	}, &t)
	if err != nil || len(t.Messages) == 0 {
		return nil, err
	}
	last := t.Messages[len(t.Messages)-1]
	s := &provider.ThreadSummary{ID: id, Subject: decodeHeader(t.Messages[0].Payload.header("Subject")), Snippet: html.UnescapeString(last.Snippet), Date: last.date(), Messages: len(t.Messages)}
	seen := map[string]bool{}
	for _, m := range t.Messages {
		s.Unread = s.Unread || m.unread()
		if from := sender(m.Payload.header("From")); from != "" && !seen[from] {
			seen[from] = true
			s.Senders = append(s.Senders, from)
		}
	}
	return s, nil
}

func (c *Client) GetThread(ctx context.Context, a provider.Account, id string) (provider.Thread, error) {
	g, err := c.authorize(ctx, a.Email)
	if err != nil {
		return provider.Thread{}, err
	}
	var t struct {
		ID       string         `json:"id"`
		Messages []gmailMessage `json:"messages"`
	}
	err = c.send(ctx, g, call{op: "threads.get", method: http.MethodGet, scope: scopeGmailRead, subject: a.Email, limit: maxThread, out: &t,
		url: c.gmailURL("threads/"+seg(id), url.Values{"format": {"full"}, "fields": {"id,messages(id,labelIds,internalDate,payload)"}})})
	if err != nil {
		return provider.Thread{}, err
	}
	out := provider.Thread{ID: t.ID}
	budget := maxBodies
	for i, m := range t.Messages {
		p := m.Payload
		msg := provider.Message{ID: m.ID, To: addresses(p.header("To")), Cc: addresses(p.header("Cc")), Date: m.date(), Subject: decodeHeader(p.header("Subject")), Unread: m.unread()}
		if from := addresses(p.header("From")); len(from) > 0 {
			msg.From = from[0]
		}
		collect(p, &msg, &budget)
		if i == 0 {
			out.Subject = msg.Subject
		}
		out.Messages = append(out.Messages, msg)
	}
	return out, nil
}

// collect walks the parts of a message: the first plain and HTML bodies are read, everything with
// a file name or stored apart is an attachment.
func collect(p gmailPart, m *provider.Message, budget *int) {
	inline := p.Filename == "" && p.Body.AttachmentID == ""
	switch {
	case strings.HasPrefix(p.MimeType, "multipart/"):
	case inline && p.MimeType == "text/plain" && m.Text == "":
		m.Text = readBody(p, m, budget)
	case inline && p.MimeType == "text/html" && m.HTML == "":
		m.HTML = readBody(p, m, budget)
	case p.Filename == "" && strings.HasPrefix(p.MimeType, "text/") && p.Body.AttachmentID != "":
		// Gmail stores very large bodies apart.
		m.Truncated = true
	case !inline:
		m.Attachments = append(m.Attachments, provider.Attachment{ID: p.PartID, Filename: attachmentName(p), ContentType: p.MimeType, Size: p.Body.Size})
	}
	for _, child := range p.Parts {
		collect(child, m, budget)
	}
}

func attachmentName(p gmailPart) string {
	if name := decodeHeader(p.Filename); name != "" {
		return name
	}
	if p.MimeType == "message/rfc822" {
		return "message.eml"
	}
	return "attachment"
}

func readBody(p gmailPart, m *provider.Message, budget *int) string {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(p.Body.Data, "="))
	if err != nil || len(raw) > maxBody || len(raw) > *budget {
		m.Truncated = true
		return ""
	}
	_, params, _ := mime.ParseMediaType(p.header("Content-Type"))
	text := toUTF8(raw, params["charset"])
	if len(text) > *budget {
		m.Truncated = true
		return ""
	}
	*budget -= len(text)
	return text
}

// toUTF8 decodes a body in its declared charset, unless it is UTF-8 already.
func toUTF8(raw []byte, label string) string {
	stateful := strings.HasPrefix(strings.ToLower(label), "iso-2022") && strings.ContainsRune(string(raw), 0x1b)
	if label != "" && (stateful || !utf8.Valid(raw)) {
		if r, err := charset.NewReaderLabel(label, strings.NewReader(string(raw))); err == nil {
			if b, err := io.ReadAll(r); err == nil {
				raw = b
			}
		}
	}
	return strings.ToValidUTF8(string(raw), "\uFFFD")
}

func findPart(p gmailPart, id string) *gmailPart {
	if p.PartID == id && !strings.HasPrefix(p.MimeType, "multipart/") {
		return &p
	}
	for _, child := range p.Parts {
		if found := findPart(child, id); found != nil {
			return found
		}
	}
	return nil
}

func (c *Client) OpenAttachment(ctx context.Context, a provider.Account, messageID, attachmentID string) (string, io.ReadCloser, error) {
	g, err := c.authorize(ctx, a.Email)
	if err != nil {
		return "", nil, err
	}
	var m gmailMessage
	err = c.send(ctx, g, call{op: "messages.get", method: http.MethodGet, scope: scopeGmailRead, subject: a.Email, limit: maxThread, out: &m,
		url: c.gmailURL("messages/"+seg(messageID), url.Values{"format": {"full"}, "fields": {"payload"}})})
	if err != nil {
		return "", nil, err
	}
	p := findPart(m.Payload, attachmentID)
	if p == nil || (p.Filename == "" && p.Body.AttachmentID == "") {
		return "", nil, &Error{Op: "messages.attachments.get", Status: http.StatusNotFound, Reason: "no_such_part", kind: provider.ErrNotFound}
	}
	if p.Body.Size > provider.MaxContent {
		return "", nil, &Error{Op: "messages.attachments.get", Reason: "over_limit", kind: provider.ErrTooLarge}
	}
	if p.Body.AttachmentID == "" {
		return attachmentName(*p), newContent(io.NopCloser(strings.NewReader(`{"data":"`+p.Body.Data+`"}`)), "data"), nil
	}
	body, err := c.content(ctx, g, a, "messages.attachments.get", "messages/"+seg(messageID)+"/attachments/"+seg(p.Body.AttachmentID), "data", nil)
	return attachmentName(*p), body, err
}

func (c *Client) OpenMessage(ctx context.Context, a provider.Account, messageID string) (io.ReadCloser, error) {
	g, err := c.authorize(ctx, a.Email)
	if err != nil {
		return nil, err
	}
	var m struct {
		Size int64 `json:"sizeEstimate"`
	}
	path := "messages/" + seg(messageID)
	if err = c.read(ctx, a, "messages.get", path, url.Values{"format": {"minimal"}, "fields": {"sizeEstimate"}}, &m); err != nil {
		return nil, err
	}
	if m.Size > provider.MaxContent {
		return nil, &Error{Op: "messages.get", Reason: "over_limit", kind: provider.ErrTooLarge}
	}
	return c.content(ctx, g, a, "messages.get", path, "raw", url.Values{"format": {"raw"}})
}

// content opens a call whose answer is one JSON object holding base64url content in field.
func (c *Client) content(ctx context.Context, g grant, a provider.Account, op, path, field string, query url.Values) (io.ReadCloser, error) {
	if query == nil {
		query = url.Values{}
	}
	query.Set("fields", field)
	res, err := c.open(ctx, g, call{op: op, method: http.MethodGet, scope: scopeGmailRead, subject: a.Email, url: c.gmailURL(path, query), stream: true})
	if err != nil {
		return nil, err
	}
	return newContent(res.Body, field), nil
}

// contentReader decodes {"<field>": "<base64url>"} while it arrives, so that a 25 MiB file is never held in
// memory as a whole. The alphabet has no character JSON would escape.
type contentReader struct {
	src     *bufio.Reader
	closer  io.Closer
	field   string
	decoder io.Reader
	left    int64
	err     error
}

func newContent(body io.ReadCloser, field string) io.ReadCloser {
	return &contentReader{src: bufio.NewReaderSize(body, 32<<10), closer: body, field: field, left: provider.MaxContent}
}

var errContent = &Error{Op: "content", Reason: "incomplete", kind: provider.ErrTemporary}

func (r *contentReader) Read(p []byte) (int, error) {
	if r.err != nil {
		return 0, r.err
	}
	if r.decoder == nil {
		if r.err = r.seek(); r.err != nil {
			return 0, r.err
		}
		r.decoder = base64.NewDecoder(base64.RawURLEncoding, &stringReader{src: r.src})
	}
	if len(p) == 0 {
		return 0, nil
	}
	if r.left == 0 {
		// Exactly at the limit: anything more is too much.
		n, err := r.decoder.Read(p[:1])
		if n > 0 {
			r.err = &Error{Op: "content", Reason: "over_limit", kind: provider.ErrTooLarge}
		} else {
			r.err = finish(err)
		}
		return 0, r.err
	}
	n, err := r.decoder.Read(p[:min(int64(len(p)), r.left)])
	r.left -= int64(n)
	if err != nil {
		r.err = finish(err)
		if n > 0 {
			return n, nil
		}
	}
	return n, r.err
}

func finish(err error) error {
	if err == nil || err == io.EOF {
		return err
	}
	return errContent
}

// seek moves behind the opening quote of the field's value.
func (r *contentReader) seek() error {
	want := `"` + r.field + `"`
	matched := 0
	for range 64 << 10 {
		b, err := r.src.ReadByte()
		if err != nil {
			return errContent
		}
		if matched < len(want) {
			if b == want[matched] {
				matched++
			} else if matched = 0; b == want[0] {
				matched = 1
			}
			continue
		}
		switch b {
		case ' ', '\t', '\r', '\n', ':':
		case '"':
			return nil
		default:
			return errContent
		}
	}
	return errContent
}

func (r *contentReader) Close() error { return r.closer.Close() }

// stringReader reads the inside of a JSON string up to its closing quote and drops base64 padding.
type stringReader struct {
	src  *bufio.Reader
	done bool
}

func (r *stringReader) Read(p []byte) (int, error) {
	n := 0
	for n < len(p) && !r.done {
		if n > 0 && r.src.Buffered() == 0 {
			break
		}
		b, err := r.src.ReadByte()
		if err != nil {
			// The connection ended inside the string.
			return n, io.ErrUnexpectedEOF
		}
		switch b {
		case '"':
			r.done = true
		case '=':
		default:
			p[n] = b
			n++
		}
	}
	if n == 0 && r.done {
		return 0, io.EOF
	}
	return n, nil
}
