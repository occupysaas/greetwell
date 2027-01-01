package auth

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

const day = 24 * time.Hour

type charges struct {
	keys            [][]byte
	limits, amounts []int64
	windows         []time.Duration
}

func (c *charges) add(kind, who string, window time.Duration, limit, amount int64) {
	c.keys = append(c.keys, count(0, kind, who).key)
	c.limits = append(c.limits, limit)
	c.amounts = append(c.amounts, amount)
	c.windows = append(c.windows, window)
}

func (s *Service) LimitVisitor(ctx context.Context, w http.ResponseWriter, tx pgx.Tx, network []byte) error {
	if len(network) == 0 {
		return nil
	}
	var c charges
	c.add("widget-new", string(network), attemptWindow, 30, 1)
	c.add("widget-new-day", string(network), day, 200, 1)
	return c.take(ctx, w, tx)
}

func (s *Service) LimitMessage(ctx context.Context, w http.ResponseWriter, tx pgx.Tx, network []byte, who string, signedIn bool, files int, bytes int64) error {
	var c charges
	c.add("visitor-send", who, attemptWindow, 60, 1)
	c.add("visitor-day", who, day, 300, 1)
	if files > 0 {
		c.add("visitor-files", who, attemptWindow, 5, 1)
		c.add("visitor-bytes", who, day, 100<<20, bytes)
	}
	if len(network) > 0 {
		n := string(network)
		c.add("widget-send", n, attemptWindow, 300, 1)
		if files > 0 {
			c.add("widget-files", n, attemptWindow, 20, 1)
		}
		if !signedIn {
			c.add("widget-day", n, day, 2000, 1)
			if files > 0 {
				c.add("widget-bytes", n, day, 500<<20, bytes)
			}
		}
	}
	return c.take(ctx, w, tx)
}

// Lock in key order. A refusal rolls all the increments back together,
// including the first use of a counter.
func (c *charges) take(ctx context.Context, w http.ResponseWriter, tx pgx.Tx) error {
	return pgx.BeginFunc(ctx, tx, func(tx pgx.Tx) error {
		var wait int
		err := tx.QueryRow(ctx, `WITH charges AS (
			SELECT * FROM unnest($1::bytea[], $2::bigint[], $3::bigint[], $4::interval[]) AS c(key, most, amount, window_size)
		), spent AS (
			INSERT INTO sign_in_attempts AS a (key, failures, since, ends)
			SELECT key, amount, now(), now() + window_size FROM charges ORDER BY key
			ON CONFLICT (key) DO UPDATE SET
				failures = CASE WHEN a.ends > now() THEN a.failures + excluded.failures ELSE excluded.failures END,
				since = CASE WHEN a.ends > now() THEN a.since ELSE now() END,
				ends = CASE WHEN a.ends > now() THEN a.ends ELSE excluded.ends END
			RETURNING key, failures, ends
		)
		SELECT coalesce(ceil(extract(epoch FROM max(ends) - now())), 0)::int
		FROM spent JOIN charges USING (key) WHERE failures > most`, c.keys, c.limits, c.amounts, c.windows).Scan(&wait)
		if err != nil || wait == 0 {
			return err
		}
		w.Header().Set("Retry-After", strconv.Itoa(wait))
		return errTooMany
	})
}
