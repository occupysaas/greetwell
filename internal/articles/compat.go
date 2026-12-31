package articles

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

type compatHelpCenter struct {
	ID              string  `json:"id"`
	WorkspaceID     string  `json:"workspace_id"`
	CreatedAt       int64   `json:"created_at"`
	UpdatedAt       int64   `json:"updated_at"`
	Identifier      string  `json:"identifier"`
	WebsiteTurnedOn bool    `json:"website_turned_on"`
	DisplayName     string  `json:"display_name"`
	URL             string  `json:"url"`
	CustomDomain    *string `json:"custom_domain"`
}

func (s *Service) toCompatHelpCenter(r *http.Request, hc helpCenterRow) compatHelpCenter {
	return compatHelpCenter{
		ID:              formatID(hc.ID),
		WorkspaceID:     compat.Workspace,
		CreatedAt:       hc.CreatedAt.Unix(),
		UpdatedAt:       hc.UpdatedAt.Unix(),
		Identifier:      hc.Identifier,
		WebsiteTurnedOn: hc.WebsiteTurnedOn,
		DisplayName:     hc.DisplayName,
		URL:             s.publicURL(r, "/help/"),
		CustomDomain:    nil,
	}
}

type compatCollection struct {
	ID                string  `json:"id"`
	WorkspaceID       string  `json:"workspace_id"`
	Name              string  `json:"name"`
	Description       *string `json:"description"`
	CreatedAt         int64   `json:"created_at"`
	UpdatedAt         int64   `json:"updated_at"`
	URL               *string `json:"url"`
	Icon              *string `json:"icon"`
	Order             int     `json:"order"`
	DefaultLocale     string  `json:"default_locale"`
	TranslatedContent any     `json:"translated_content"`
	ParentID          *string `json:"parent_id"`
	HelpCenterID      *int64  `json:"help_center_id"`
}

func (s *Service) toCompatCollection(r *http.Request, c collectionRow) compatCollection {
	var desc *string
	if c.Description != "" {
		d := c.Description
		desc = &d
	}
	u := s.publicURL(r, "/help/collections/"+c.Slug)
	var parentID *string
	if c.ParentID != nil {
		p := formatID(*c.ParentID)
		parentID = &p
	}
	hcID := c.HelpCenterID
	return compatCollection{
		ID:                formatID(c.ID),
		WorkspaceID:       compat.Workspace,
		Name:              c.Name,
		Description:       desc,
		CreatedAt:         c.CreatedAt.Unix(),
		UpdatedAt:         c.UpdatedAt.Unix(),
		URL:               &u,
		Icon:              nil,
		Order:             c.Position,
		DefaultLocale:     "en",
		TranslatedContent: nil,
		ParentID:          parentID,
		HelpCenterID:      &hcID,
	}
}

type compatArticle struct {
	Type              string  `json:"type"`
	ID                string  `json:"id"`
	WorkspaceID       string  `json:"workspace_id"`
	Title             string  `json:"title"`
	Description       *string `json:"description"`
	Body              *string `json:"body"`
	AuthorID          int64   `json:"author_id"`
	State             string  `json:"state"`
	CreatedAt         int64   `json:"created_at"`
	UpdatedAt         int64   `json:"updated_at"`
	URL               *string `json:"url"`
	ParentID          *int64  `json:"parent_id"`
	ParentIDs         []int64 `json:"parent_ids"`
	ParentType        *string `json:"parent_type"`
	DefaultLocale     string  `json:"default_locale"`
	TranslatedContent any     `json:"translated_content"`
	Statistics        any     `json:"statistics,omitempty"`
}

func (s *Service) toCompatArticle(ctx context.Context, r *http.Request, a articleRow, includeStats bool) (compatArticle, error) {
	ancestors, err := s.collectionAncestors(ctx, a.CollectionID)
	if err != nil {
		return compatArticle{}, err
	}
	var desc *string
	if a.Description != "" {
		d := a.Description
		desc = &d
	}
	var body *string
	if a.BodyHTML != "" {
		b := a.BodyHTML
		body = &b
	}
	var u *string
	if a.State == "published" {
		link := s.publicURL(r, "/help/articles/"+a.Slug)
		u = &link
	}
	var parentType *string
	if a.CollectionID != nil {
		pt := "collection"
		parentType = &pt
	}
	out := compatArticle{
		Type:              "article",
		ID:                formatID(a.ID),
		WorkspaceID:       compat.Workspace,
		Title:             a.Title,
		Description:       desc,
		Body:              body,
		AuthorID:          a.AuthorID,
		State:             a.State,
		CreatedAt:         a.CreatedAt.Unix(),
		UpdatedAt:         a.UpdatedAt.Unix(),
		URL:               u,
		ParentID:          a.CollectionID,
		ParentIDs:         ancestors,
		ParentType:        parentType,
		DefaultLocale:     "en",
		TranslatedContent: nil,
	}
	if includeStats {
		out.Statistics = nil
	}
	return out, nil
}

// --- Help Centers ---

func (s *Service) compatListHelpCenters(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	rows, err := s.DB.Query(r.Context(), `SELECT id, identifier, display_name, website_turned_on, default_locale, created_at, updated_at
		FROM help_centers ORDER BY id`)
	if err != nil {
		return err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (helpCenterRow, error) {
		var hc helpCenterRow
		err := row.Scan(&hc.ID, &hc.Identifier, &hc.DisplayName, &hc.WebsiteTurnedOn, &hc.DefaultLocale, &hc.CreatedAt, &hc.UpdatedAt)
		return hc, err
	})
	if err != nil {
		return err
	}
	data := make([]compatHelpCenter, 0, len(list))
	for _, hc := range list {
		data = append(data, s.toCompatHelpCenter(r, hc))
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"type": "list", "data": data})
	return nil
}

func (s *Service) compatRetrieveHelpCenter(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	id, ok := parsePathID(r, "help_center_id")
	if !ok {
		return errHelpCenter
	}
	hc, err := s.loadHelpCenter(r.Context(), id)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, s.toCompatHelpCenter(r, hc))
	return nil
}

// --- Collections ---

func (s *Service) compatListCollections(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	q := httpapi.ReadQuery(r)
	part := compat.ReadPart(q, compatDefaultPerPage)
	if err := q.Err(); err != nil {
		return err
	}
	all, err := s.listAllCollectionRows(r.Context())
	if err != nil {
		return err
	}
	total := len(all)
	start := (part.Page - 1) * part.Size
	if part.After > 0 {
		start = total
		for i, c := range all {
			if c.ID == part.After {
				start = i + 1
				break
			}
		}
	}
	if start > total {
		start = total
	}
	end := min(total, start+part.Size)
	slice := all[start:end]
	data := make([]compatCollection, 0, len(slice))
	var lastID int64
	for _, c := range slice {
		data = append(data, s.toCompatCollection(r, c))
		lastID = c.ID
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{
		"type":        "list",
		"pages":       part.Pages(total, start, len(data), lastID),
		"total_count": total,
		"data":        data,
	})
	return nil
}

func (s *Service) compatRetrieveCollection(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	id, ok := parsePathID(r, "collection_id")
	if !ok {
		return errCollection
	}
	c, err := s.loadCollectionRow(r.Context(), s.DB, id)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, s.toCompatCollection(r, c))
	return nil
}

func (s *Service) compatCreateCollection(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		Name              string               `json:"name"`
		Description       compat.Field[string] `json:"description"`
		TranslatedContent json.RawMessage      `json:"translated_content"`
		ParentID          flexID               `json:"parent_id"`
		HelpCenterID      flexID               `json:"help_center_id"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := compat.Problems{}
	name := cleanLine(body.Name)
	if name == "" {
		wrong["name"] = "It is missing."
	} else if utf8.RuneCountInString(name) > longestTitle {
		wrong["name"] = fmt.Sprintf("It can have at most %d characters.", longestTitle)
	}
	var desc *string
	wrong.Text("description", body.Description, longestCollDesc, &desc)
	if hasNonEmptyJSON(body.TranslatedContent) {
		wrong["translated_content"] = "Multiple languages aren't supported yet."
	}
	hcID := defaultHelpCenterID
	if body.HelpCenterID.Sent && body.HelpCenterID.Value != nil {
		hcID = *body.HelpCenterID.Value
	}
	if err := wrong.Err(); err != nil {
		return err
	}
	descVal := ""
	if desc != nil {
		descVal = *desc
	}
	var created collectionRow
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		var hcExists bool
		if err := tx.QueryRow(r.Context(), "SELECT EXISTS (SELECT FROM help_centers WHERE id = $1)", hcID).Scan(&hcExists); err != nil {
			return err
		}
		if !hcExists {
			return httpapi.Invalid(map[string]string{"help_center_id": "There is no such help center."})
		}
		var count int
		if err := tx.QueryRow(r.Context(), "SELECT count(*) FROM help_collections WHERE help_center_id = $1", hcID).Scan(&count); err != nil {
			return err
		}
		if count >= mostCollections {
			return httpapi.Fail(http.StatusUnprocessableEntity, fmt.Sprintf("There can be at most %d collections.", mostCollections))
		}
		if err := checkCollectionParent(r.Context(), tx, hcID, 0, body.ParentID.Value); err != nil {
			return err
		}
		slug, err := uniqueSlug(r.Context(), tx, "help_collections", hcID, 0, makeSlug(name, "collection"))
		if err != nil {
			return err
		}
		var nextPos int
		if err := tx.QueryRow(r.Context(), "SELECT coalesce(max(position), -1) + 1 FROM help_collections WHERE help_center_id = $1", hcID).Scan(&nextPos); err != nil {
			return err
		}
		var id int64
		if err := tx.QueryRow(r.Context(), `INSERT INTO help_collections (help_center_id, parent_id, name, description, slug, position)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`, hcID, body.ParentID.Value, name, descVal, slug, nextPos).Scan(&id); err != nil {
			return err
		}
		created, err = s.loadCollectionRow(r.Context(), tx, id)
		return err
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, s.toCompatCollection(r, created))
	return nil
}

func (s *Service) compatUpdateCollection(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	id, ok := parsePathID(r, "collection_id")
	if !ok {
		return errCollection
	}
	body, err := httpapi.ReadKnown[struct {
		Name              compat.Field[string] `json:"name"`
		Description       compat.Field[string] `json:"description"`
		TranslatedContent json.RawMessage      `json:"translated_content"`
		ParentID          flexID               `json:"parent_id"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := compat.Problems{}
	if hasNonEmptyJSON(body.TranslatedContent) {
		wrong["translated_content"] = "Multiple languages aren't supported yet."
	}
	if err := wrong.Err(); err != nil {
		return err
	}
	var updated collectionRow
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		cur, err := s.loadCollectionRow(r.Context(), tx, id)
		if err != nil {
			return err
		}
		name := cur.Name
		if body.Name.Sent {
			if body.Name.Value == nil || cleanLine(*body.Name.Value) == "" {
				return httpapi.Invalid(map[string]string{"name": "It is missing."})
			}
			name = cleanLine(*body.Name.Value)
			if utf8.RuneCountInString(name) > longestTitle {
				return httpapi.Invalid(map[string]string{"name": fmt.Sprintf("It can have at most %d characters.", longestTitle)})
			}
		}
		desc := cur.Description
		if body.Description.Sent {
			var d *string
			p := compat.Problems{}
			p.Text("description", body.Description, longestCollDesc, &d)
			if err := p.Err(); err != nil {
				return err
			}
			if d != nil {
				desc = *d
			} else {
				desc = ""
			}
		}
		parentID := cur.ParentID
		if body.ParentID.Sent {
			parentID = body.ParentID.Value
			if err := checkCollectionParent(r.Context(), tx, cur.HelpCenterID, cur.ID, parentID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `UPDATE help_collections
			SET name = $2, description = $3, parent_id = $4, updated_at = now()
			WHERE id = $1`, id, name, desc, parentID); err != nil {
			return err
		}
		updated, err = s.loadCollectionRow(r.Context(), tx, id)
		return err
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, s.toCompatCollection(r, updated))
	return nil
}

func (s *Service) compatDeleteCollection(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	id, ok := parsePathID(r, "collection_id")
	if !ok {
		return errCollection
	}
	tag, err := s.DB.Exec(r.Context(), "DELETE FROM help_collections WHERE id = $1", id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errCollection
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"id": formatID(id), "object": "collection", "deleted": true})
	return nil
}

// --- Articles ---

func (s *Service) compatListArticles(w http.ResponseWriter, r *http.Request, u auth.User) error {
	q := httpapi.ReadQuery(r)
	part := compat.ReadPart(q, compatDefaultPerPage)
	if err := q.Err(); err != nil {
		return err
	}
	includeDrafts := canWrite(u)
	where := "true"
	if !includeDrafts {
		where = "a.state = 'published'"
	}
	var total int
	if err := s.DB.QueryRow(r.Context(), "SELECT count(*) FROM help_articles a WHERE "+where).Scan(&total); err != nil {
		return err
	}
	args := &compat.Query{}
	cond := where
	offset := (part.Page - 1) * part.Size
	before := offset
	if part.After > 0 {
		cond += " AND a.id > " + args.Arg(part.After)
		offset = 0
		if err := s.DB.QueryRow(r.Context(), "SELECT count(*) FROM help_articles a WHERE "+where+" AND a.id <= $1", part.After).Scan(&before); err != nil {
			return err
		}
	}
	sql := fmt.Sprintf(`SELECT a.id, a.help_center_id, a.collection_id, c.name, a.author_id, u.name,
			a.title, a.slug, a.description, a.body_html, a.body_text, a.state, a.position,
			a.published_at, a.created_at, a.updated_at
		FROM help_articles a
		LEFT JOIN help_collections c ON c.id = a.collection_id
		JOIN users u ON u.number = a.author_id
		WHERE %s
		ORDER BY a.id
		LIMIT %d OFFSET %d`, cond, part.Size, offset)
	rows, err := s.DB.Query(r.Context(), sql, args.Args...)
	if err != nil {
		return err
	}
	list, err := collectArticles(rows)
	if err != nil {
		return err
	}
	data := make([]compatArticle, 0, len(list))
	var lastID int64
	for _, a := range list {
		item, err := s.toCompatArticle(r.Context(), r, a, false)
		if err != nil {
			return err
		}
		data = append(data, item)
		lastID = a.ID
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{
		"type":        "list",
		"pages":       part.Pages(total, before, len(data), lastID),
		"total_count": total,
		"data":        data,
	})
	return nil
}

func (s *Service) compatRetrieveArticle(w http.ResponseWriter, r *http.Request, u auth.User) error {
	id, ok := parsePathID(r, "article_id")
	if !ok {
		return errArticle
	}
	a, err := s.loadArticleRow(r.Context(), s.DB, id, canWrite(u))
	if err != nil {
		return err
	}
	out, err := s.toCompatArticle(r.Context(), r, a, true)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, out)
	return nil
}

func (s *Service) compatCreateArticle(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		Title             string               `json:"title"`
		Description       compat.Field[string] `json:"description"`
		Body              compat.Field[string] `json:"body"`
		AuthorID          flexID               `json:"author_id"`
		State             compat.Field[string] `json:"state"`
		ParentID          flexID               `json:"parent_id"`
		ParentType        compat.Field[string] `json:"parent_type"`
		TranslatedContent json.RawMessage      `json:"translated_content"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := compat.Problems{}
	title := cleanLine(body.Title)
	if title == "" {
		wrong["title"] = "It is missing."
	} else if utf8.RuneCountInString(title) > longestTitle {
		wrong["title"] = fmt.Sprintf("It can have at most %d characters.", longestTitle)
	}
	if !body.AuthorID.Sent || body.AuthorID.Value == nil {
		wrong["author_id"] = "It is missing."
	}
	var desc *string
	wrong.Text("description", body.Description, longestDescription, &desc)
	rawBody := ""
	if body.Body.Sent && body.Body.Value != nil {
		if utf8.RuneCountInString(*body.Body.Value) > longestBody {
			wrong["body"] = fmt.Sprintf("It can have at most %d characters.", longestBody)
		} else {
			rawBody = *body.Body.Value
		}
	}
	state := "draft"
	if body.State.Sent && body.State.Value != nil && *body.State.Value != "" {
		state = *body.State.Value
	}
	if state != "draft" && state != "published" {
		wrong["state"] = "It must be draft or published."
	}
	if body.ParentType.Sent && body.ParentType.Value != nil && *body.ParentType.Value != "" && *body.ParentType.Value != "collection" {
		wrong["parent_type"] = "Only collection is supported."
	}
	if hasNonEmptyJSON(body.TranslatedContent) {
		wrong["translated_content"] = "Multiple languages aren't supported yet."
	}
	if err := wrong.Err(); err != nil {
		return err
	}
	descVal := ""
	if desc != nil {
		descVal = *desc
	}
	bodyHTML, bodyText := sanitizeBody(rawBody)
	var publishedAt *time.Time
	if state == "published" {
		now := time.Now().UTC()
		publishedAt = &now
	}
	var created articleRow
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		var authorExists bool
		if err := tx.QueryRow(r.Context(), "SELECT EXISTS (SELECT FROM users WHERE number = $1)", *body.AuthorID.Value).Scan(&authorExists); err != nil {
			return err
		}
		if !authorExists {
			return httpapi.Invalid(map[string]string{"author_id": "There is no such teammate."})
		}
		var count int
		if err := tx.QueryRow(r.Context(), "SELECT count(*) FROM help_articles WHERE help_center_id = $1", defaultHelpCenterID).Scan(&count); err != nil {
			return err
		}
		if count >= mostArticles {
			return httpapi.Fail(http.StatusUnprocessableEntity, fmt.Sprintf("There can be at most %d articles.", mostArticles))
		}
		if err := checkCollectionExists(r.Context(), tx, defaultHelpCenterID, body.ParentID.Value, "parent_id"); err != nil {
			return err
		}
		slug, err := uniqueSlug(r.Context(), tx, "help_articles", defaultHelpCenterID, 0, makeSlug(title, "article"))
		if err != nil {
			return err
		}
		var nextPos int
		if err := tx.QueryRow(r.Context(), "SELECT coalesce(max(position), -1) + 1 FROM help_articles WHERE collection_id IS NOT DISTINCT FROM $1", body.ParentID.Value).Scan(&nextPos); err != nil {
			return err
		}
		var id int64
		if err := tx.QueryRow(r.Context(), `INSERT INTO help_articles
			(help_center_id, collection_id, author_id, title, slug, description, body_html, body_text, state, position, published_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING id`,
			defaultHelpCenterID, body.ParentID.Value, *body.AuthorID.Value, title, slug, descVal, bodyHTML, bodyText, state, nextPos, publishedAt).Scan(&id); err != nil {
			return err
		}
		created, err = s.loadArticleRow(r.Context(), tx, id, true)
		return err
	})
	if err != nil {
		return err
	}
	out, err := s.toCompatArticle(r.Context(), r, created, true)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, out)
	return nil
}

func (s *Service) compatUpdateArticle(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	id, ok := parsePathID(r, "article_id")
	if !ok {
		return errArticle
	}
	body, err := httpapi.ReadKnown[struct {
		Title             compat.Field[string] `json:"title"`
		Description       compat.Field[string] `json:"description"`
		Body              compat.Field[string] `json:"body"`
		AuthorID          flexID               `json:"author_id"`
		State             compat.Field[string] `json:"state"`
		ParentID          flexID               `json:"parent_id"`
		ParentType        compat.Field[string] `json:"parent_type"`
		TranslatedContent json.RawMessage      `json:"translated_content"`
	}](w, r)
	if err != nil {
		return err
	}
	wrong := compat.Problems{}
	if body.ParentType.Sent && body.ParentType.Value != nil && *body.ParentType.Value != "" && *body.ParentType.Value != "collection" {
		wrong["parent_type"] = "Only collection is supported."
	}
	if hasNonEmptyJSON(body.TranslatedContent) {
		wrong["translated_content"] = "Multiple languages aren't supported yet."
	}
	if err := wrong.Err(); err != nil {
		return err
	}
	var updated articleRow
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		if err := lockArticle(r.Context(), tx, id); err != nil {
			return err
		}
		cur, err := s.loadArticleRow(r.Context(), tx, id, true)
		if err != nil {
			return err
		}
		title := cur.Title
		if body.Title.Sent {
			if body.Title.Value == nil || cleanLine(*body.Title.Value) == "" {
				return httpapi.Invalid(map[string]string{"title": "It is missing."})
			}
			title = cleanLine(*body.Title.Value)
			if utf8.RuneCountInString(title) > longestTitle {
				return httpapi.Invalid(map[string]string{"title": fmt.Sprintf("It can have at most %d characters.", longestTitle)})
			}
		}
		desc := cur.Description
		if body.Description.Sent {
			var d *string
			p := compat.Problems{}
			p.Text("description", body.Description, longestDescription, &d)
			if err := p.Err(); err != nil {
				return err
			}
			if d != nil {
				desc = *d
			} else {
				desc = ""
			}
		}
		bodyHTML, bodyText := cur.BodyHTML, cur.BodyText
		if body.Body.Sent {
			raw := ""
			if body.Body.Value != nil {
				if utf8.RuneCountInString(*body.Body.Value) > longestBody {
					return httpapi.Invalid(map[string]string{"body": fmt.Sprintf("It can have at most %d characters.", longestBody)})
				}
				raw = *body.Body.Value
			}
			bodyHTML, bodyText = sanitizeBody(raw)
		}
		authorID := cur.AuthorID
		if body.AuthorID.Sent {
			if body.AuthorID.Value == nil {
				return httpapi.Invalid(map[string]string{"author_id": "It is missing."})
			}
			var authorExists bool
			if err := tx.QueryRow(r.Context(), "SELECT EXISTS (SELECT FROM users WHERE number = $1)", *body.AuthorID.Value).Scan(&authorExists); err != nil {
				return err
			}
			if !authorExists {
				return httpapi.Invalid(map[string]string{"author_id": "There is no such teammate."})
			}
			authorID = *body.AuthorID.Value
		}
		state := cur.State
		publishedAt := cur.PublishedAt
		if body.State.Sent && body.State.Value != nil {
			state = *body.State.Value
			if state != "draft" && state != "published" {
				return httpapi.Invalid(map[string]string{"state": "It must be draft or published."})
			}
			if state == "published" && publishedAt == nil {
				now := time.Now().UTC()
				publishedAt = &now
			} else if state == "draft" {
				publishedAt = nil
			}
		}
		collID := cur.CollectionID
		if body.ParentID.Sent {
			collID = body.ParentID.Value
			if err := checkCollectionExists(r.Context(), tx, cur.HelpCenterID, collID, "parent_id"); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `UPDATE help_articles
			SET title = $2, description = $3, body_html = $4, body_text = $5, author_id = $6,
			    state = $7, collection_id = $8, published_at = $9, updated_at = now()
			WHERE id = $1`, id, title, desc, bodyHTML, bodyText, authorID, state, collID, publishedAt); err != nil {
			return err
		}
		updated, err = s.loadArticleRow(r.Context(), tx, id, true)
		return err
	})
	if err != nil {
		return err
	}
	out, err := s.toCompatArticle(r.Context(), r, updated, true)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, out)
	return nil
}

func (s *Service) compatDeleteArticle(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	id, ok := parsePathID(r, "article_id")
	if !ok {
		return errArticle
	}
	tag, err := s.DB.Exec(r.Context(), "DELETE FROM help_articles WHERE id = $1", id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errArticle
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"id": formatID(id), "object": "article", "deleted": true})
	return nil
}

type highlightSpan struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type articleHighlight struct {
	ArticleID          string            `json:"article_id"`
	HighlightedTitle   []highlightSpan   `json:"highlighted_title"`
	HighlightedSummary [][]highlightSpan `json:"highlighted_summary"`
}

var highlightToken = regexp.MustCompile(`[\p{L}\p{N}\p{M}]+`)

func makeHighlightSpans(text string, words []string) []highlightSpan {
	if text == "" {
		return []highlightSpan{}
	}
	if len(words) == 0 {
		return []highlightSpan{{Type: "plain", Text: text}}
	}
	var out []highlightSpan
	appendSpan := func(kind, part string) {
		if part == "" {
			return
		}
		if n := len(out); n > 0 && out[n-1].Type == kind {
			out[n-1].Text += part
			return
		}
		out = append(out, highlightSpan{Type: kind, Text: part})
	}
	at := 0
	for _, loc := range highlightToken.FindAllStringIndex(text, -1) {
		tok := text[loc[0]:loc[1]]
		lower := strings.ToLower(tok)
		matched := false
		for _, w := range words {
			if strings.HasPrefix(lower, w) {
				matched = true
				break
			}
		}
		appendSpan("plain", text[at:loc[0]])
		if matched {
			appendSpan("highlight", tok)
		} else {
			appendSpan("plain", tok)
		}
		at = loc[1]
	}
	appendSpan("plain", text[at:])
	return out
}

func (s *Service) compatSearchArticles(w http.ResponseWriter, r *http.Request, u auth.User) error {
	q := httpapi.ReadQuery(r)
	part := compat.ReadPart(q, compatDefaultPerPage)
	phrase := q.Text("phrase")
	state := q.OneOf("state", "published", "draft")
	var hcID *int64
	if raw := q.Text("help_center_id"); raw != "" {
		id, ok := httpapi.ParseID(raw)
		if !ok {
			q.Wrong("help_center_id", "It must be a whole number.")
		}
		hcID = &id
	}
	highlight := false
	if raw := q.Text("highlight"); raw != "" {
		b, err := strconv.ParseBool(raw)
		if err != nil {
			q.Wrong("highlight", "It must be true or false.")
		}
		highlight = b
	}
	if err := q.Err(); err != nil {
		return err
	}

	words, err := searchWords(r.Context(), s.DB, phrase)
	if err != nil {
		return err
	}
	writer := canWrite(u)
	if !writer && state == "draft" {
		// Non-writers cannot see drafts: empty list (decision 28).
		httpapi.JSON(w, http.StatusOK, map[string]any{
			"type":        "list",
			"total_count": 0,
			"data":        map[string]any{"articles": []compatArticle{}, "highlights": []articleHighlight{}},
			"pages":       part.Pages(0, 0, 0, 0),
		})
		return nil
	}

	args := &compat.Query{}
	conds := []string{"true"}
	if !writer {
		conds = append(conds, "a.state = 'published'")
	} else if state != "" {
		conds = append(conds, "a.state = "+args.Arg(state))
	}
	if hcID != nil {
		conds = append(conds, "a.help_center_id = "+args.Arg(*hcID))
	}
	if len(words) > 0 {
		conds = append(conds, "a.search_words @@ "+args.Arg(tsQuery(words, " & "))+"::text::tsquery")
	}
	where := strings.Join(conds, " AND ")

	var total int
	if err := s.DB.QueryRow(r.Context(), "SELECT count(*) FROM help_articles a WHERE "+where, args.Args...).Scan(&total); err != nil {
		return err
	}

	offset := (part.Page - 1) * part.Size
	before := offset
	pageCond := where
	pageArgs := append([]any{}, args.Args...)
	if part.After > 0 {
		offset = 0
		if err := s.DB.QueryRow(r.Context(), "SELECT count(*) FROM help_articles a WHERE "+where+" AND a.id <= $"+strconv.Itoa(len(args.Args)+1),
			append(append([]any{}, args.Args...), part.After)...).Scan(&before); err != nil {
			return err
		}
		pageArgs = append(pageArgs, part.After)
		pageCond += fmt.Sprintf(" AND a.id > $%d", len(pageArgs))
	}

	sql := fmt.Sprintf(`SELECT a.id, a.help_center_id, a.collection_id, c.name, a.author_id, u.name,
			a.title, a.slug, a.description, a.body_html, a.body_text, a.state, a.position,
			a.published_at, a.created_at, a.updated_at
		FROM help_articles a
		LEFT JOIN help_collections c ON c.id = a.collection_id
		JOIN users u ON u.number = a.author_id
		WHERE %s
		ORDER BY a.id
		LIMIT %d OFFSET %d`, pageCond, part.Size, offset)
	rows, err := s.DB.Query(r.Context(), sql, pageArgs...)
	if err != nil {
		return err
	}
	list, err := collectArticles(rows)
	if err != nil {
		return err
	}

	articlesOut := make([]compatArticle, 0, len(list))
	highlightsOut := make([]articleHighlight, 0)
	var lastID int64
	for _, a := range list {
		item, err := s.toCompatArticle(r.Context(), r, a, true)
		if err != nil {
			return err
		}
		articlesOut = append(articlesOut, item)
		lastID = a.ID
		if highlight {
			summarySource := a.Description
			if summarySource == "" {
				summarySource = buildSnippet(a.BodyText, words)
			}
			highlightsOut = append(highlightsOut, articleHighlight{
				ArticleID:          formatID(a.ID),
				HighlightedTitle:   makeHighlightSpans(a.Title, words),
				HighlightedSummary: [][]highlightSpan{makeHighlightSpans(summarySource, words)},
			})
		}
	}

	dataObj := map[string]any{"articles": articlesOut}
	if highlight {
		dataObj["highlights"] = highlightsOut
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{
		"type":        "list",
		"total_count": total,
		"data":        dataObj,
		"pages":       part.Pages(total, before, len(articlesOut), lastID),
	})
	return nil
}

func collectArticles(rows pgx.Rows) ([]articleRow, error) {
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (articleRow, error) {
		var a articleRow
		err := row.Scan(&a.ID, &a.HelpCenterID, &a.CollectionID, &a.CollectionName, &a.AuthorID, &a.AuthorName,
			&a.Title, &a.Slug, &a.Description, &a.BodyHTML, &a.BodyText, &a.State, &a.Position,
			&a.PublishedAt, &a.CreatedAt, &a.UpdatedAt)
		return a, err
	})
}
