package articles

import (
	"fmt"
	"net/http"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

type appHelpCenter struct {
	ID              string `json:"id"`
	Identifier      string `json:"identifier"`
	DisplayName     string `json:"displayName"`
	WebsiteTurnedOn bool   `json:"websiteTurnedOn"`
	URL             string `json:"url"`
	UpdatedAt       int64  `json:"updatedAt"`
}

func (s *Service) toAppCenter(r *http.Request, hc helpCenterRow) appHelpCenter {
	return appHelpCenter{
		ID:              formatID(hc.ID),
		Identifier:      hc.Identifier,
		DisplayName:     hc.DisplayName,
		WebsiteTurnedOn: hc.WebsiteTurnedOn,
		URL:             s.publicURL(r, "/help/"),
		UpdatedAt:       hc.UpdatedAt.Unix(),
	}
}

type appCollection struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	Description    string  `json:"description"`
	Slug           string  `json:"slug"`
	ParentID       *string `json:"parentId"`
	Position       int     `json:"position"`
	PublishedCount int     `json:"publishedCount"`
	ArticleCount   int     `json:"articleCount"`
	URL            string  `json:"url"`
	CreatedAt      int64   `json:"createdAt"`
	UpdatedAt      int64   `json:"updatedAt"`
}

func (s *Service) toAppCollection(r *http.Request, c collectionRow, writer bool) appCollection {
	var parentID *string
	if c.ParentID != nil {
		p := formatID(*c.ParentID)
		parentID = &p
	}
	articleCount := c.PublishedCount
	if writer {
		articleCount = c.ArticleCount
	}
	return appCollection{
		ID:             formatID(c.ID),
		Name:           c.Name,
		Description:    c.Description,
		Slug:           c.Slug,
		ParentID:       parentID,
		Position:       c.Position,
		PublishedCount: c.PublishedCount,
		ArticleCount:   articleCount,
		URL:            s.publicURL(r, "/help/collections/"+c.Slug),
		CreatedAt:      c.CreatedAt.Unix(),
		UpdatedAt:      c.UpdatedAt.Unix(),
	}
}

type appArticle struct {
	ID             string  `json:"id"`
	Title          string  `json:"title"`
	Slug           string  `json:"slug"`
	Description    string  `json:"description"`
	BodyHTML       string  `json:"bodyHtml"`
	State          string  `json:"state"`
	CollectionID   *string `json:"collectionId"`
	CollectionName *string `json:"collectionName"`
	AuthorID       string  `json:"authorId"`
	AuthorName     string  `json:"authorName"`
	Position       int     `json:"position"`
	URL            *string `json:"url"`
	PublishedAt    *int64  `json:"publishedAt"`
	CreatedAt      int64   `json:"createdAt"`
	UpdatedAt      int64   `json:"updatedAt"`
}

func (s *Service) toAppArticle(r *http.Request, a articleRow) appArticle {
	var collID *string
	if a.CollectionID != nil {
		id := formatID(*a.CollectionID)
		collID = &id
	}
	var u *string
	if a.State == "published" {
		link := s.publicURL(r, "/help/articles/"+a.Slug)
		u = &link
	}
	return appArticle{
		ID:             formatID(a.ID),
		Title:          a.Title,
		Slug:           a.Slug,
		Description:    a.Description,
		BodyHTML:       a.BodyHTML,
		State:          a.State,
		CollectionID:   collID,
		CollectionName: a.CollectionName,
		AuthorID:       formatID(a.AuthorID),
		AuthorName:     a.AuthorName,
		Position:       a.Position,
		URL:            u,
		PublishedAt:    compat.Seconds(a.PublishedAt),
		CreatedAt:      a.CreatedAt.Unix(),
		UpdatedAt:      a.UpdatedAt.Unix(),
	}
}

// --- Help Center settings ---

func (s *Service) appGetCenter(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	hc, err := s.loadHelpCenter(r.Context(), defaultHelpCenterID)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, s.toAppCenter(r, hc))
	return nil
}

func (s *Service) appUpdateCenter(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		DisplayName     string `json:"displayName"`
		WebsiteTurnedOn bool   `json:"websiteTurnedOn"`
	}](w, r)
	if err != nil {
		return err
	}
	name := cleanLine(body.DisplayName)
	if name == "" {
		return httpapi.Invalid(map[string]string{"displayName": "It is missing."})
	}
	if utf8.RuneCountInString(name) > longestTitle {
		return httpapi.Invalid(map[string]string{"displayName": fmt.Sprintf("It can have at most %d characters.", longestTitle)})
	}
	if _, err := s.DB.Exec(r.Context(), `UPDATE help_centers
		SET display_name = $2, website_turned_on = $3, updated_at = now()
		WHERE id = $1`, defaultHelpCenterID, name, body.WebsiteTurnedOn); err != nil {
		return err
	}
	hc, err := s.loadHelpCenter(r.Context(), defaultHelpCenterID)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, s.toAppCenter(r, hc))
	return nil
}

// --- Collections ---

func (s *Service) appListCollections(w http.ResponseWriter, r *http.Request, u auth.User) error {
	rows, err := s.listAllCollectionRows(r.Context())
	if err != nil {
		return err
	}
	writer := canWrite(u)
	out := make([]appCollection, 0, len(rows))
	for _, c := range rows {
		out = append(out, s.toAppCollection(r, c, writer))
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"collections": out})
	return nil
}

func (s *Service) appCreateCollection(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		Name        string               `json:"name"`
		Description compat.Field[string] `json:"description"`
		ParentID    flexID               `json:"parentId"`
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
	if err := wrong.Err(); err != nil {
		return err
	}
	descVal := ""
	if desc != nil {
		descVal = *desc
	}
	var created collectionRow
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		var count int
		if err := tx.QueryRow(r.Context(), "SELECT count(*) FROM help_collections WHERE help_center_id = $1", defaultHelpCenterID).Scan(&count); err != nil {
			return err
		}
		if count >= mostCollections {
			return httpapi.Fail(http.StatusUnprocessableEntity, fmt.Sprintf("There can be at most %d collections.", mostCollections))
		}
		if err := checkCollectionParent(r.Context(), tx, defaultHelpCenterID, 0, body.ParentID.Value); err != nil {
			return err
		}
		slug, err := uniqueSlug(r.Context(), tx, "help_collections", defaultHelpCenterID, 0, makeSlug(name, "collection"))
		if err != nil {
			return err
		}
		var nextPos int
		if err := tx.QueryRow(r.Context(), "SELECT coalesce(max(position), -1) + 1 FROM help_collections WHERE help_center_id = $1", defaultHelpCenterID).Scan(&nextPos); err != nil {
			return err
		}
		var id int64
		if err := tx.QueryRow(r.Context(), `INSERT INTO help_collections (help_center_id, parent_id, name, description, slug, position)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`, defaultHelpCenterID, body.ParentID.Value, name, descVal, slug, nextPos).Scan(&id); err != nil {
			return err
		}
		created, err = s.loadCollectionRow(r.Context(), tx, id)
		return err
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusCreated, s.toAppCollection(r, created, true))
	return nil
}

func (s *Service) appUpdateCollection(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	id, ok := parsePathID(r, "id")
	if !ok {
		return errCollection
	}
	body, err := httpapi.ReadKnown[struct {
		Name        string               `json:"name"`
		Description compat.Field[string] `json:"description"`
		ParentID    flexID               `json:"parentId"`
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
	if err := wrong.Err(); err != nil {
		return err
	}
	var updated collectionRow
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		cur, err := s.loadCollectionRow(r.Context(), tx, id)
		if err != nil {
			return err
		}
		descVal := cur.Description
		if body.Description.Sent {
			if desc != nil {
				descVal = *desc
			} else {
				descVal = ""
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
			WHERE id = $1`, id, name, descVal, parentID); err != nil {
			return err
		}
		updated, err = s.loadCollectionRow(r.Context(), tx, id)
		return err
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, s.toAppCollection(r, updated, true))
	return nil
}

func (s *Service) appDeleteCollection(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	id, ok := parsePathID(r, "id")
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
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) appOrderCollections(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	return s.reorderTable(w, r, "help_collections")
}

// --- Articles ---

func (s *Service) appListArticles(w http.ResponseWriter, r *http.Request, u auth.User) error {
	q := httpapi.ReadQuery(r)
	phrase := q.Text("q")
	state := q.OneOf("state", "published", "draft")
	collRaw := q.Text("collectionId")
	var collFilter *int64
	uncategorized := false
	if collRaw == "none" {
		uncategorized = true
	} else if collRaw != "" {
		id, ok := httpapi.ParseID(collRaw)
		if !ok {
			q.Wrong("collectionId", "It must be a collection id.")
		}
		collFilter = &id
	}
	after := q.Cursor("position")
	if err := q.Err(); err != nil {
		return err
	}

	words, err := searchWords(r.Context(), s.DB, phrase)
	if err != nil {
		return err
	}
	writer := canWrite(u)
	if !writer && state == "draft" {
		httpapi.JSON(w, http.StatusOK, map[string]any{"articles": []appArticle{}, "next": nil})
		return nil
	}

	args := &compat.Query{}
	cond := "true"
	if !writer {
		cond += " AND a.state = 'published'"
	} else if state != "" {
		cond += " AND a.state = " + args.Arg(state)
	}
	if uncategorized {
		cond += " AND a.collection_id IS NULL"
	} else if collFilter != nil {
		cond += " AND a.collection_id = " + args.Arg(*collFilter)
	}
	if len(words) > 0 {
		cond += " AND a.search_words @@ " + args.Arg(tsQuery(words, " & ")) + "::text::tsquery"
	}
	if after != nil {
		cond += fmt.Sprintf(" AND (a.position, a.id) > (%s::int, %s)", args.Arg(after.Value), args.Arg(after.ID))
	}
	sql := fmt.Sprintf(`SELECT a.id, a.help_center_id, a.collection_id, c.name, a.author_id, u.name,
			a.title, a.slug, a.description, a.body_html, a.body_text, a.state, a.position,
			a.published_at, a.created_at, a.updated_at
		FROM help_articles a
		LEFT JOIN help_collections c ON c.id = a.collection_id
		JOIN users u ON u.number = a.author_id
		WHERE %s
		ORDER BY a.position, a.id
		LIMIT %d`, cond, appPageSize+1)
	rows, err := s.DB.Query(r.Context(), sql, args.Args...)
	if err != nil {
		return err
	}
	found, err := collectArticles(rows)
	if err != nil {
		return err
	}
	var next *string
	if len(found) > appPageSize {
		found = found[:appPageSize]
		last := found[appPageSize-1]
		addr := q.Next(w, r, httpapi.Cursor{Sort: "position", Value: fmt.Sprintf("%d", last.Position), ID: last.ID})
		next = &addr
	}
	out := make([]appArticle, 0, len(found))
	for _, a := range found {
		out = append(out, s.toAppArticle(r, a))
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"articles": out, "next": next})
	return nil
}

func (s *Service) appGetArticle(w http.ResponseWriter, r *http.Request, u auth.User) error {
	id, ok := parsePathID(r, "id")
	if !ok {
		return errArticle
	}
	a, err := s.loadArticleRow(r.Context(), s.DB, id, canWrite(u))
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, s.toAppArticle(r, a))
	return nil
}

func (s *Service) appCreateArticle(w http.ResponseWriter, r *http.Request, u auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		Title        string               `json:"title"`
		Description  compat.Field[string] `json:"description"`
		BodyHTML     compat.Field[string] `json:"bodyHtml"`
		State        compat.Field[string] `json:"state"`
		CollectionID flexID               `json:"collectionId"`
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
	var desc *string
	wrong.Text("description", body.Description, longestDescription, &desc)
	rawBody := ""
	if body.BodyHTML.Sent && body.BodyHTML.Value != nil {
		if utf8.RuneCountInString(*body.BodyHTML.Value) > longestBody {
			wrong["bodyHtml"] = fmt.Sprintf("It can have at most %d characters.", longestBody)
		} else {
			rawBody = *body.BodyHTML.Value
		}
	}
	state := "draft"
	if body.State.Sent && body.State.Value != nil && *body.State.Value != "" {
		state = *body.State.Value
	}
	if state != "draft" && state != "published" {
		wrong["state"] = "It must be draft or published."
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
		var count int
		if err := tx.QueryRow(r.Context(), "SELECT count(*) FROM help_articles WHERE help_center_id = $1", defaultHelpCenterID).Scan(&count); err != nil {
			return err
		}
		if count >= mostArticles {
			return httpapi.Fail(http.StatusUnprocessableEntity, fmt.Sprintf("There can be at most %d articles.", mostArticles))
		}
		if err := checkCollectionExists(r.Context(), tx, defaultHelpCenterID, body.CollectionID.Value, "collectionId"); err != nil {
			return err
		}
		slug, err := uniqueSlug(r.Context(), tx, "help_articles", defaultHelpCenterID, 0, makeSlug(title, "article"))
		if err != nil {
			return err
		}
		var nextPos int
		if err := tx.QueryRow(r.Context(), "SELECT coalesce(max(position), -1) + 1 FROM help_articles WHERE collection_id IS NOT DISTINCT FROM $1", body.CollectionID.Value).Scan(&nextPos); err != nil {
			return err
		}
		var id int64
		if err := tx.QueryRow(r.Context(), `INSERT INTO help_articles
			(help_center_id, collection_id, author_id, title, slug, description, body_html, body_text, state, position, published_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING id`,
			defaultHelpCenterID, body.CollectionID.Value, u.Number, title, slug, descVal, bodyHTML, bodyText, state, nextPos, publishedAt).Scan(&id); err != nil {
			return err
		}
		created, err = s.loadArticleRow(r.Context(), tx, id, true)
		return err
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusCreated, s.toAppArticle(r, created))
	return nil
}

func (s *Service) appUpdateArticle(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	id, ok := parsePathID(r, "id")
	if !ok {
		return errArticle
	}
	body, err := httpapi.ReadKnown[struct {
		Title        string               `json:"title"`
		Description  compat.Field[string] `json:"description"`
		BodyHTML     compat.Field[string] `json:"bodyHtml"`
		State        compat.Field[string] `json:"state"`
		CollectionID flexID               `json:"collectionId"`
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
	var desc *string
	wrong.Text("description", body.Description, longestDescription, &desc)
	if body.BodyHTML.Sent && body.BodyHTML.Value != nil && utf8.RuneCountInString(*body.BodyHTML.Value) > longestBody {
		wrong["bodyHtml"] = fmt.Sprintf("It can have at most %d characters.", longestBody)
	}
	if body.State.Sent && body.State.Value != nil && *body.State.Value != "draft" && *body.State.Value != "published" {
		wrong["state"] = "It must be draft or published."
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
		descVal := cur.Description
		if body.Description.Sent {
			if desc != nil {
				descVal = *desc
			} else {
				descVal = ""
			}
		}
		bodyHTML, bodyText := cur.BodyHTML, cur.BodyText
		if body.BodyHTML.Sent {
			raw := ""
			if body.BodyHTML.Value != nil {
				raw = *body.BodyHTML.Value
			}
			bodyHTML, bodyText = sanitizeBody(raw)
		}
		state := cur.State
		publishedAt := cur.PublishedAt
		if body.State.Sent && body.State.Value != nil {
			state = *body.State.Value
			if state == "published" && publishedAt == nil {
				now := time.Now().UTC()
				publishedAt = &now
			} else if state == "draft" {
				publishedAt = nil
			}
		}
		collID := cur.CollectionID
		if body.CollectionID.Sent {
			collID = body.CollectionID.Value
			if err := checkCollectionExists(r.Context(), tx, cur.HelpCenterID, collID, "collectionId"); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `UPDATE help_articles
			SET title = $2, description = $3, body_html = $4, body_text = $5,
			    state = $6, collection_id = $7, published_at = $8, updated_at = now()
			WHERE id = $1`, id, title, descVal, bodyHTML, bodyText, state, collID, publishedAt); err != nil {
			return err
		}
		updated, err = s.loadArticleRow(r.Context(), tx, id, true)
		return err
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, s.toAppArticle(r, updated))
	return nil
}

func (s *Service) appDeleteArticle(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	id, ok := parsePathID(r, "id")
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
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Service) appOrderArticles(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	return s.reorderTable(w, r, "help_articles")
}

func (s *Service) reorderTable(w http.ResponseWriter, r *http.Request, table string) error {
	body, err := httpapi.ReadKnown[struct {
		IDs []string `json:"ids"`
	}](w, r)
	if err != nil {
		return err
	}
	if len(body.IDs) == 0 || len(body.IDs) > 1000 {
		return httpapi.Invalid(map[string]string{"ids": "Provide between 1 and 1000 ids."})
	}
	ids := make([]int64, 0, len(body.IDs))
	seen := map[int64]bool{}
	for _, raw := range body.IDs {
		id, ok := httpapi.ParseID(raw)
		if !ok || seen[id] {
			return httpapi.Invalid(map[string]string{"ids": "Each id must be unique and valid."})
		}
		seen[id] = true
		ids = append(ids, id)
	}
	err = pgx.BeginFunc(r.Context(), s.DB, func(tx pgx.Tx) error {
		// The ids can be a part of the list, such as one page or one collection. They share
		// the places that they have now, and everything else stays where it is.
		if _, err := tx.Exec(r.Context(), "SELECT pg_advisory_xact_lock(hashtext('order:' || $1))", table); err != nil {
			return err
		}
		rows, err := tx.Query(r.Context(), "SELECT id FROM "+pgx.Identifier{table}.Sanitize()+" ORDER BY position, id")
		if err != nil {
			return err
		}
		all, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		ids = slices.DeleteFunc(ids, func(id int64) bool { return !slices.Contains(all, id) })
		next := 0
		for i, id := range all {
			if seen[id] {
				all[i] = ids[next]
				next++
			}
		}
		_, err = tx.Exec(r.Context(), "UPDATE "+pgx.Identifier{table}.Sanitize()+` t SET position = o.place - 1
			FROM unnest($1::bigint[]) WITH ORDINALITY o (id, place)
			WHERE t.id = o.id AND t.position <> o.place - 1`, all)
		return err
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// --- Public widget search ---

type widgetArticle struct {
	ID             string  `json:"id"`
	Title          string  `json:"title"`
	Description    string  `json:"description"`
	Slug           string  `json:"slug"`
	URL            string  `json:"url"`
	CollectionName *string `json:"collectionName"`
	Snippet        string  `json:"snippet"`
}

// widgetSearch searches published help articles for the unauthenticated website widget.
// Drafts are NEVER returned, and an offline help center returns an empty list.
func (s *Service) widgetSearch(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Expose-Headers", "Retry-After")
	if err := s.Auth.LimitRead(w, r, "help", "", 0, 6000); err != nil {
		return err
	}
	w.Header().Set("Cross-Origin-Resource-Policy", "cross-origin")
	q := httpapi.ReadQuery(r)
	phrase := q.Text("q")
	limit := q.Int("limit", widgetDefaultLimit, 1, widgetMaxLimit)
	if err := q.Err(); err != nil {
		return err
	}
	hc, err := s.loadHelpCenter(r.Context(), defaultHelpCenterID)
	if err != nil {
		return err
	}
	if !hc.WebsiteTurnedOn {
		httpapi.JSON(w, http.StatusOK, map[string]any{"articles": []widgetArticle{}})
		return nil
	}
	words, err := searchWords(r.Context(), s.DB, phrase)
	if err != nil {
		return err
	}
	var rows pgx.Rows
	if len(words) > 0 {
		rows, err = s.DB.Query(r.Context(), `SELECT a.id, a.title, a.description, a.slug, c.name, a.body_text
			FROM help_articles a
			LEFT JOIN help_collections c ON c.id = a.collection_id
			WHERE a.help_center_id = $1 AND a.state = 'published'
			  AND a.search_words @@ $2::text::tsquery
			ORDER BY ts_rank(a.search_words, $2::text::tsquery) DESC, a.position, a.id
			LIMIT $3`, defaultHelpCenterID, tsQuery(words, " & "), limit)
	} else {
		rows, err = s.DB.Query(r.Context(), `SELECT a.id, a.title, a.description, a.slug, c.name, a.body_text
			FROM help_articles a
			LEFT JOIN help_collections c ON c.id = a.collection_id
			WHERE a.help_center_id = $1 AND a.state = 'published'
			ORDER BY a.position, a.id
			LIMIT $2`, defaultHelpCenterID, limit)
	}
	if err != nil {
		return err
	}
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (widgetArticle, error) {
		var id int64
		var a widgetArticle
		var bodyText string
		err := row.Scan(&id, &a.Title, &a.Description, &a.Slug, &a.CollectionName, &bodyText)
		a.ID = formatID(id)
		a.URL = s.publicURL(r, "/help/articles/"+a.Slug)
		if a.Description != "" && len(words) == 0 {
			a.Snippet = a.Description
		} else {
			a.Snippet = buildSnippet(bodyText, words)
		}
		return a, err
	})
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"articles": append([]widgetArticle{}, found...)})
	return nil
}
