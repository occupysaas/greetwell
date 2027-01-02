package contacts

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/greetwell/internal/audit"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

// deleteContact deletes everything of a contact.
func (s *Service) deleteContact(w http.ResponseWriter, r *http.Request, u auth.User) error {
	external, err := deleteOne(r.Context(), s.DB, u.Actor(), r.PathValue("contact_id"))
	if errors.Is(err, pgx.ErrNoRows) {
		return errContact
	}
	if err != nil {
		return err
	}
	yes := true
	httpapi.JSON(w, http.StatusOK, reference{Type: "contact", ID: r.PathValue("contact_id"), ExternalID: external, Deleted: &yes})
	return nil
}

// deleteOne deletes a contact. A trigger takes care of the conversations. It returns
// pgx.ErrNoRows if there is none.
func deleteOne(ctx context.Context, db *pgxpool.Pool, by audit.Actor, id string) (external *string, err error) {
	var merged []string
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if err := lockConversations(ctx, tx, id); err != nil {
			return err
		}
		// The lock keeps another from being merged into it meanwhile.
		if err := tx.QueryRow(ctx, "SELECT external_id FROM contacts WHERE id = $1 FOR UPDATE", id).Scan(&external); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, "SELECT ARRAY(SELECT id FROM merged_contacts WHERE into_id = $1)", id).Scan(&merged); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM contacts WHERE id = $1", id); err != nil {
			return err
		}
		if err := invalidateSegmentCounts(ctx, tx, "contact"); err != nil {
			return err
		}
		// The entries about merging may be gone from the log by now.
		e := audit.Entry{Action: audit.ContactDeleted, Subject: id}
		for _, one := range merged {
			e.Changes.Text("merged", one, "")
		}
		return audit.Record(ctx, tx, by, e)
	})
	if err != nil {
		return nil, err
	}
	// For whoever restores a backup from before this: see docs/privacy.md. Those that were
	// merged into it are contacts of their own there.
	for _, one := range append(merged, id) {
		slog.Info("a contact was deleted", "contact", one)
	}
	return external, nil
}

var isID = regexp.MustCompile("^[0-9a-f]{24}$")

// DeleteAll deletes the contacts whose ids in has, one on each line. Lines that begin with #
// say something to people. It checks all of them before it deletes any, and leaves out
// those that don't exist.
func DeleteAll(ctx context.Context, db *pgxpool.Pool, in io.Reader) (deleted, all int, err error) {
	var ids []string
	lines := bufio.NewScanner(in)
	for n := 1; lines.Scan(); n++ {
		id := strings.TrimSpace(lines.Text())
		if id == "" || strings.HasPrefix(id, "#") {
			continue
		}
		if !isID.MatchString(id) {
			return 0, 0, fmt.Errorf("line %d isn't the id of a contact: nothing was deleted", n)
		}
		ids = append(ids, id)
	}
	if err := lines.Err(); err != nil {
		return 0, 0, err
	}
	// Backup lists are sorted. Decide which Back-office tickets go before
	// deleting any contact can remove the evidence of who shared them.
	if _, err := db.Exec(ctx, `DELETE FROM conversations c USING tickets t,ticket_types k,conversation_contacts owner
        WHERE c.internal AND t.conversation_id=c.id AND k.id=t.type AND k.category='Back-office'
          AND owner.conversation_id=c.id AND owner.contact_id=ANY($1)
          AND NOT EXISTS (SELECT FROM ticket_links l JOIN conversation_contacts cc ON cc.conversation_id=l.conversation
              WHERE l.ticket=c.id AND NOT (cc.contact_id=ANY($1)))`, ids); err != nil {
		return 0, len(ids), err
	}
	for _, id := range ids {
		switch _, err := deleteOne(ctx, db, audit.Command, id); {
		case err == nil:
			deleted++
		case !errors.Is(err, pgx.ErrNoRows):
			return deleted, len(ids), err
		}
	}
	return deleted, len(ids), nil
}
