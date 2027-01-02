package mailbox

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	netmail "net/mail"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/audit"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/httpapi"
	"github.com/occupysaas/greetwell/internal/mail"
)

const (
	ingestTokenPrefix = "gw_in_"
	defaultHandoffSec = 120
	maxHandoffSec     = 86400
	defaultPageSize   = 50
	maxPageSize       = 100
)

// Service answers the mailbox management and inbound email HTTP operations.
type Service struct {
	DB               *pgxpool.Pool
	Mail             *mail.Sender
	Lookups          Lookups
	Auth             *auth.Service
	NotificationFrom string
	SiteHost         string
	Now              func() time.Time
}

// Routes registers all mailbox management and inbound delivery routes.
func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+auth.Path+"/mailboxes", s.Auth.RequireAdministrator(s.list))
	mux.HandleFunc("POST "+auth.Path+"/mailboxes", s.Auth.RequireAdministrator(s.create))
	mux.HandleFunc("PUT "+auth.Path+"/mailboxes/{id}", s.Auth.RequireAdministrator(s.update))
	mux.HandleFunc("DELETE "+auth.Path+"/mailboxes/{id}", s.Auth.RequireAdministrator(s.delete))
	mux.HandleFunc("POST "+auth.Path+"/mailboxes/{id}/check", s.Auth.RequireAdministrator(s.check))
	mux.HandleFunc("POST "+auth.Path+"/mailboxes/{id}/rotate-token", s.Auth.RequireAdministrator(s.rotateToken))
	mux.HandleFunc("GET "+auth.Path+"/mailboxes/ignored", s.Auth.RequireAdministrator(s.listIgnored))
	mux.HandleFunc("POST "+auth.Path+"/mailboxes/{id}/inbound", httpapi.Handle(s.inbound))
}

// MailboxView is a mailbox as returned by the admin API (never includes secrets).
type MailboxView struct {
	Check               *CheckView `json:"check"`
	ID                  string     `json:"id"`
	Name                string     `json:"name"`
	Address             string     `json:"address"`
	ReplyDomain         string     `json:"reply_domain"`
	Enabled             bool       `json:"enabled"`
	IsDefault           bool       `json:"is_default"`
	HandoffDelaySeconds int        `json:"handoff_delay_seconds"`
	CreatedAt           int64      `json:"created_at"`
	UpdatedAt           int64      `json:"updated_at"`
}

// MailboxWithToken includes the one-time inbound webhook bearer token on create or rotate.
type MailboxWithToken struct {
	MailboxView
	IngestToken string `json:"ingest_token"`
}

// IgnoredEmailView is one suppressed inbound email shown to administrators.
type IgnoredEmailView struct {
	ID          string  `json:"id"`
	MailboxID   *string `json:"mailbox_id"`
	MessageID   string  `json:"message_id"`
	FromAddress string  `json:"from_address"`
	ToAddress   string  `json:"to_address"`
	Subject     string  `json:"subject"`
	Reason      string  `json:"reason"`
	Detail      string  `json:"detail"`
	CreatedAt   int64   `json:"created_at"`
}

type mailboxInput struct {
	Name                string `json:"name"`
	Address             string `json:"address"`
	ReplyDomain         string `json:"reply_domain"`
	Enabled             *bool  `json:"enabled"`
	IsDefault           *bool  `json:"is_default"`
	HandoffDelaySeconds *int   `json:"handoff_delay_seconds"`
}

func (s *Service) list(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	rows, err := s.DB.Query(r.Context(), mailboxSelect+` ORDER BY is_default DESC, id ASC`)
	if err != nil {
		return err
	}
	items, err := pgx.CollectRows(rows, s.scanMailboxView)
	if err != nil {
		return err
	}
	if items == nil {
		items = []MailboxView{}
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"mailboxes": items})
	return nil
}

func (s *Service) create(w http.ResponseWriter, r *http.Request, u auth.User) error {
	body, err := httpapi.ReadKnown[mailboxInput](w, r)
	if err != nil {
		return err
	}
	name, address, replyDomain, enabled, isDefault, delay, wrong := validateMailboxInput(body, true)
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}

	replySecret := make([]byte, 32)
	if _, err := rand.Read(replySecret); err != nil {
		return err
	}
	ingestToken, tokenHash, err := generateIngestToken()
	if err != nil {
		return err
	}

	var view MailboxView
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if isDefault {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('mailboxes_default'))`); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE mailboxes SET is_default = false, updated_at = now() WHERE is_default`); err != nil {
				return err
			}
		}
		row := tx.QueryRow(ctx, `INSERT INTO mailboxes
			(name, address, reply_domain, reply_secret, ingest_secret_hash, enabled, is_default, handoff_delay_seconds)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			RETURNING id`,
			name, address, replyDomain, replySecret, tokenHash, enabled, isDefault, delay)
		var scanErr error
		view, scanErr = s.changedMailbox(ctx, tx, row)
		if scanErr != nil {
			var pg *pgconn.PgError
			if errors.As(scanErr, &pg) && pg.Code == "23505" && pg.ConstraintName == "mailboxes_address_key" {
				return httpapi.Invalid(map[string]string{"address": "A mailbox with this address already exists."})
			}
			return scanErr
		}
		return audit.Record(ctx, tx, u.Actor(), audit.Entry{
			Action:  audit.MailboxAdded,
			Subject: view.ID,
			Label:   view.Address,
		})
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusCreated, MailboxWithToken{MailboxView: view, IngestToken: ingestToken})
	return nil
}

func (s *Service) update(w http.ResponseWriter, r *http.Request, u auth.User) error {
	id, err := httpapi.PathID(r)
	if err != nil {
		return err
	}
	body, err := httpapi.ReadKnown[mailboxInput](w, r)
	if err != nil {
		return err
	}
	name, address, replyDomain, enabled, isDefault, delay, wrong := validateMailboxInput(body, false)
	if len(wrong) > 0 {
		return httpapi.Invalid(wrong)
	}

	var view MailboxView
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var before MailboxView
		var createdAt, updatedAt time.Time
		var rawID int64
		err := tx.QueryRow(ctx, `SELECT id, name, address, reply_domain, enabled, is_default, handoff_delay_seconds, created_at, updated_at
			FROM mailboxes WHERE id = $1 FOR UPDATE`, id).Scan(
			&rawID, &before.Name, &before.Address, &before.ReplyDomain,
			&before.Enabled, &before.IsDefault, &before.HandoffDelaySeconds, &createdAt, &updatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpapi.Fail(http.StatusNotFound, "There is no such mailbox.")
		}
		if err != nil {
			return err
		}

		if body.Enabled == nil {
			enabled = before.Enabled
		}
		if body.IsDefault == nil {
			isDefault = before.IsDefault
		}
		if body.HandoffDelaySeconds == nil {
			delay = before.HandoffDelaySeconds
		}

		if isDefault && !before.IsDefault {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('mailboxes_default'))`); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE mailboxes SET is_default = false, updated_at = now() WHERE is_default AND id <> $1`, id); err != nil {
				return err
			}
		}

		row := tx.QueryRow(ctx, `UPDATE mailboxes
			SET name = $2, address = $3, reply_domain = $4, enabled = $5, is_default = $6, handoff_delay_seconds = $7, updated_at = now()
			WHERE id = $1
			RETURNING id`,
			id, name, address, replyDomain, enabled, isDefault, delay)
		var scanErr error
		view, scanErr = s.changedMailbox(ctx, tx, row)
		if scanErr != nil {
			var pg *pgconn.PgError
			if errors.As(scanErr, &pg) && pg.Code == "23505" && pg.ConstraintName == "mailboxes_address_key" {
				return httpapi.Invalid(map[string]string{"address": "A mailbox with this address already exists."})
			}
			return scanErr
		}

		e := audit.Entry{Action: audit.MailboxChanged, Subject: view.ID, Label: view.Address}
		e.Changes.Text("name", before.Name, view.Name)
		e.Changes.Text("address", before.Address, view.Address)
		e.Changes.Text("reply_domain", before.ReplyDomain, view.ReplyDomain)
		e.Changes.Flag("enabled", before.Enabled, view.Enabled)
		e.Changes.Flag("is_default", before.IsDefault, view.IsDefault)
		e.Changes.Text("handoff_delay_seconds", strconv.Itoa(before.HandoffDelaySeconds), strconv.Itoa(view.HandoffDelaySeconds))
		if len(e.Changes) == 0 {
			return nil
		}
		return audit.Record(ctx, tx, u.Actor(), e)
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, view)
	return nil
}

func (s *Service) delete(w http.ResponseWriter, r *http.Request, u auth.User) error {
	id, err := httpapi.PathID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var address string
		err := tx.QueryRow(ctx, `DELETE FROM mailboxes WHERE id = $1 RETURNING address`, id).Scan(&address)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpapi.Fail(http.StatusNotFound, "There is no such mailbox.")
		}
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, u.Actor(), audit.Entry{
			Action:  audit.MailboxDeleted,
			Subject: strconv.FormatInt(id, 10),
			Label:   address,
		})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) rotateToken(w http.ResponseWriter, r *http.Request, u auth.User) error {
	id, err := httpapi.PathID(r)
	if err != nil {
		return err
	}
	ingestToken, tokenHash, err := generateIngestToken()
	if err != nil {
		return err
	}
	var view MailboxView
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		row := tx.QueryRow(ctx, `UPDATE mailboxes SET ingest_secret_hash = $2, updated_at = now()
			WHERE id = $1
			RETURNING id`,
			id, tokenHash)
		var scanErr error
		view, scanErr = s.changedMailbox(ctx, tx, row)
		if errors.Is(scanErr, pgx.ErrNoRows) {
			return httpapi.Fail(http.StatusNotFound, "There is no such mailbox.")
		}
		if scanErr != nil {
			return scanErr
		}
		e := audit.Entry{Action: audit.MailboxChanged, Subject: view.ID, Label: view.Address}
		e.Changes.Text("ingest_token", "rotated", "new")
		return audit.Record(ctx, tx, u.Actor(), e)
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, MailboxWithToken{MailboxView: view, IngestToken: ingestToken})
	return nil
}

func (s *Service) listIgnored(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	q := httpapi.ReadQuery(r)
	limit := q.Int("limit", defaultPageSize, 1, maxPageSize)
	cursor := q.Cursor("id")
	mailboxFilter := q.Text("mailbox_id")
	reasonFilter := q.OneOf("reason",
		ReasonAutoSubmitted, ReasonPrecedence, ReasonBounce,
		ReasonNotificationReply, ReasonSelfSender,
		ReasonBlockedContact, ReasonEmptyBody, ReasonParseError)
	var filterMailboxID *int64
	if mailboxFilter != "" {
		id, ok := httpapi.ParseID(mailboxFilter)
		if !ok {
			q.Wrong("mailbox_id", "It must be a number.")
		} else {
			filterMailboxID = &id
		}
	}
	if err := q.Err(); err != nil {
		return err
	}

	var cursorID *int64
	if cursor != nil {
		cursorID = &cursor.ID
	}

	rows, err := s.DB.Query(r.Context(), `SELECT id, mailbox_id, message_id, from_address, to_address, subject, reason, detail, created_at
		FROM ignored_emails
		WHERE ($1::bigint IS NULL OR id < $1)
			AND ($2::bigint IS NULL OR mailbox_id = $2)
			AND ($3 = '' OR reason = $3)
		ORDER BY id DESC
		LIMIT $4`, cursorID, filterMailboxID, reasonFilter, limit+1)
	if err != nil {
		return err
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (IgnoredEmailView, error) {
		var item IgnoredEmailView
		var id int64
		var mbID *int64
		var createdAt time.Time
		if err := row.Scan(&id, &mbID, &item.MessageID, &item.FromAddress, &item.ToAddress, &item.Subject, &item.Reason, &item.Detail, &createdAt); err != nil {
			return item, err
		}
		item.ID = strconv.FormatInt(id, 10)
		if mbID != nil {
			s := strconv.FormatInt(*mbID, 10)
			item.MailboxID = &s
		}
		item.CreatedAt = createdAt.Unix()
		return item, nil
	})
	if err != nil {
		return err
	}
	var next *string
	if len(items) > limit {
		items = items[:limit]
		lastID, _ := strconv.ParseInt(items[len(items)-1].ID, 10, 64)
		n := q.Next(w, r, httpapi.Cursor{Sort: "id", ID: lastID})
		next = &n
	}
	if items == nil {
		items = []IgnoredEmailView{}
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{
		"ignored_emails": items,
		"next":           next,
	})
	return nil
}

func (s *Service) inbound(w http.ResponseWriter, r *http.Request) error {
	id, err := httpapi.PathID(r)
	if err != nil {
		return err
	}
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "Bearer") || token == "" {
		return httpapi.Fail(http.StatusUnauthorized, "Send the mailbox ingest token as a Bearer token.")
	}
	var storedHash []byte
	err = s.DB.QueryRow(r.Context(), `SELECT ingest_secret_hash FROM mailboxes WHERE id = $1`, id).Scan(&storedHash)
	if errors.Is(err, pgx.ErrNoRows) || len(storedHash) == 0 {
		return httpapi.Fail(http.StatusUnauthorized, "Send the mailbox ingest token as a Bearer token.")
	}
	if err != nil {
		return err
	}
	gotHash := sha256.Sum256([]byte(token))
	if subtle.ConstantTimeCompare(gotHash[:], storedHash) != 1 {
		return httpapi.Fail(http.StatusUnauthorized, "Send the mailbox ingest token as a Bearer token.")
	}

	var raw []byte
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if strings.HasPrefix(ct, "application/json") {
		payload, err := httpapi.ReadKnownUpTo[struct {
			Raw string `json:"raw"`
		}](w, r, MaxRawBytes+1<<20)
		if err != nil {
			return err
		}
		raw = []byte(payload.Raw)
	} else {
		limited := http.MaxBytesReader(w, r.Body, MaxRawBytes)
		data, err := io.ReadAll(limited)
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				return httpapi.Fail(http.StatusRequestEntityTooLarge, "The email message is too large.")
			}
			return httpapi.Fail(http.StatusBadRequest, "The email message could not be read.")
		}
		raw = data
	}

	res, err := s.Ingest(r.Context(), id, raw)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, res)
	return nil
}

func validateMailboxInput(in mailboxInput, isCreate bool) (name, address, replyDomain string, enabled, isDefault bool, delay int, wrong map[string]string) {
	wrong = map[string]string{}
	name = cleanHeaderLine(in.Name, 200)
	if name == "" {
		wrong["name"] = "It is missing."
	}
	rawAddr := strings.TrimSpace(in.Address)
	if rawAddr == "" {
		wrong["address"] = "It is missing."
	} else if parsed, err := netmail.ParseAddress(rawAddr); err != nil || parsed.Address != rawAddr || len(rawAddr) > 254 || !strings.Contains(rawAddr, "@") {
		wrong["address"] = "It must be an email address, such as support@example.com."
	} else {
		address = strings.ToLower(parsed.Address)
	}
	replyDomain = strings.ToLower(strings.TrimSpace(in.ReplyDomain))
	if replyDomain != "" && !validHostname(replyDomain) {
		wrong["reply_domain"] = "It must be a domain name, such as mail.example.com."
	}
	enabled = true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	if in.IsDefault != nil {
		isDefault = *in.IsDefault
	}
	delay = defaultHandoffSec
	if !isCreate && in.HandoffDelaySeconds == nil {
		delay = -1
	} else if in.HandoffDelaySeconds != nil {
		delay = *in.HandoffDelaySeconds
		if delay < 0 || delay > maxHandoffSec {
			wrong["handoff_delay_seconds"] = "It must be a number from 0 to 86400."
		}
	}
	return
}

func validHostname(h string) bool {
	if h == "" || len(h) > 253 || strings.ContainsAny(h, " \t\r\n@/:") || strings.HasPrefix(h, ".") || strings.HasSuffix(h, ".") {
		return false
	}
	if !strings.Contains(h, ".") {
		return false
	}
	for _, label := range strings.Split(h, ".") {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, r := range label {
			if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-') {
				return false
			}
		}
	}
	return utf8.ValidString(h)
}

func generateIngestToken() (token string, hash []byte, err error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, err
	}
	token = ingestTokenPrefix + base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256([]byte(token))
	return token, sum[:], nil
}

const mailboxSelect = `SELECT id, name, address, reply_domain, enabled, is_default, handoff_delay_seconds, created_at, updated_at,
	c.started_at, c.arrived_at, coalesce(c.not_sent, ''), coalesce(c.send_error, ''), c.signature, c.records
	FROM mailboxes m LEFT JOIN mailbox_checks c ON c.mailbox_id = m.id`

// Read after the trigger has discarded any check for the old address.
func (s *Service) changedMailbox(ctx context.Context, tx pgx.Tx, row pgx.Row) (MailboxView, error) {
	var id int64
	if err := row.Scan(&id); err != nil {
		return MailboxView{}, err
	}
	return s.mailboxView(tx.QueryRow(ctx, mailboxSelect+" WHERE id = $1", id))
}

func (s *Service) scanMailboxView(row pgx.CollectableRow) (MailboxView, error) {
	return s.mailboxView(row)
}

func (s *Service) mailboxView(row pgx.Row) (MailboxView, error) {
	var f facts
	var started *time.Time
	var v MailboxView
	var id int64
	var createdAt, updatedAt time.Time
	err := row.Scan(&id, &v.Name, &v.Address, &v.ReplyDomain, &v.Enabled, &v.IsDefault, &v.HandoffDelaySeconds, &createdAt, &updatedAt,
		&started, &f.arrived, &f.notSent, &f.sendError, &f.signature, &f.records)
	if err != nil {
		return v, err
	}
	if started != nil {
		f.started = *started
		v.Check = f.view(s.now(), ReplyDomain(v.Address, ""), ReplyDomain(v.Address, v.ReplyDomain))
	}
	v.ID = strconv.FormatInt(id, 10)
	v.CreatedAt = createdAt.Unix()
	v.UpdatedAt = updatedAt.Unix()
	return v, nil
}
