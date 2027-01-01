package contacts

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/audit"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

const recentNetwork = "at > now() - interval '24 hours'"

func (s *Service) block(w http.ResponseWriter, r *http.Request, u auth.User) error {
	body, err := httpapi.ReadKnown[struct {
		Network compat.Field[string] `json:"network"`
	}](w, r)
	if err != nil {
		return err
	}
	return s.setBlocked(w, r, u, true, body.Network)
}

func (s *Service) unblock(w http.ResponseWriter, r *http.Request, u auth.User) error {
	return s.setBlocked(w, r, u, false, compat.Field[string]{})
}

func (s *Service) setBlocked(w http.ResponseWriter, r *http.Request, u auth.User, on bool, mark compat.Field[string]) error {
	ctx, id := r.Context(), r.PathValue("id")
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "UPDATE contacts SET blocked=$2, updated_at=now() WHERE id=$1", id, on)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errContact
		}
		if !on {
			return liftContact(ctx, tx, u, id)
		}
		if err := invalidateSegmentCounts(ctx, tx, "contact"); err != nil {
			return err
		}
		if !mark.Sent {
			return nil
		}
		var network []byte
		err = tx.QueryRow(ctx, "SELECT network FROM visitor_networks WHERE contact_id=$1 AND mark=$2 AND "+recentNetwork, id, mark.Value).Scan(&network)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpapi.Fail(409, "network_changed")
		}
		if err != nil {
			return err
		}
		if err := lockNetwork(ctx, tx, network); err != nil {
			return err
		}
		// Every overlapping block carries the first start, even after the first is lifted.
		_, err = tx.Exec(ctx, `INSERT INTO network_blocks(network,contact_id,by,since,until)
			SELECT $1, $2, $3, coalesce(min(since), statement_timestamp()), statement_timestamp()+interval '24 hours'
			FROM network_blocks WHERE network=$1 AND until>statement_timestamp()
			ON CONFLICT(network,contact_id) DO UPDATE SET id=DEFAULT, by=excluded.by, since=excluded.since, until=excluded.until`, network, id, u.Number)
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, u.Actor(), audit.Entry{Action: audit.NetworkBlocked, Subject: id})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}

// A network may be blocked by several contacts at once.
func lockNetwork(ctx context.Context, tx pgx.Tx, network []byte) error {
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended(encode($1::bytea,'hex'),1))", network)
	return err
}

func liftContact(ctx context.Context, tx pgx.Tx, u auth.User, id string) error {
	rows, err := tx.Query(ctx, "SELECT network FROM network_blocks WHERE contact_id=$1 ORDER BY network", id)
	if err != nil {
		return err
	}
	networks, err := pgx.CollectRows(rows, pgx.RowTo[[]byte])
	if err != nil {
		return err
	}
	for _, network := range networks {
		if err := lockNetwork(ctx, tx, network); err != nil {
			return err
		}
	}
	rows, err = tx.Query(ctx, `WITH removed AS (
		DELETE FROM network_blocks WHERE contact_id=$1 RETURNING contact_id, until
	) SELECT contact_id FROM removed WHERE until>statement_timestamp()`, id)
	if err != nil {
		return err
	}
	_, err = logUnblocked(ctx, tx, u, rows)
	return err
}

// LiftNetwork checks the selected block again after waiting for other changes.
func LiftNetwork(ctx context.Context, tx pgx.Tx, u auth.User, id int64) error {
	var network []byte
	err := tx.QueryRow(ctx, "SELECT network FROM network_blocks WHERE id=$1 AND until>now()", id).Scan(&network)
	if err != nil {
		return err
	}
	if err := lockNetwork(ctx, tx, network); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `DELETE FROM network_blocks WHERE until>statement_timestamp()
		AND network=(SELECT network FROM network_blocks WHERE id=$1 AND until>statement_timestamp())
		RETURNING coalesce(contact_id,'')`, id)
	if err != nil {
		return err
	}
	n, err := logUnblocked(ctx, tx, u, rows)
	if err == nil && n == 0 {
		return pgx.ErrNoRows
	}
	return err
}

func logUnblocked(ctx context.Context, tx pgx.Tx, u auth.User, rows pgx.Rows) (int, error) {
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		if err := audit.Record(ctx, tx, u.Actor(), audit.Entry{Action: audit.NetworkUnblocked, Subject: id}); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}
