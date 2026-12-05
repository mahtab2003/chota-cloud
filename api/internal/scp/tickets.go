package scp

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// ---------- Phase 8: support tickets (Plan v2 §8 appeals, §15 Phase 8) ----------
// Users open tickets, including "suspension appeal" tickets linked to
// a standing entry; staff reply in the same thread. Status lifecycle:
// open -> awaiting_staff / awaiting_user (whoever replied last is NOT
// the one being waited on) -> resolved -> closed. Creating and
// replying NEVER require the account to be unsuspended — an appeal
// that cannot be filed while suspended would be useless. There is no
// email notification (no mail provider exists); unread state is
// surfaced as in-panel badges driven by per-viewer read markers.
// Attachments are out of scope for this phase.

var ticketCategories = map[string]bool{
	"general": true, "billing": true, "technical": true,
	"suspension_appeal": true, "other": true,
}

var ticketStatuses = map[string]bool{
	"open": true, "awaiting_staff": true, "awaiting_user": true,
	"resolved": true, "closed": true,
}

type Ticket struct {
	ID              string    `json:"id"`
	AccountID       string    `json:"-"`
	OwnerUsername   string    `json:"owner_username,omitempty"`
	Subject         string    `json:"subject"`
	Category        string    `json:"category"`
	Status          string    `json:"status"`
	Priority        string    `json:"priority"`
	StandingEntryID int64     `json:"standing_entry_id,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
	// Read-model fields, decorated after the row scan (never nested
	// inside a rows loop — the Phase 5 deadlock lesson).
	MessageCount int `json:"message_count"`
	UnreadCount  int `json:"unread_count"`
}

type TicketMessage struct {
	ID             int64     `json:"id"`
	TicketID       string    `json:"-"`
	AuthorID       string    `json:"-"`
	AuthorRole     string    `json:"author_role"` // user | admin
	AuthorUsername string    `json:"author_username,omitempty"`
	Body           string    `json:"body"`
	CreatedAt      time.Time `json:"created_at"`
}

const ticketCols = `id, account_id, subject, category, status, standing_entry_id, created_at, updated_at, priority`

func scanTicket(r scanner) (*Ticket, error) {
	var t Ticket
	var ca, ua string
	if err := r.Scan(&t.ID, &t.AccountID, &t.Subject, &t.Category, &t.Status, &t.StandingEntryID, &ca, &ua, &t.Priority); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	t.CreatedAt, t.UpdatedAt = parseT(ca), parseT(ua)
	return &t, nil
}

func (s *Service) ticketByID(id string) (*Ticket, error) {
	return scanTicket(s.store.queryRow(`SELECT `+ticketCols+` FROM tickets WHERE id=?`, id))
}

// canSeeTicket: the owner, or staff holding the moderation capability.
func canSeeTicket(a *Account, t *Ticket) bool {
	return a.Role == "admin" || a.Role == "moderator" || t.AccountID == a.ID
}

func (s *Service) addTicketMessage(t *Ticket, author *Account, body string) (*TicketMessage, error) {
	now := s.clock.Now()
	id, err := s.store.insertID(
		`INSERT INTO ticket_messages(ticket_id, author_id, author_role, body, created_at) VALUES(?,?,?,?,?)`,
		t.ID, author.ID, author.Role, body, fmtT(now))
	if err != nil {
		return nil, err
	}
	return &TicketMessage{ID: id, TicketID: t.ID, AuthorID: author.ID, AuthorRole: author.Role,
		AuthorUsername: author.Username, Body: body, CreatedAt: now}, nil
}

// markTicketRead records that viewer has seen every current message.
func (s *Service) markTicketRead(viewerID, ticketID string) {
	var maxID int64
	_ = s.store.queryRow(`SELECT COALESCE(MAX(id),0) FROM ticket_messages WHERE ticket_id=?`, ticketID).Scan(&maxID)
	if res, err := s.store.exec(
		`UPDATE ticket_reads SET last_read_id=? WHERE ticket_id=? AND account_id=?`,
		maxID, ticketID, viewerID); err == nil {
		if n, _ := res.RowsAffected(); n == 0 {
			_, _ = s.store.exec(
				`INSERT INTO ticket_reads(ticket_id, account_id, last_read_id) VALUES(?,?,?)`,
				ticketID, viewerID, maxID)
		}
	}
}

// ticketUnread counts messages in one ticket the viewer has not seen
// (authored by someone else, beyond the viewer's read marker).
func (s *Service) ticketUnread(viewerID string, t *Ticket) int {
	var n int
	_ = s.store.queryRow(
		`SELECT COUNT(*) FROM ticket_messages m
		 LEFT JOIN ticket_reads r ON r.ticket_id=m.ticket_id AND r.account_id=?
		 WHERE m.ticket_id=? AND m.author_id<>? AND m.id>COALESCE(r.last_read_id,0)`,
		viewerID, t.ID, viewerID).Scan(&n)
	return n
}

// decorateTicket fills the read-model fields (message count, the
// viewer's unread count, owner username for admin views). Called
// only after any rows iteration has been drained.
func (s *Service) decorateTicket(viewer *Account, t *Ticket) {
	_ = s.store.queryRow(`SELECT COUNT(*) FROM ticket_messages WHERE ticket_id=?`, t.ID).Scan(&t.MessageCount)
	t.UnreadCount = s.ticketUnread(viewer.ID, t)
	if owner, err := s.AccountByID(t.AccountID); err == nil {
		t.OwnerUsername = owner.Username
	}
}

// CreateTicket opens a ticket with its first message. A suspension
// appeal must link one of the account's OWN standing entries (the
// record the Standing page shows); the link is validated here so an
// appeal always points at the real entry an admin will review.
func (s *Service) CreateTicket(a *Account, subject, category string, standingEntryID int64, body string) (*Ticket, error) {
	subject = strings.TrimSpace(subject)
	body = strings.TrimSpace(body)
	if len(subject) < 3 || len(subject) > 140 {
		return nil, fmt.Errorf("%w: subject must be 3-140 chars", ErrValidation)
	}
	if len(body) < 1 || len(body) > 5000 {
		return nil, fmt.Errorf("%w: message must be 1-5000 chars", ErrValidation)
	}
	if category == "" {
		category = "general"
	}
	if !ticketCategories[category] {
		return nil, fmt.Errorf("%w: unknown ticket category %q", ErrValidation, category)
	}
	if category == "suspension_appeal" && standingEntryID <= 0 {
		return nil, fmt.Errorf("%w: a suspension appeal must link a standing entry", ErrValidation)
	}
	if standingEntryID > 0 {
		var owner string
		err := s.store.queryRow(`SELECT account_id FROM standing_entries WHERE id=?`, standingEntryID).Scan(&owner)
		if err != nil || owner != a.ID {
			return nil, fmt.Errorf("%w: standing entry not found on your record", ErrValidation)
		}
	}
	now := s.clock.Now()
	t := &Ticket{ID: newID(), AccountID: a.ID, Subject: subject, Category: category,
		Status: "open", StandingEntryID: standingEntryID, CreatedAt: now, UpdatedAt: now}
	if _, err := s.store.exec(
		`INSERT INTO tickets(id, account_id, subject, category, status, standing_entry_id, created_at, updated_at, priority) VALUES(?,?,?,?,?,?,?,?,?)`,
		t.ID, t.AccountID, t.Subject, t.Category, t.Status, t.StandingEntryID, fmtT(now), fmtT(now), "normal"); err != nil {
		return nil, err
	}
	if _, err := s.addTicketMessage(t, a, body); err != nil {
		return nil, err
	}
	s.markTicketRead(a.ID, t.ID)
	s.audit(a.ID, a.ID, "ticket.created", fmt.Sprintf("%s: %s", category, subject))
	s.decorateTicket(a, t)
	return t, nil
}

// ListTicketsFor returns the account's own tickets, newest activity
// first, decorated for that viewer.
func (s *Service) ListTicketsFor(a *Account) ([]Ticket, error) {
	rows, err := s.store.query(
		`SELECT `+ticketCols+` FROM tickets WHERE account_id=? ORDER BY updated_at DESC`, a.ID)
	if err != nil {
		return nil, err
	}
	var out []Ticket
	for rows.Next() {
		t, err := scanTicket(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, *t)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	for i := range out {
		s.decorateTicket(a, &out[i])
	}
	return out, nil
}

// AdminListTickets is the staff queue: every ticket (optionally one
// status), newest activity first, decorated for the requesting admin.
func (s *Service) AdminListTickets(admin *Account, status string) ([]Ticket, error) {
	q := `SELECT ` + ticketCols + ` FROM tickets`
	var args []any
	if status != "" {
		if !ticketStatuses[status] {
			return nil, fmt.Errorf("%w: unknown ticket status %q", ErrValidation, status)
		}
		q += ` WHERE status=?`
		args = append(args, status)
	}
	q += ` ORDER BY updated_at DESC`
	rows, err := s.store.query(q, args...)
	if err != nil {
		return nil, err
	}
	var out []Ticket
	for rows.Next() {
		t, err := scanTicket(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, *t)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	for i := range out {
		s.decorateTicket(admin, &out[i])
	}
	return out, nil
}

// GetTicket returns the thread and marks it read for the viewer.
func (s *Service) GetTicket(a *Account, id string) (*Ticket, []TicketMessage, error) {
	t, err := s.ticketByID(id)
	if err != nil {
		return nil, nil, err
	}
	if !canSeeTicket(a, t) {
		return nil, nil, ErrNotFound // isolation: never confirm existence
	}
	rows, err := s.store.query(
		`SELECT m.id, m.ticket_id, m.author_id, m.author_role, COALESCE(ac.username,''), m.body, m.created_at
		 FROM ticket_messages m LEFT JOIN accounts ac ON ac.id=m.author_id
		 WHERE m.ticket_id=? ORDER BY m.id`, id)
	if err != nil {
		return nil, nil, err
	}
	var msgs []TicketMessage
	for rows.Next() {
		var m TicketMessage
		var ca string
		if err := rows.Scan(&m.ID, &m.TicketID, &m.AuthorID, &m.AuthorRole, &m.AuthorUsername, &m.Body, &ca); err != nil {
			rows.Close()
			return nil, nil, err
		}
		m.CreatedAt = parseT(ca)
		msgs = append(msgs, m)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, nil, err
	}
	rows.Close()
	s.markTicketRead(a.ID, id)
	s.decorateTicket(a, t)
	t.UnreadCount = 0 // the viewer just read the thread
	return t, msgs, nil
}

// ReplyTicket appends a message and moves the status to "waiting on
// the other side". Replying to a resolved ticket reopens it; a
// closed ticket takes no replies (an admin can reopen it first via
// SetTicketStatus).
func (s *Service) ReplyTicket(a *Account, id, body string) (*Ticket, *TicketMessage, error) {
	body = strings.TrimSpace(body)
	if len(body) < 1 || len(body) > 5000 {
		return nil, nil, fmt.Errorf("%w: message must be 1-5000 chars", ErrValidation)
	}
	t, err := s.ticketByID(id)
	if err != nil {
		return nil, nil, err
	}
	if !canSeeTicket(a, t) {
		return nil, nil, ErrNotFound
	}
	if t.Status == "closed" {
		return nil, nil, fmt.Errorf("%w: ticket is closed", ErrValidation)
	}
	msg, err := s.addTicketMessage(t, a, body)
	if err != nil {
		return nil, nil, err
	}
	if a.Role == "admin" {
		t.Status = "awaiting_user"
	} else {
		t.Status = "awaiting_staff"
	}
	t.UpdatedAt = s.clock.Now()
	if _, err := s.store.exec(`UPDATE tickets SET status=?, updated_at=? WHERE id=?`,
		t.Status, fmtT(t.UpdatedAt), t.ID); err != nil {
		return nil, nil, err
	}
	s.markTicketRead(a.ID, t.ID)
	s.audit(t.AccountID, a.ID, "ticket.reply", fmt.Sprintf("ticket %s (%s)", t.ID, t.Status))
	s.decorateTicket(a, t)
	return t, msg, nil
}

// SetTicketStatus moves a ticket through its lifecycle. Admins may
// set any status (resolve, close, reopen). Owners may only close or
// reopen their own ticket — resolution is a staff action.
func (s *Service) SetTicketStatus(a *Account, id, status string) (*Ticket, error) {
	if !ticketStatuses[status] {
		return nil, fmt.Errorf("%w: unknown ticket status %q", ErrValidation, status)
	}
	t, err := s.ticketByID(id)
	if err != nil {
		return nil, err
	}
	if !canSeeTicket(a, t) {
		return nil, ErrNotFound
	}
	if a.Role != "admin" && status != "closed" && status != "open" {
		return nil, fmt.Errorf("%w: only staff can set status %q", ErrForbidden, status)
	}
	t.Status = status
	t.UpdatedAt = s.clock.Now()
	if _, err := s.store.exec(`UPDATE tickets SET status=?, updated_at=? WHERE id=?`,
		status, fmtT(t.UpdatedAt), t.ID); err != nil {
		return nil, err
	}
	s.audit(t.AccountID, a.ID, "ticket.status", fmt.Sprintf("ticket %s -> %s", t.ID, status))
	s.decorateTicket(a, t)
	return t, nil
}

// UnreadTicketCount powers the nav badges: for a user, unread
// messages across their own tickets; for an admin, unread messages
// across the whole queue (each admin has their own read markers).
func (s *Service) UnreadTicketCount(a *Account) (int, error) {
	q := `SELECT COUNT(*) FROM ticket_messages m
		JOIN tickets t ON t.id=m.ticket_id
		LEFT JOIN ticket_reads r ON r.ticket_id=m.ticket_id AND r.account_id=?
		WHERE m.author_id<>? AND m.id>COALESCE(r.last_read_id,0)`
	args := []any{a.ID, a.ID}
	if a.Role != "admin" {
		q += ` AND t.account_id=?`
		args = append(args, a.ID)
	}
	var n int
	err := s.store.queryRow(q, args...).Scan(&n)
	return n, err
}
