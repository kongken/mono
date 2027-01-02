package fakegoogle

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/gob"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

const scopeRead = scopePrefix + "gmail.readonly"

// File is an attachment.
type File struct {
	Name string
	Type string
	Data []byte
}

// Mail is one message in a mailbox of the fake.
type Mail struct {
	ID      string
	Thread  string
	Labels  []string
	From    string
	To      string
	Cc      string
	Subject string
	Date    time.Time
	Text    string
	HTML    string
	// Charset is what the parts declare; Text and HTML are sent as they are.
	Charset string
	Files   []File
	// Raw is the .eml content.
	Raw []byte
	// SizeEstimate overrides the size reported for Raw.
	SizeEstimate int64
}

// Label is a label the owner made.
type Label struct {
	ID, Name string
	Hidden   bool
}

// Deliver puts messages into the mailbox of email, oldest first.
func (s *Server) Deliver(email string, mails ...Mail) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mail[email] = append(s.mail[email], mails...)
}

// SetLabels replaces the owner's own labels.
func (s *Server) SetLabels(email string, labels ...Label) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.labels[email] = labels
}

// Mailbox returns a copy of the messages of email.
func (s *Server) Mailbox(email string) []Mail {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := slices.Clone(s.mail[email])
	for i := range out {
		out[i].Labels = slices.Clone(out[i].Labels)
	}
	return out
}

// Fingerprint changes when anything in a mailbox does, attachments included. Printing a mailbox with a large
// attachment to compare it formats every byte by reflection, which takes half a minute under -race.
func (s *Server) Fingerprint(email string) string {
	sum := sha256.New()
	if err := gob.NewEncoder(sum).Encode(s.Mailbox(email)); err != nil {
		panic(err) // plain data: it cannot fail
	}
	return hex.EncodeToString(sum.Sum(nil))
}

// CutContent ends attachment and raw answers in the middle of the content.
func (s *Server) CutContent(cut bool) { s.mu.Lock(); s.cut = cut; s.mu.Unlock() }

// owner wraps a handler that acts as the mailbox's owner with one of the scopes.
func (s *Server) owner(h func(w http.ResponseWriter, r *http.Request, email string), scopes ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		g, _ := r.Context().Value(grantKey{}).(grant)
		if !slices.Contains(scopes, g.scope) || g.admin {
			apiError(w, http.StatusForbidden, "insufficientPermissions")
			return
		}
		h(w, r, g.subject)
	}
}

func (s *Server) gmailRoutes() {
	s.mux.HandleFunc("GET /gmail/users/me/labels", s.owner(s.listLabels, scopeRead))
	s.mux.HandleFunc("GET /gmail/users/me/threads", s.owner(s.listThreads, scopeRead))
	s.mux.HandleFunc("GET /gmail/users/me/threads/{id}", s.owner(s.getThread, scopeRead))
	s.mux.HandleFunc("GET /gmail/users/me/messages/{id}", s.owner(s.getMessage, scopeRead))
	s.mux.HandleFunc("GET /gmail/users/me/messages/{id}/attachments/{att}", s.owner(s.getAttachment, scopeRead))
}

func (s *Server) listLabels(w http.ResponseWriter, _ *http.Request, email string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []map[string]string
	for _, id := range []string{"CHAT", "SENT", "INBOX", "TRASH", "DRAFT", "SPAM", "CATEGORY_PROMOTIONS", "STARRED", "UNREAD", "IMPORTANT"} {
		out = append(out, map[string]string{"id": id, "name": id, "type": "system"})
	}
	for _, l := range s.labels[email] {
		v := "labelShow"
		if l.Hidden {
			v = "labelHide"
		}
		out = append(out, map[string]string{"id": l.ID, "name": l.Name, "type": "user", "labelListVisibility": v})
	}
	writeJSON(w, map[string]any{"labels": out})
}

func (s *Server) listThreads(w http.ResponseWriter, r *http.Request, email string) {
	q := r.URL.Query()
	s.mu.Lock()
	defer s.mu.Unlock()
	var ids []string
	all := s.mail[email]
	for i := len(all) - 1; i >= 0; i-- { // newest first
		m := all[i]
		junk := slices.Contains(m.Labels, "SPAM") || slices.Contains(m.Labels, "TRASH")
		if slices.Contains(ids, m.Thread) || (junk && q.Get("includeSpamTrash") != "true") {
			continue
		}
		if l := q.Get("labelIds"); l != "" && !slices.Contains(m.Labels, l) {
			continue
		}
		if s := q.Get("q"); s != "" && !strings.Contains(m.Subject+m.Text+m.From, s) {
			continue
		}
		ids = append(ids, m.Thread)
	}
	start, _ := strconv.Atoi(q.Get("pageToken"))
	size, _ := strconv.Atoi(q.Get("maxResults"))
	end := min(start+size, len(ids))
	res := map[string]any{}
	if start < end {
		var out []map[string]string
		for _, id := range ids[start:end] {
			out = append(out, map[string]string{"id": id})
		}
		res["threads"] = out
	}
	if end < len(ids) {
		res["nextPageToken"] = strconv.Itoa(end)
	}
	writeJSON(w, res)
}

func b64(b []byte) string { return base64.URLEncoding.EncodeToString(b) }

func header(name, value string) map[string]string {
	return map[string]string{"name": name, "value": value}
}

// messageJSON renders a message; the caller holds the lock.
func (s *Server) messageJSON(m Mail, format string) map[string]any {
	headers := []map[string]string{header("From", m.From), header("To", m.To), header("Cc", m.Cc), header("Subject", m.Subject)}
	out := map[string]any{"id": m.ID, "threadId": m.Thread, "labelIds": m.Labels, "internalDate": strconv.FormatInt(m.Date.UnixMilli(), 10),
		"snippet": strings.ReplaceAll(m.Text[:min(len(m.Text), 60)], "&", "&amp;")}
	size := int64(len(m.Raw))
	if m.SizeEstimate > 0 {
		size = m.SizeEstimate
	}
	out["sizeEstimate"] = size
	if format == "minimal" {
		return out
	}
	payload := map[string]any{"partId": "", "mimeType": "multipart/mixed", "filename": "", "headers": headers, "body": map[string]any{"size": 0}}
	out["payload"] = payload
	if format == "metadata" {
		return out
	}
	cs := m.Charset
	if cs == "" {
		cs = "UTF-8"
	}
	text := func(id, typ, body string) map[string]any {
		return map[string]any{"partId": id, "mimeType": typ, "filename": "", "headers": []map[string]string{header("Content-Type", typ+"; charset="+cs)},
			"body": map[string]any{"size": len(body), "data": b64([]byte(body))}}
	}
	var alt []map[string]any
	if m.Text != "" {
		alt = append(alt, text("0.0", "text/plain", m.Text))
	}
	if m.HTML != "" {
		alt = append(alt, text("0.1", "text/html", m.HTML))
	}
	parts := []map[string]any{{"partId": "0", "mimeType": "multipart/alternative", "filename": "", "body": map[string]any{"size": 0}, "parts": alt}}
	for i, f := range m.Files {
		// Like Gmail, a new attachment ID with every answer.
		s.nextID++
		id := fmt.Sprintf("ANG-%d", s.nextID)
		s.attachments[id] = f.Data
		parts = append(parts, map[string]any{"partId": strconv.Itoa(i + 1), "mimeType": f.Type, "filename": f.Name, "body": map[string]any{"size": len(f.Data), "attachmentId": id}})
	}
	payload["parts"] = parts
	return out
}

func (s *Server) getThread(w http.ResponseWriter, r *http.Request, email string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []map[string]any
	for _, m := range s.mail[email] {
		if m.Thread == r.PathValue("id") {
			out = append(out, s.messageJSON(m, r.URL.Query().Get("format")))
		}
	}
	if out == nil {
		apiError(w, http.StatusNotFound, "notFound")
		return
	}
	writeJSON(w, map[string]any{"id": r.PathValue("id"), "messages": out})
}

func (s *Server) getMessage(w http.ResponseWriter, r *http.Request, email string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.mail[email] {
		if m.ID != r.PathValue("id") {
			continue
		}
		if r.URL.Query().Get("format") == "raw" {
			s.writeContent(w, "raw", m.Raw)
			return
		}
		writeJSON(w, s.messageJSON(m, r.URL.Query().Get("format")))
		return
	}
	apiError(w, http.StatusNotFound, "notFound")
}

func (s *Server) getAttachment(w http.ResponseWriter, r *http.Request, email string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, ok := s.attachments[r.PathValue("att")]
	if !ok || !slices.ContainsFunc(s.mail[email], func(m Mail) bool { return m.ID == r.PathValue("id") }) {
		apiError(w, http.StatusNotFound, "notFound")
		return
	}
	s.writeContent(w, "data", data)
}

func (s *Server) writeContent(w http.ResponseWriter, field string, data []byte) {
	w.Header().Set("Content-Type", "application/json")
	body := "{\n  \"" + field + "\": \"" + b64(data) + "\"\n}\n"
	if s.cut {
		_, _ = io.WriteString(w, body[:len(body)/2])
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	}
	_, _ = io.WriteString(w, body)
}
