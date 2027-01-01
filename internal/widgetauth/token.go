package widgetauth

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-jose/go-jose/v4"
	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/httpapi"
)

type claims struct {
	ExternalID, Name, Email string
}

var (
	wholeNumber = regexp.MustCompile(`^-?[0-9]+$`)
	errInvalid  = httpapi.Fail(http.StatusUnauthorized, "token_invalid")
	errExpired  = httpapi.Fail(http.StatusUnauthorized, "token_expired")
)

func (s *Service) token(ctx context.Context, raw string, now time.Time) (claims, error) {
	if len(raw) > 8192 {
		return claims{}, errInvalid
	}
	token, err := jose.ParseSignedCompact(raw, []jose.SignatureAlgorithm{jose.HS256})
	if err != nil {
		return claims{}, errInvalid
	}

	rows, err := s.DB.Query(ctx, "SELECT id, secret FROM widget_secrets")
	if err != nil {
		return claims{}, err
	}
	type key struct {
		ID     int64
		Secret []byte
	}
	keys, err := pgx.CollectRows(rows, pgx.RowToStructByPos[key])
	if err != nil {
		return claims{}, err
	}
	for _, k := range keys {
		body, err := token.Verify(k.Secret)
		if err != nil {
			continue
		}
		c, err := readClaims(body, now)
		if err != nil {
			return claims{}, err
		}
		_, err = s.DB.Exec(ctx, `UPDATE widget_secrets SET used_at = now()
			WHERE id = $1 AND (used_at IS NULL OR used_at <= now() - interval '1 hour')`, k.ID)
		return c, err
	}
	return claims{}, errInvalid
}

// Compare seconds directly so that fractions survive and large dates cannot wrap.
func numericDate(raw json.RawMessage) (float64, bool) {
	seconds, err := strconv.ParseFloat(string(raw), 64)
	return seconds, err == nil && seconds >= -1<<63 && seconds < 1<<63
}

func readClaims(body []byte, clock time.Time) (claims, error) {
	// A struct would also accept USER_ID. Keep numbers as written, even above 2^53.
	var fields map[string]json.RawMessage
	if !utf8.Valid(body) || json.Unmarshal(body, &fields) != nil {
		return claims{}, errInvalid
	}
	raw := fields["user_id"]
	var id string
	if len(raw) > 0 && raw[0] == '"' {
		if json.Unmarshal(raw, &id) != nil {
			return claims{}, errInvalid
		}
	} else {
		id = string(raw)
		if !wholeNumber.MatchString(id) {
			return claims{}, errInvalid
		}
	}
	if id == "" || strings.ContainsRune(id, 0) || utf8.RuneCountInString(id) > compat.ShortText {
		return claims{}, errInvalid
	}
	const day, skew = 24 * 60 * 60, 60
	now := float64(clock.Unix()) + float64(clock.Nanosecond())/1e9
	exp, ok := numericDate(fields["exp"])
	if !ok || exp > now+day+skew {
		return claims{}, errInvalid
	}
	for _, name := range []string{"iat", "nbf"} {
		if raw, ok := fields[name]; ok {
			when, ok := numericDate(raw)
			if !ok || when > now+skew {
				return claims{}, errInvalid
			}
		}
	}
	if exp < now-skew {
		return claims{}, errExpired
	}

	c := claims{ExternalID: id}
	wrong := compat.Problems{}
	var email, name *string
	wrong.Email("email", detail(fields["email"]), &email)
	wrong.Text("name", detail(fields["name"]), compat.ShortText, &name)
	if email != nil && wrong["email"] == "" {
		c.Email = *email
	}
	if name != nil {
		c.Name = *name
	}
	return c, nil
}

func detail(raw json.RawMessage) compat.Field[string] {
	var value string
	if json.Unmarshal(raw, &value) != nil || strings.ContainsRune(value, 0) {
		return compat.Field[string]{}
	}
	return compat.Field[string]{Sent: true, Value: &value}
}
