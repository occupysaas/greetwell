package mailbox

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/conversations"
	"github.com/occupysaas/greetwell/internal/httpapi"
	"github.com/occupysaas/greetwell/internal/richtext"
)

// IngestResult describes what happened to an inbound RFC 5322 email.
type IngestResult struct {
	Status         string `json:"status"`
	ConversationID string `json:"conversation_id,omitempty"`
	PartID         string `json:"part_id,omitempty"`
	Reason         string `json:"reason,omitempty"`
	IgnoredID      string `json:"ignored_id,omitempty"`
}

type mailboxRow struct {
	id          int64
	name        string
	address     string
	replyDomain string
	replySecret []byte
	enabled     bool
}

// Ingest parses, filters, threads, and stores an inbound RFC 5322 email for
// mailboxID. Every customer message is routed through conversations.StartEmail
// or conversations.AppendEmail so V7 clocks and N1 notifications run normally.
func (s *Service) Ingest(ctx context.Context, mailboxID int64, raw []byte) (IngestResult, error) {
	if len(raw) == 0 {
		return IngestResult{}, httpapi.Fail(http.StatusBadRequest, "The email message is empty.")
	}
	if len(raw) > MaxRawBytes {
		return IngestResult{}, httpapi.Fail(http.StatusRequestEntityTooLarge, "The email message is too large.")
	}
	msg, parseErr := ParseRaw(raw)
	if ok, err := s.tested(ctx, mailboxID, raw, msg); err != nil {
		return IngestResult{}, err
	} else if ok {
		return IngestResult{Status: "checked"}, nil
	}

	var result IngestResult
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		mb, err := loadMailboxForIngest(ctx, tx, mailboxID)
		if err != nil {
			return err
		}
		if !mb.enabled {
			return httpapi.Fail(http.StatusConflict, "This mailbox is disabled.")
		}

		if parseErr != nil {
			ignoredID, err := recordIgnored(ctx, tx, mb.id, msg, ReasonParseError, cleanHeaderLine(parseErr.Error(), 300))
			if err != nil {
				return err
			}
			result = IngestResult{Status: "ignored", Reason: ReasonParseError, IgnoredID: strconv.FormatInt(ignoredID, 10)}
			return nil
		}

		// Serialize concurrent deliveries of the same (mailbox_id, message_id)
		// so retries return "duplicate" instead of colliding on the unique index.
		if msg.MessageID != "" {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1), hashtext($2))`,
				"mailbox_msg:"+strconv.FormatInt(mb.id, 10), msg.MessageID); err != nil {
				return err
			}
			var convID, partID int64
			err := tx.QueryRow(ctx,
				`SELECT conversation_id, part_id FROM email_messages WHERE mailbox_id = $1 AND message_id = $2`,
				mb.id, msg.MessageID).Scan(&convID, &partID)
			if err == nil {
				result = IngestResult{
					Status:         "duplicate",
					ConversationID: strconv.FormatInt(convID, 10),
					PartID:         strconv.FormatInt(partID, 10),
				}
				return nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}

		allAddrs, err := loadAllMailboxAddresses(ctx, tx)
		if err != nil {
			return err
		}
		opts := SuppressOptions{
			MailboxAddress:      mb.address,
			ReplyDomain:         ReplyDomain(mb.address, mb.replyDomain),
			NotificationFrom:    s.NotificationFrom,
			SiteHost:            s.SiteHost,
			AllMailboxAddresses: allAddrs,
		}
		if reason, detail, ignored := ClassifyIgnored(msg, opts); ignored {
			// Suppress replays as usual without publishing their codes in Ignored emails.
			if (reason == ReasonSelfSender || reason == ReasonAutoSubmitted) &&
				strings.EqualFold(msg.Headers.Get("Auto-Submitted"), "auto-generated") && checkCode(msg) != "" {
				result = IngestResult{Status: "ignored", Reason: reason}
				return nil
			}
			ignoredID, err := recordIgnored(ctx, tx, mb.id, msg, reason, detail)
			if err != nil {
				return err
			}
			result = IngestResult{Status: "ignored", Reason: reason, IgnoredID: strconv.FormatInt(ignoredID, 10)}
			return nil
		}

		if msg.BodyHTML == "" && len(msg.Attachments) == 0 && len(msg.DroppedFiles) == 0 {
			ignoredID, err := recordIgnored(ctx, tx, mb.id, msg, ReasonEmptyBody, "message has no readable text or attachments")
			if err != nil {
				return err
			}
			result = IngestResult{Status: "ignored", Reason: ReasonEmptyBody, IgnoredID: strconv.FormatInt(ignoredID, 10)}
			return nil
		}
		// If every attachment was dropped over size/count limits and there was no
		// text body, still create/append the message with a clear notice so it is
		// never lost silently.
		if msg.BodyHTML == "" && len(msg.Attachments) == 0 && len(msg.DroppedFiles) > 0 {
			msg.BodyText = "Files not included (over the limit): " + strings.Join(msg.DroppedFiles, ", ")
			msg.BodyHTML = richtext.FromText(msg.BodyText)
		}

		sender := strings.ToLower(strings.TrimSpace(msg.FromAddress))
		// Serialize contact lookup/creation per normalized sender email so
		// concurrent first-time emails never create duplicate lead rows.
		if err := conversations.LockContact(ctx, tx, sender); err != nil {
			return err
		}
		// Strict 2-tier sender-verified threading:
		// 1. Signed reply-address (128-bit HMAC) + a non-blocked contact with
		//    sender's email is in conversation_contacts.
		// 2. In-Reply-To / References message IDs + a non-blocked contact with
		//    sender's email is in conversation_contacts.
		// Never falls back to sender+subject; a non-participant stranger always
		// starts a fresh conversation.
		convID, err := matchParticipantConversation(ctx, tx, mb, msg, sender)
		if err != nil {
			return err
		}

		// A merge may have changed the participants since the first lookup.
		// Take the same locks in the same order, then use the current writer.
		var contactID string
		if convID != 0 {
			if _, err := tx.Exec(ctx, "SELECT FROM conversations WHERE id = $1 FOR UPDATE", convID); err != nil {
				return err
			}
			var found bool
			contactID, found, err = findParticipantByEmail(ctx, tx, convID, sender, true)
			if err != nil {
				return err
			}
			if !found {
				convID = 0
			}
		}
		if convID == 0 {
			var blocked bool
			contactID, blocked, err = findOrCreateContact(ctx, tx, msg.FromAddress, msg.FromName)
			if err != nil {
				return err
			}
			if blocked {
				ignoredID, err := recordIgnored(ctx, tx, mb.id, msg, ReasonBlockedContact, "contact "+msg.FromAddress+" is blocked")
				if err != nil {
					return err
				}
				result = IngestResult{Status: "ignored", Reason: ReasonBlockedContact, IgnoredID: strconv.FormatInt(ignoredID, 10)}
				return nil
			}
		}

		// Always pass nil for at so created_at and waiting_since use server
		// receipt time rather than an untrusted sender Date header.
		var partID int64
		status := "created"
		if convID > 0 {
			partID, err = conversations.AppendEmail(ctx, tx, convID, contactID, msg.BodyHTML, msg.BodyText, msg.Attachments, nil)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE conversations SET mailbox_id = $2 WHERE id = $1 AND mailbox_id IS NULL`, convID, mb.id); err != nil {
				return err
			}
			if err := CancelHandoff(ctx, tx, convID); err != nil {
				return err
			}
			status = "replied"
		} else {
			convID, partID, err = conversations.StartEmail(ctx, tx, contactID, msg.Subject, msg.BodyHTML, msg.BodyText, msg.Attachments, mb.id, nil)
			if err != nil {
				return err
			}
		}

		storedMessageID := msg.MessageID
		if storedMessageID == "" {
			storedMessageID = "inbound-" + randomHex(12) + "@" + ReplyDomain(mb.address, mb.replyDomain)
		}
		var quoted *string
		if msg.QuotedHTML != "" {
			quoted = &msg.QuotedHTML
		}
		refs := msg.References
		if refs == nil {
			refs = []string{}
		}
		toAddrs := msg.ToAddresses
		if toAddrs == nil {
			toAddrs = []string{}
		}
		dropped := msg.DroppedFiles
		if dropped == nil {
			dropped = []string{}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO email_messages
			(mailbox_id, conversation_id, part_id, direction, message_id, in_reply_to, references_ids, from_address, to_addresses, subject, quoted_html, dropped_files)
			VALUES ($1, $2, $3, 'inbound', $4, $5, $6, $7, $8, $9, $10, $11)`,
			mb.id, convID, partID, storedMessageID, msg.InReplyTo, refs, msg.FromAddress, toAddrs, msg.Subject, quoted, dropped); err != nil {
			return err
		}

		result = IngestResult{
			Status:         status,
			ConversationID: strconv.FormatInt(convID, 10),
			PartID:         strconv.FormatInt(partID, 10),
		}
		return nil
	})
	return result, err
}

func loadMailboxForIngest(ctx context.Context, tx pgx.Tx, id int64) (mailboxRow, error) {
	var mb mailboxRow
	err := tx.QueryRow(ctx,
		`SELECT id, name, address, reply_domain, reply_secret, enabled FROM mailboxes WHERE id = $1`,
		id).Scan(&mb.id, &mb.name, &mb.address, &mb.replyDomain, &mb.replySecret, &mb.enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return mb, httpapi.Fail(http.StatusNotFound, "There is no such mailbox.")
	}
	return mb, err
}

func loadAllMailboxAddresses(ctx context.Context, tx pgx.Tx) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT address FROM mailboxes`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func recordIgnored(ctx context.Context, tx pgx.Tx, mailboxID int64, msg ParsedMessage, reason, detail string) (int64, error) {
	toAddr := ""
	if len(msg.ToAddresses) > 0 {
		toAddr = msg.ToAddresses[0]
	}
	var id int64
	err := tx.QueryRow(ctx, `INSERT INTO ignored_emails
		(mailbox_id, message_id, from_address, to_address, subject, reason, detail)
		VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`,
		mailboxID, msg.MessageID, msg.FromAddress, toAddr, msg.Subject, reason, detail).Scan(&id)
	return id, err
}

func findOrCreateContact(ctx context.Context, tx pgx.Tx, email, name string) (id string, blocked bool, err error) {
	lower := strings.ToLower(strings.TrimSpace(email))
	err = tx.QueryRow(ctx,
		`SELECT id, blocked FROM contacts WHERE email = $1 AND NOT email_typed ORDER BY role = 'user' DESC, seq DESC LIMIT 1 FOR SHARE`,
		lower).Scan(&id, &blocked)
	if err == nil {
		return id, blocked, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", false, err
	}
	id = randomHex(12)
	var nameArg *string
	if trimmed := strings.TrimSpace(name); trimmed != "" {
		nameArg = &trimmed
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO contacts (id, role, email, name) VALUES ($1, 'lead', $2, $3)`,
		id, lower, nameArg)
	if err != nil {
		return "", false, err
	}
	return id, false, nil
}

func matchParticipantConversation(ctx context.Context, tx pgx.Tx, mb mailboxRow, msg ParsedMessage, lower string) (int64, error) {
	// Tier 1: Signed reply-address verified against mailbox's 128-bit HMAC secret
	// AND a non-blocked contact with the sender's email already participates.
	for _, recipient := range msg.EnvelopeTo {
		convID, ok := ParseReplyAddress(recipient, mb.id, mb.replySecret)
		if !ok {
			continue
		}
		_, found, err := findParticipantByEmail(ctx, tx, convID, lower, false)
		if err != nil {
			return 0, err
		}
		if found {
			return convID, nil
		}
	}

	// Tier 2: In-Reply-To / References matched against stored email_messages
	// AND a non-blocked contact with the sender's email already participates.
	candidates := candidateMessageIDs(msg)
	for _, refID := range candidates {
		var convID int64
		err := tx.QueryRow(ctx, `SELECT em.conversation_id
			FROM email_messages em
			JOIN conversations chat ON chat.id = em.conversation_id AND NOT chat.internal
			JOIN conversation_contacts cc ON cc.conversation_id = em.conversation_id
			JOIN contacts c ON c.id = cc.contact_id
			WHERE em.message_id = $1 AND c.email = $2 AND NOT c.blocked
			ORDER BY c.role = 'user' DESC, em.id DESC LIMIT 1`,
			refID, lower).Scan(&convID)
		if err == nil {
			return convID, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return 0, err
		}
	}

	return 0, nil
}

func findParticipantByEmail(ctx context.Context, tx pgx.Tx, convID int64, lowerEmail string, lock bool) (string, bool, error) {
	var id string
	query := `SELECT c.id
		FROM conversation_contacts cc
		JOIN conversations chat ON chat.id = cc.conversation_id AND NOT chat.internal
		JOIN contacts c ON c.id = cc.contact_id
		WHERE cc.conversation_id = $1 AND c.email = $2 AND NOT c.blocked
		ORDER BY c.role = 'user' DESC, c.seq DESC LIMIT 1`
	if lock {
		query += " FOR SHARE OF c"
	}
	err := tx.QueryRow(ctx, query, convID, lowerEmail).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	return id, err == nil, err
}

func candidateMessageIDs(msg ParsedMessage) []string {
	var out []string
	if msg.InReplyTo != "" {
		out = append(out, msg.InReplyTo)
	}
	// Walk References from newest (rightmost per RFC 5322) to oldest.
	for i := len(msg.References) - 1; i >= 0; i-- {
		ref := msg.References[i]
		if ref != "" && !slices.Contains(out, ref) {
			out = append(out, ref)
		}
	}
	return out
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
