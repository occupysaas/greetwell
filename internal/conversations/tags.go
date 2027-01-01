package conversations

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/contacts"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

func tagErrors(r *http.Request) (string, *httpapi.Error, *httpapi.Error) {
	if r.PathValue("ticket_id") != "" {
		return "EXISTS(SELECT FROM tickets WHERE conversation_id=c.id) AND ", noTicket, &httpapi.Error{Status: 404, Code: "tag_not_found", Message: errTag.Message}
	}
	return "", errConversation, errTag
}

var errTag = &httpapi.Error{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such tag."}

func parseIDRaw(raw json.RawMessage) (int64, bool) {
	text := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	return httpapi.ParseID(text)
}

// attachTag attaches a tag to a conversation that u may see.
// Hidden conversations return 404 (Decision 28).
func (s *Service) attachTag(w http.ResponseWriter, r *http.Request, u auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		ID      json.RawMessage `json:"id"`
		AdminID json.RawMessage `json:"admin_id"`
	}](w, r)
	if err != nil {
		return err
	}
	tagID, ok := parseIDRaw(body.ID)
	if !ok {
		return httpapi.Invalid(map[string]string{"id": "Send the id of the tag."})
	}
	adminID := u.Number
	if len(strings.TrimSpace(string(body.AdminID))) > 0 {
		parsed, ok := parseIDRaw(body.AdminID)
		if !ok {
			return httpapi.Invalid(map[string]string{"admin_id": "Send the id of a teammate."})
		}
		adminID = parsed
	}
	condition, missing, missingTag := tagErrors(r)
	convID := pathID(r)
	if convID == 0 {
		return missing
	}
	var out contacts.ShownTag
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		var visible bool
		if err := tx.QueryRow(r.Context(), "SELECT EXISTS (SELECT FROM conversations c WHERE c.id = $1 AND "+condition+u.Access.ConversationsSQL("c", u.Number)+" FOR UPDATE)", convID).Scan(&visible); err != nil {
			return err
		}
		if !visible {
			return missing
		}
		var adminExists bool
		if err := tx.QueryRow(r.Context(), "SELECT EXISTS (SELECT FROM users WHERE number = $1)", adminID).Scan(&adminExists); err != nil {
			return err
		}
		if !adminExists {
			return httpapi.Invalid(map[string]string{"admin_id": "There is no such teammate."})
		}
		var tagName string
		if err := tx.QueryRow(r.Context(), "SELECT name FROM tags WHERE id = $1", tagID).Scan(&tagName); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return missingTag
			}
			return err
		}
		var appliedAt time.Time
		var appliedBy *int64
		if err := tx.QueryRow(r.Context(), `INSERT INTO conversation_tags (conversation_id, tag_id, applied_by)
			VALUES ($1, $2, $3)
			ON CONFLICT (conversation_id, tag_id) DO UPDATE SET conversation_id = conversation_tags.conversation_id
			RETURNING applied_at, applied_by`, convID, tagID, adminID).Scan(&appliedAt, &appliedBy); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), "UPDATE conversations SET updated_at = now() WHERE id = $1", convID); err != nil {
			return err
		}
		at := appliedAt.Unix()
		out = contacts.ShownTag{Type: "tag", ID: strconv.FormatInt(tagID, 10), Name: tagName, AppliedAt: &at}
		if appliedBy != nil {
			out.AppliedBy = &contacts.TagRef{Type: "admin", ID: strconv.FormatInt(*appliedBy, 10)}
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, out)
	return nil
}

// detachTag removes a tag from a conversation that u may see.
// Hidden conversations return 404 (Decision 28).
func (s *Service) detachTag(w http.ResponseWriter, r *http.Request, u auth.User) error {
	// DELETE /conversations/{conversation_id}/tags/{tag_id} may carry an optional JSON body with admin_id.
	if r.Body != nil && r.ContentLength != 0 {
		var body struct {
			AdminID json.RawMessage `json:"admin_id"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, http.ErrBodyReadAfterClose) {
			return httpapi.Fail(http.StatusBadRequest, "The request body isn't valid JSON.")
		}
	}
	condition, missing, missingTag := tagErrors(r)
	convID := pathID(r)
	if convID == 0 {
		return missing
	}
	tagID, ok := httpapi.ParseID(r.PathValue("tag_id"))
	if !ok {
		return missingTag
	}
	var out contacts.ShownTag
	err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		var visible bool
		if err := tx.QueryRow(r.Context(), "SELECT EXISTS (SELECT FROM conversations c WHERE c.id = $1 AND "+condition+u.Access.ConversationsSQL("c", u.Number)+" FOR UPDATE)", convID).Scan(&visible); err != nil {
			return err
		}
		if !visible {
			return missing
		}
		var tagName string
		if err := tx.QueryRow(r.Context(), "SELECT name FROM tags WHERE id = $1", tagID).Scan(&tagName); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return missingTag
			}
			return err
		}
		res, err := tx.Exec(r.Context(), "DELETE FROM conversation_tags WHERE conversation_id = $1 AND tag_id = $2", convID, tagID)
		if err != nil {
			return err
		}
		if res.RowsAffected() == 0 {
			return missingTag
		}
		if _, err := tx.Exec(r.Context(), "UPDATE conversations SET updated_at = now() WHERE id = $1", convID); err != nil {
			return err
		}
		out = contacts.ShownTag{Type: "tag", ID: strconv.FormatInt(tagID, 10), Name: tagName}
		return nil
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, out)
	return nil
}
