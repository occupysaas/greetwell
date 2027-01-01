package widget

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/api"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/contacts"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

func (s *Service) networks(w http.ResponseWriter, r *http.Request, _ auth.User) error {
	var out api.WidgetNetworks
	out.Hidden = s.Auth.Network(r) == ""
	err := s.DB.QueryRow(r.Context(), `SELECT coalesce(json_agg(g ORDER BY g.id::bigint DESC), '[]') FROM (
		SELECT max(b.id)::text AS id, extract(epoch FROM max(b.until))::bigint AS until,
			json_agg(json_build_object(
				'contact', CASE WHEN c.id IS NOT NULL THEN json_strip_nulls(json_build_object('id',c.id,'name',c.name)) END,
				'by', u.name, 'until', extract(epoch FROM b.until)::bigint
			) ORDER BY b.id DESC) AS blocks
		FROM network_blocks b LEFT JOIN contacts c ON c.id=b.contact_id LEFT JOIN users u ON u.number=b.by
		WHERE b.until>now() GROUP BY b.network
	) g`).Scan(&out.Networks)
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, out)
	return nil
}

func (s *Service) lift(w http.ResponseWriter, r *http.Request, u auth.User) error {
	id, ok := httpapi.ParseID(r.PathValue("id"))
	if !ok {
		return httpapi.Fail(404, "No such block.")
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error { return contacts.LiftNetwork(ctx, tx, u, id) })
	if errors.Is(err, pgx.ErrNoRows) {
		return httpapi.Fail(404, "No such block.")
	}
	if err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}
