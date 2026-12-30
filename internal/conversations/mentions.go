package conversations

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/httpapi"
	"github.com/occupysaas/greetwell/internal/notifications"
)

type colleague struct {
	named
	Email string `json:"email"`
}

// mostMentions is for one note.
const mostMentions = 20

// colleagues are the others who see a conversation, by name. Nobody else can be
// mentioned in it, because a mention never gives anyone access.
func colleagues(ctx context.Context, db querier, u auth.User, id int64) ([]colleague, error) {
	everyone, err := auth.Active(ctx, db)
	if err != nil {
		return nil, err
	}
	known := map[int64]auth.User{}
	var each []string
	for _, one := range everyone {
		if one.Number != u.Number && one.Access.NeedConversations() == nil {
			known[one.Number] = one
			each = append(each, fmt.Sprintf("(%d::bigint, %s)", one.Number, one.Access.ConversationsSQL("c", one.Number)))
		}
	}
	if len(each) == 0 {
		return nil, nil
	}
	rows, err := db.Query(ctx, `SELECT v.person FROM conversations c CROSS JOIN LATERAL (VALUES `+strings.Join(each, ", ")+`) v (person, sees)
		JOIN users u ON u.number = v.person WHERE c.id = $1 AND v.sees ORDER BY lower(u.name), v.person`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (colleague, error) {
		var number int64
		err := r.Scan(&number)
		return colleague{named{ID: strconv.FormatInt(number, 10), Name: known[number].Name}, known[number].Email}, err
	})
}

func (s *Service) listColleagues(w http.ResponseWriter, r *http.Request, u auth.User) error {
	if err := s.CanSee(r.Context(), u, r.PathValue("id")); err != nil {
		return err
	}
	id, _ := httpapi.ParseID(r.PathValue("id"))
	found, err := colleagues(r.Context(), s.DB, u, id)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"colleagues": append([]colleague{}, found...)})
	return nil
}

// note writes a note and who is mentioned in it, both or neither.
func (s *Service) note(w http.ResponseWriter, r *http.Request, u auth.User) error {
	body, err := httpapi.ReadKnownUpTo[struct {
		Text     string         `json:"text"`
		Files    []attachedFile `json:"files"`
		Mentions []string       `json:"mentions"`
	}](w, r, largestReply)
	if err != nil {
		return err
	}
	wrong := compat.Problems{}
	if len(body.Mentions) > mostMentions {
		wrong["mentions"] = fmt.Sprintf("There can be at most %d.", mostMentions)
	}
	c := content{AttachmentFiles: body.Files}
	if strings.TrimSpace(body.Text) != "" {
		escaped := html.EscapeString(body.Text)
		c.Body = compat.Field[string]{Sent: true, Value: &escaped}
	}
	p, err := s.read(r.Context(), c, wrong)
	var refused *httpapi.Error
	if errors.As(err, &refused) {
		for from, to := range map[string]string{"body": "text", "attachment_files": "files"} {
			if message, ok := refused.Fields[from]; ok {
				delete(refused.Fields, from)
				refused.Fields[to] = message
			}
		}
	}
	if err != nil {
		return err
	}
	if p.body == nil && p.files == nil {
		return httpapi.Invalid(map[string]string{"text": "It is missing."})
	}
	p.kind, p.author = "note", teammate(u.Number)
	id, _ := httpapi.ParseID(r.PathValue("id"))
	ctx := r.Context()
	var written int64
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		t, err := open(ctx, tx, id, u.Access.ConversationsSQL("c", u.Number))
		if err != nil {
			return err
		}
		names := map[string]string{}
		if len(body.Mentions) > 0 {
			able, err := colleagues(ctx, tx, u, id)
			if err != nil {
				return err
			}
			for _, one := range able {
				names[one.ID] = one.Name
			}
		}
		for _, person := range body.Mentions {
			if names[person] == "" {
				return httpapi.Invalid(map[string]string{"mentions": "Someone in it can't see this conversation."})
			}
		}
		if written, err = t.add(ctx, tx, p); err != nil {
			return err
		}
		var people []int64
		for _, person := range body.Mentions {
			number, _ := httpapi.ParseID(person)
			if _, err := tx.Exec(ctx, "INSERT INTO mentions (part_id, conversation_id, person, name) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING", written, id, number, names[person]); err != nil {
				return err
			}
			people = append(people, number)
		}
		if err := t.store(ctx, tx); err != nil {
			return err
		}
		return notifications.Tell(ctx, tx, notifications.News{Conversation: id, Part: written, Kind: notifications.Mention, To: people})
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusCreated, map[string]any{"id": strconv.FormatInt(written, 10)})
	return nil
}

// saw clears one's own mentions and notifications about a conversation.
func (s *Service) saw(w http.ResponseWriter, r *http.Request, u auth.User) error {
	if err := s.CanSee(r.Context(), u, r.PathValue("id")); err != nil {
		return err
	}
	id, _ := httpapi.ParseID(r.PathValue("id"))
	ctx := r.Context()
	if err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "UPDATE mentions SET seen_at = now() WHERE conversation_id = $1 AND person = $2 AND seen_at IS NULL", id, u.Number); err != nil {
			return err
		}
		return notifications.Looked(ctx, tx, u.Number, id)
	}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type byState struct {
	Open    int `json:"open"`
	Snoozed int `json:"snoozed"`
	Closed  int `json:"closed"`
}

// unseen counts the conversations with mentions of u that u hasn't looked at.
func (s *Service) unseen(ctx context.Context, u auth.User) (n byState, err error) {
	err = s.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE c.state = 'open'), count(*) FILTER (WHERE c.state = 'snoozed'), count(*) FILTER (WHERE c.state = 'closed')
		FROM conversations c WHERE c.id IN (SELECT m.conversation_id FROM mentions m WHERE m.person = $1 AND m.seen_at IS NULL) AND `+u.Access.ConversationsSQL("c", u.Number), u.Number).
		Scan(&n.Open, &n.Snoozed, &n.Closed)
	return
}
