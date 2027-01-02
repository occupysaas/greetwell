package mailbox

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/textproto"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/httpapi"
	"github.com/occupysaas/greetwell/internal/mail"
)

type recordView struct {
	State string `json:"state"`
	Name  string `json:"name"`
	Found string `json:"found"`
}

// CheckView combines the last observations with the current age of the letter.
type CheckView struct {
	Result    string `json:"result"`
	StartedAt int64  `json:"started_at"`
	Letter    struct {
		State  string `json:"state"`
		Reason string `json:"reason"`
		Detail string `json:"detail"`
	} `json:"letter"`
	Signature struct {
		State  string `json:"state"`
		Domain string `json:"domain"`
		Detail string `json:"detail"`
	} `json:"signature"`
	SPF   recordView `json:"spf"`
	DMARC struct {
		recordView
		Policy string `json:"policy"`
	} `json:"dmarc"`
	MX recordView `json:"mx"`
}

func (f facts) view(now time.Time, domain, reply string) *CheckView {
	v := &CheckView{StartedAt: f.started.Unix()}
	v.Result, v.Letter.State, v.Signature.State = f.result(now, domain)
	v.Letter.Reason, v.Letter.Detail = f.notSent, f.sendError
	if sig := f.signature; sig != nil {
		v.Signature.Domain, v.Signature.Detail = sig.Domain, sig.Detail
	}
	r := f.records
	if r == nil {
		r = &Records{
			SPF:   Record{State: "pending", Name: domain},
			DMARC: Record{State: "pending", Name: "_dmarc." + domain},
			MX:    Record{State: "pending", Name: reply},
		}
	}
	v.SPF = recordView(r.SPF)
	v.DMARC.recordView = recordView(r.DMARC)
	v.DMARC.Policy = r.Policy
	v.MX = recordView(r.MX)
	return v
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) lookups() Lookups {
	if s.Lookups != nil {
		return s.Lookups
	}
	return net.DefaultResolver
}

const checkPrefix = replyPrefix + "check-"

func (s *Service) check(w http.ResponseWriter, r *http.Request, u auth.User) error {
	id, err := httpapi.PathID(r)
	if err != nil {
		return err
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return err
	}
	code := strings.ToLower(replyBase32.EncodeToString(raw))
	hash := sha256.Sum256([]byte(code))
	var address, reply, language, reason string
	var started time.Time
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		// Serialize starts with edits so the trigger can't miss a stale check.
		var enabled bool
		err := tx.QueryRow(ctx, `SELECT address, reply_domain, enabled,
			(SELECT coalesce(language, 'en') FROM users WHERE number = $2)
			FROM mailboxes WHERE id = $1 FOR UPDATE`, id, u.Number).Scan(&address, &reply, &enabled, &language)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpapi.Fail(http.StatusNotFound, "There is no such mailbox.")
		}
		if err != nil {
			return err
		}
		if !enabled {
			reason = "disabled"
		} else if s.Mail == nil {
			reason = "no_server"
		}
		started = s.now()
		tag, err := tx.Exec(ctx, `INSERT INTO mailbox_checks (mailbox_id, code_hash, started_at, not_sent)
			VALUES ($1, $2, $3, nullif($4, ''))
			ON CONFLICT (mailbox_id) DO UPDATE SET code_hash = excluded.code_hash, started_at = excluded.started_at,
				not_sent = excluded.not_sent, arrived_at = NULL, send_error = NULL, signature = NULL, records = NULL
			WHERE mailbox_checks.started_at <= excluded.started_at - interval '1 minute'`, id, hash[:], started, reason)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpapi.Fail(http.StatusTooManyRequests, "Wait a minute before checking this mailbox again.")
		}
		return nil
	})
	if err != nil {
		return err
	}

	// Finish a started check even if the administrator closes the page.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	reply = ReplyDomain(address, reply)
	records := make(chan Records, 1)
	go func() { records <- readRecords(ctx, s.lookups(), ReplyDomain(address, ""), reply) }()
	var refusal, detail string
	if reason == "" {
		to := checkPrefix + code + "@" + reply
		letter := checkLetter(started, address, to, language)
		if err := s.Mail.SendRaw(ctx, address, to, letter); err != nil {
			var answer *textproto.Error
			switch {
			case errors.Is(err, mail.ErrUnsure):
				// It may be on its way.
			case errors.Is(err, mail.ErrRefused) || errors.As(err, &answer) && answer.Code >= 500:
				refusal = clean(err.Error(), code)
			default:
				// The mail server couldn't be reached or is busy. That says nothing about the domain.
				reason, detail = "failed", clean(err.Error(), code)
			}
		}
	}
	// Arrival writes different columns and may already have happened.
	_, err = s.DB.Exec(ctx, `UPDATE mailbox_checks SET records = $3, send_error = nullif($4, ''), not_sent = nullif($5, '')
		WHERE mailbox_id = $1 AND code_hash = $2`, id, hash[:], <-records, refusal+detail, reason)
	if err != nil {
		return err
	}
	v, err := s.mailboxView(s.DB.QueryRow(ctx, mailboxSelect+" WHERE id = $1", id))
	if errors.Is(err, pgx.ErrNoRows) {
		return httpapi.Fail(http.StatusNotFound, "There is no such mailbox.")
	}
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, v)
	return nil
}

func checkLetter(started time.Time, from, to, language string) []byte {
	subject, body := "Mailbox check", "Greetwell sent this email to check the mailbox's sending domain."
	switch language {
	case "de":
		subject, body = "Postfachprüfung", "Greetwell hat diese E-Mail gesendet, um die Absenderdomain des Postfachs zu prüfen."
	case "fr":
		subject, body = "Vérification de la boîte mail", "Greetwell a envoyé ce message pour vérifier le domaine d’envoi de la boîte mail."
	case "he":
		subject, body = "בדיקת תיבת הדואר", "הודעה זו נשלחה על ידי Greetwell כדי לבדוק את דומיין השליחה של תיבת הדואר."
	case "pt-BR":
		subject, body = "Verificação da caixa de entrada", "O Greetwell enviou este e-mail para verificar o domínio de envio da caixa de entrada."
	}
	// Like an answer: a server that converts 8-bit text on the way would break the signature.
	var encoded bytes.Buffer
	q := quotedprintable.NewWriter(&encoded)
	_, _ = q.Write([]byte(body))
	_ = q.Close()
	return fmt.Appendf(nil, "From: %s\r\nTo: %s\r\nDate: %s\r\nMessage-ID: <check-%s@%s>\r\nSubject: %s\r\n"+
		"Auto-Submitted: auto-generated\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n%s\r\n",
		from, to, started.UTC().Format(time.RFC1123Z), randomHex(16), ReplyDomain(from, ""), mime.QEncoding.Encode("utf-8", subject), encoded.Bytes())
}

func checkCode(msg ParsedMessage) string {
	for _, address := range msg.EnvelopeTo {
		local, _, _ := strings.Cut(address, "@")
		if code, ok := strings.CutPrefix(local, checkPrefix); ok && len(code) == 26 {
			if _, err := replyBase32.DecodeString(strings.ToUpper(code)); err == nil {
				return code
			}
		}
	}
	return ""
}

// clean is for answers that can quote the address of the test email.
func clean(text, code string) string { return cleanHeaderLine(redactCode(text, code), 500) }

func redactCode(text, code string) string {
	return regexp.MustCompile("(?i)"+regexp.QuoteMeta(code)).ReplaceAllString(text, "[redacted]")
}

func (s *Service) tested(ctx context.Context, mailboxID int64, raw []byte, msg ParsedMessage) (bool, error) {
	code := checkCode(msg)
	if code == "" {
		return false, nil
	}
	hash := sha256.Sum256([]byte(code))
	now := s.now()
	// Check the code before looking up any names from the message.
	const eligible = ` WHERE m.id = c.mailbox_id AND m.enabled AND c.mailbox_id = $1
		AND c.code_hash = $2 AND c.arrived_at IS NULL AND c.not_sent IS NULL AND c.started_at > $3`
	var address, reply string
	cutoff := now.Add(-24 * time.Hour)
	err := s.DB.QueryRow(ctx, `SELECT m.address, m.reply_domain FROM mailbox_checks c, mailboxes m`+eligible,
		mailboxID, hash[:], cutoff).Scan(&address, &reply)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !slices.Contains(msg.EnvelopeTo, checkPrefix+code+"@"+ReplyDomain(address, reply)) {
		return false, nil
	}
	sig := readSignature(ctx, s.lookups(), raw, ReplyDomain(address, ""))
	sig.Detail = redactCode(sig.Detail, code)
	sig.Domain = redactCode(sig.Domain, code)
	// A retry or a newer check can win while verification is in progress.
	tag, err := s.DB.Exec(ctx, `UPDATE mailbox_checks c SET arrived_at = $4, signature = $5
		FROM mailboxes m`+eligible, mailboxID, hash[:], cutoff, now, sig)
	return tag.RowsAffected() == 1, err
}
