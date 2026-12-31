package contacts

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/occupysaas/greetwell/internal/access"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

const longestTagName = 100

// TagRef is a reference to who applied a tag.
type TagRef struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

// ShownTag is a tag as the compatible API returns it.
type ShownTag struct {
	Type      string  `json:"type"`
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	AppliedAt *int64  `json:"applied_at,omitempty"`
	AppliedBy *TagRef `json:"applied_by,omitempty"`
}

// TagBasic is the short tag form returned by POST /tags and GET /tags/{id}.
type TagBasic struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

var errTag = &httpapi.Error{Status: http.StatusNotFound, Code: "not_found", Message: "There is no such tag."}

func (s *Service) canSeeTags(u auth.User) error {
	if u.Access.Need(access.SeeContacts) == nil || u.Access.NeedConversations() == nil {
		return nil
	}
	return httpapi.Fail(http.StatusForbidden, "Your role doesn't let you see tags.")
}

func (s *Service) listTags(w http.ResponseWriter, r *http.Request, u auth.User) error {
	if err := s.canSeeTags(u); err != nil {
		return err
	}
	rows, err := s.DB.Query(r.Context(), "SELECT id, name FROM tags ORDER BY lower(name), id")
	if err != nil {
		return err
	}
	tags, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ShownTag, error) {
		var id int64
		var name string
		err := row.Scan(&id, &name)
		return ShownTag{Type: "tag", ID: strconv.FormatInt(id, 10), Name: name}, err
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"type": "list", "data": append([]ShownTag{}, tags...)})
	return nil
}

func (s *Service) findTag(w http.ResponseWriter, r *http.Request, u auth.User) error {
	if err := s.canSeeTags(u); err != nil {
		return err
	}
	id, ok := httpapi.ParseID(r.PathValue("tag_id"))
	if !ok {
		return errTag
	}
	var name string
	err := s.DB.QueryRow(r.Context(), "SELECT name FROM tags WHERE id = $1", id).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return errTag
	}
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, TagBasic{Type: "tag", ID: strconv.FormatInt(id, 10), Name: name})
	return nil
}

type tagCompanyEntry struct {
	ID        string `json:"id"`
	CompanyID string `json:"company_id"`
	Untag     bool   `json:"untag"`
}

type tagUserEntry struct {
	ID    string `json:"id"`
	Untag bool   `json:"untag"`
}

// createTag handles all four Intercom POST /tags request forms:
// create/rename ({name} / {id, name}), tag/untag users ({name, users}), and tag/untag companies ({name, companies}).
func (s *Service) createTag(w http.ResponseWriter, r *http.Request, u auth.User) error {
	// Check rights before reading body so a role with no write permissions always gets 403.
	if !u.Administrator && u.Access.Need(edit) != nil && u.Access.Need(access.WriteConversations) != nil {
		return httpapi.Fail(http.StatusForbidden, "Your role doesn't let you create tags.")
	}
	body, err := httpapi.ReadKnown[struct {
		ID        string            `json:"id"`
		Name      string            `json:"name"`
		Users     []tagUserEntry    `json:"users"`
		Companies []tagCompanyEntry `json:"companies"`
	}](w, r)
	if err != nil {
		return err
	}
	name := strings.TrimSpace(body.Name)
	wrong := compat.Problems{}
	if name == "" {
		wrong["name"] = "It is missing."
	} else if utf8.RuneCountInString(name) > longestTagName {
		wrong["name"] = "It can have at most 100 characters."
	}
	if len(body.Users) > 0 && len(body.Companies) > 0 {
		wrong["users"] = "Send either users or companies, not both."
	}
	if err := wrong.Err(); err != nil {
		return err
	}

	// Renaming an existing tag by id affects the whole workspace (including hidden conversations): admin-only.
	if body.ID != "" {
		if !u.Administrator {
			return httpapi.Fail(http.StatusForbidden, "Only administrators can rename tags.")
		}
		id, ok := httpapi.ParseID(body.ID)
		if !ok {
			return errTag
		}
		var updated string
		err := s.DB.QueryRow(r.Context(), "UPDATE tags SET name = $2, updated_at = now() WHERE id = $1 RETURNING name", id, name).Scan(&updated)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.ConstraintName == "tags_name" {
			return httpapi.Fail(http.StatusConflict, "Another tag already has this name.")
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return errTag
		}
		if err != nil {
			return err
		}
		httpapi.JSON(w, http.StatusOK, TagBasic{Type: "tag", ID: strconv.FormatInt(id, 10), Name: updated})
		return nil
	}

	if len(body.Users) > 0 || len(body.Companies) > 0 {
		if err := u.Access.Need(edit); err != nil {
			return err
		}
	} else if u.Access.Need(edit) != nil && u.Access.Need(access.WriteConversations) != nil {
		return httpapi.Fail(http.StatusForbidden, "Your role doesn't let you create tags.")
	}

	var out TagBasic
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		id, storedName, err := ensureTag(r.Context(), tx, name)
		if err != nil {
			return err
		}
		out = TagBasic{Type: "tag", ID: strconv.FormatInt(id, 10), Name: storedName}
		if len(body.Users) > 0 {
			for _, entry := range body.Users {
				if entry.ID == "" {
					return httpapi.Invalid(map[string]string{"users": "Each user must have an id."})
				}
				var known bool
				if err := tx.QueryRow(r.Context(), "SELECT EXISTS (SELECT FROM contacts WHERE id = $1)", entry.ID).Scan(&known); err != nil {
					return err
				}
				if !known {
					return errContact
				}
				if entry.Untag {
					if _, err := tx.Exec(r.Context(), "DELETE FROM contact_tags WHERE contact_id = $1 AND tag_id = $2", entry.ID, id); err != nil {
						return err
					}
				} else {
					if _, err := tx.Exec(r.Context(), "INSERT INTO contact_tags (contact_id, tag_id, applied_by) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING", entry.ID, id, u.Number); err != nil {
						return err
					}
				}
			}
			if err := invalidateSegmentCounts(r.Context(), tx, "contact"); err != nil {
				return err
			}
		}
		if len(body.Companies) > 0 {
			for _, entry := range body.Companies {
				var cid string
				var qerr error
				switch {
				case entry.ID != "":
					qerr = tx.QueryRow(r.Context(), "SELECT id FROM companies WHERE id = $1", entry.ID).Scan(&cid)
				case entry.CompanyID != "":
					qerr = tx.QueryRow(r.Context(), "SELECT id FROM companies WHERE company_id = $1", entry.CompanyID).Scan(&cid)
				default:
					return httpapi.Invalid(map[string]string{"companies": "Each company must have an id or company_id."})
				}
				if errors.Is(qerr, pgx.ErrNoRows) {
					return errCompany
				}
				if qerr != nil {
					return qerr
				}
				if entry.Untag {
					if _, err := tx.Exec(r.Context(), "DELETE FROM company_tags WHERE company_id = $1 AND tag_id = $2", cid, id); err != nil {
						return err
					}
				} else {
					if _, err := tx.Exec(r.Context(), "INSERT INTO company_tags (company_id, tag_id, applied_by) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING", cid, id, u.Number); err != nil {
						return err
					}
				}
			}
			if err := invalidateSegmentCounts(r.Context(), tx, "company"); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, out)
	return nil
}

func ensureTag(ctx context.Context, tx pgx.Tx, name string) (int64, string, error) {
	var id int64
	var stored string
	err := tx.QueryRow(ctx, "SELECT id, name FROM tags WHERE lower(name) = lower($1)", name).Scan(&id, &stored)
	if err == nil {
		return id, stored, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, "", err
	}
	err = tx.QueryRow(ctx, "INSERT INTO tags (name) VALUES ($1) ON CONFLICT (lower(name)) DO UPDATE SET name = tags.name RETURNING id, name", name).Scan(&id, &stored)
	return id, stored, err
}

func (s *Service) deleteTag(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	id, ok := httpapi.ParseID(r.PathValue("tag_id"))
	if !ok {
		return errTag
	}
	err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		tag, err := tx.Exec(r.Context(), "DELETE FROM tags WHERE id = $1", id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errTag
		}
		if err := invalidateSegmentCounts(r.Context(), tx, "contact"); err != nil {
			return err
		}
		return invalidateSegmentCounts(r.Context(), tx, "company")
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{})
	return nil
}

func (s *Service) attachTagToContact(w http.ResponseWriter, r *http.Request, u auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		ID json.RawMessage `json:"id"`
	}](w, r)
	if err != nil {
		return err
	}
	tagID, ok := parseIDRaw(body.ID)
	if !ok {
		return httpapi.Invalid(map[string]string{"id": "Send the id of the tag."})
	}
	contactID := r.PathValue("contact_id")
	var out ShownTag
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(r.Context(), "SELECT EXISTS (SELECT FROM contacts WHERE id = $1)", contactID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return errContact
		}
		var tagName string
		if err := tx.QueryRow(r.Context(), "SELECT name FROM tags WHERE id = $1", tagID).Scan(&tagName); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return errTag
			}
			return err
		}
		var appliedAt time.Time
		var appliedBy *int64
		if err := tx.QueryRow(r.Context(), `INSERT INTO contact_tags (contact_id, tag_id, applied_by)
			VALUES ($1, $2, $3)
			ON CONFLICT (contact_id, tag_id) DO UPDATE SET contact_id = contact_tags.contact_id
			RETURNING applied_at, applied_by`, contactID, tagID, u.Number).Scan(&appliedAt, &appliedBy); err != nil {
			return err
		}
		if err := invalidateSegmentCounts(r.Context(), tx, "contact"); err != nil {
			return err
		}
		at := appliedAt.Unix()
		out = ShownTag{Type: "tag", ID: strconv.FormatInt(tagID, 10), Name: tagName, AppliedAt: &at}
		if appliedBy != nil {
			out.AppliedBy = &TagRef{Type: "admin", ID: strconv.FormatInt(*appliedBy, 10)}
		}
		return nil
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, out)
	return nil
}

func (s *Service) detachTagFromContact(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	contactID := r.PathValue("contact_id")
	tagID, ok := httpapi.ParseID(r.PathValue("tag_id"))
	if !ok {
		return errTag
	}
	var out ShownTag
	err := pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(r.Context(), "SELECT EXISTS (SELECT FROM contacts WHERE id = $1)", contactID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return errContact
		}
		var tagName string
		if err := tx.QueryRow(r.Context(), "SELECT name FROM tags WHERE id = $1", tagID).Scan(&tagName); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return errTag
			}
			return err
		}
		res, err := tx.Exec(r.Context(), "DELETE FROM contact_tags WHERE contact_id = $1 AND tag_id = $2", contactID, tagID)
		if err != nil {
			return err
		}
		if res.RowsAffected() == 0 {
			return errTag
		}
		if err := invalidateSegmentCounts(r.Context(), tx, "contact"); err != nil {
			return err
		}
		out = ShownTag{Type: "tag", ID: strconv.FormatInt(tagID, 10), Name: tagName}
		return nil
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, out)
	return nil
}

func (s *Service) listContactTags(w http.ResponseWriter, r *http.Request) error {
	contactID := r.PathValue("contact_id")
	var exists bool
	if err := s.DB.QueryRow(r.Context(), "SELECT EXISTS (SELECT FROM contacts WHERE id = $1)", contactID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return errContact
	}
	rows, err := s.DB.Query(r.Context(), `SELECT t.id, t.name, l.applied_at, l.applied_by
		FROM contact_tags l JOIN tags t ON t.id = l.tag_id
		WHERE l.contact_id = $1 ORDER BY lower(t.name), t.id`, contactID)
	if err != nil {
		return err
	}
	tags, err := pgx.CollectRows(rows, scanShownTag)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"type": "list", "data": append([]ShownTag{}, tags...)})
	return nil
}

func scanShownTag(row pgx.CollectableRow) (ShownTag, error) {
	var id int64
	var name string
	var appliedAt time.Time
	var appliedBy *int64
	err := row.Scan(&id, &name, &appliedAt, &appliedBy)
	at := appliedAt.Unix()
	out := ShownTag{Type: "tag", ID: strconv.FormatInt(id, 10), Name: name, AppliedAt: &at}
	if appliedBy != nil {
		out.AppliedBy = &TagRef{Type: "admin", ID: strconv.FormatInt(*appliedBy, 10)}
	}
	return out, err
}

func parseIDRaw(raw json.RawMessage) (int64, bool) {
	text := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	return httpapi.ParseID(text)
}

type tagSummary struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Contacts      int    `json:"contacts"`
	Companies     int    `json:"companies"`
	Conversations int    `json:"conversations"`
}

// appTags returns tags with counts scoped strictly to what u may see.
// Conversation counts are always computed live through u.Access.ConversationsSQL — never cached —
// so a restricted role never learns about conversations it cannot open.
func (s *Service) appTags(w http.ResponseWriter, r *http.Request, u auth.User) error {
	if err := s.canSeeTags(u); err != nil {
		return err
	}
	seeContacts := u.Access.Need(access.SeeContacts) == nil
	convCond := u.Access.ConversationsSQL("c", u.Number)
	contactExpr := "0"
	companyExpr := "0"
	if seeContacts {
		contactExpr = "(SELECT count(*) FROM contact_tags ct JOIN contacts c ON c.id = ct.contact_id WHERE ct.tag_id = t.id AND NOT c.archived)"
		companyExpr = "(SELECT count(*) FROM company_tags ft WHERE ft.tag_id = t.id)"
	}
	convExpr := "0"
	if u.Access.NeedConversations() == nil {
		convExpr = "(SELECT count(*) FROM conversation_tags vt JOIN conversations c ON c.id = vt.conversation_id WHERE vt.tag_id = t.id AND " + convCond + ")"
	}
	rows, err := s.DB.Query(r.Context(), `SELECT t.id, t.name, `+contactExpr+`, `+companyExpr+`, `+convExpr+` FROM tags t ORDER BY lower(t.name), t.id`)
	if err != nil {
		return err
	}
	all, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (tagSummary, error) {
		var id int64
		var item tagSummary
		err := row.Scan(&id, &item.Name, &item.Contacts, &item.Companies, &item.Conversations)
		item.ID = strconv.FormatInt(id, 10)
		return item, err
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"tags": append([]tagSummary{}, all...)})
	return nil
}
