package reports

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/greetwell/internal/access"
	"github.com/occupysaas/greetwell/internal/auth"
	"github.com/occupysaas/greetwell/internal/compat"
	"github.com/occupysaas/greetwell/internal/sla"
)

// The state of the conversation before the part p. The order is that of the ids: a message
// can have an older date.
const stateBefore = "(SELECT q.state FROM conversation_parts q WHERE q.conversation_id = p.conversation_id AND q.id < p.id ORDER BY q.id DESC LIMIT 1)"

// What the numbers and the lists behind them have in common. p is a part, and c a conversation.
const (
	closes    = "p.kind = 'close' AND " + stateBefore + " <> 'closed'"
	reopens   = "p.state <> 'closed' AND p.kind <> 'source' AND " + stateBefore + " = 'closed'"
	replies   = "p.public AND p.kind <> 'ticket_state' AND p.author_type = 'admin'"
	customers = "c.delivered_as = 'customer_initiated'"
	waits     = "c.state <> 'closed' AND c.waiting_since IS NOT NULL"
)

// Times sum up how long something took, in seconds. All includes nights and weekends.
type Times struct {
	Count     int   `json:"count"`
	Median    int64 `json:"median"`
	Ninety    int64 `json:"ninety"`
	MedianAll int64 `json:"medianAll"`
	NinetyAll int64 `json:"ninetyAll"`

	office, all []time.Duration
}

func (t *Times) add(office, all time.Duration) {
	t.office, t.all = append(t.office, office), append(t.all, all)
}

// sum returns nil for nothing: there is no median then.
func (t *Times) sum() *Times {
	if len(t.all) == 0 {
		return nil
	}
	slices.Sort(t.office)
	slices.Sort(t.all)
	t.Count = len(t.all)
	t.Median, t.Ninety, t.MedianAll, t.NinetyAll = median(t.office), ninety(t.office), median(t.all), ninety(t.all)
	return t
}

func seconds(d time.Duration) int64 { return int64(d.Round(time.Second) / time.Second) }

func median(sorted []time.Duration) int64 {
	n := len(sorted)
	return seconds(sorted[(n-1)/2] + (sorted[n/2]-sorted[(n-1)/2])/2)
}

// ninety is the shortest time that nine of ten didn't exceed.
func ninety(sorted []time.Duration) int64 {
	return seconds(sorted[int(math.Ceil(float64(len(sorted))*0.9))-1])
}

// Target says how many clocks kept a promise.
type Target struct {
	Met    int `json:"met"`
	Missed int `json:"missed"`
}

// Numbers are about one period.
type Numbers struct {
	FromCustomers int    `json:"fromCustomers"`
	FromTeam      int    `json:"fromTeam"`
	Closed        int    `json:"closed"`
	Reopened      int    `json:"reopened"`
	FirstReply    *Times `json:"firstReply"`
	NoReply       int    `json:"noReply"`
	ClosedNoReply int    `json:"closedNoReply"`
	Closing       *Times `json:"closing"`
	Targets       struct {
		FirstReply *Target `json:"firstReply"`
		NextReply  *Target `json:"nextReply"`
		Closing    *Target `json:"closing"`
	} `json:"targets"`
}

// Day is one day of the period.
type Day struct {
	Day           string `json:"day"`
	FromCustomers int    `json:"fromCustomers"`
	FromTeam      int    `json:"fromTeam"`
	Closed        int    `json:"closed"`

	reopened, noReply int
	firstReply, done  Times
}

// Work is what a teammate or team has now, and did in the period. ID and Name are nil for
// conversations without a team, and for accounts that were deleted.
type Work struct {
	ID       *string `json:"id"`
	Name     *string `json:"name"`
	Open     int     `json:"open"`
	Snoozed  int     `json:"snoozed"`
	Waiting  int     `json:"waiting"`
	Replies  int     `json:"replies"`
	Answered int     `json:"answered"`
	Closed   int     `json:"closed"`
}

// report is all of it.
type report struct {
	// From and To are the days, and Before the period that it is compared with.
	From   string `json:"from"`
	To     string `json:"to"`
	Before struct {
		From int64 `json:"from"`
		To   int64 `json:"to"`
	} `json:"before"`
	// OfficeHours says that times differ in office hours and in all.
	OfficeHours bool `json:"officeHours"`
	// All says that the reader sees all conversations, and Everyone all teammates' numbers.
	All      bool    `json:"all"`
	Everyone bool    `json:"everyone"`
	Now      Work    `json:"now"`
	Numbers  Numbers `json:"numbers"`
	Earlier  Numbers `json:"earlier"`
	Days     []*Day  `json:"days"`
	Teams    []*Work `json:"teams"`
	People   []*Work `json:"people"`
}

// asked is what a reader wants to know.
type asked struct {
	period
	team string
}

// sees is SQL for the conversations c that the reader may see and asks about.
func (a *asked) sees(u auth.User, args *compat.Query) string {
	sql := "NOT c.internal AND " + u.Access.ConversationsSQL("c", u.Number)
	switch a.team {
	case "any":
	case "none":
		sql += " AND c.team IS NULL"
	default:
		sql += " AND c.team = " + args.Arg(a.team) + "::text::bigint"
	}
	return sql
}

func within(column string, s span, args *compat.Query) string {
	return fmt.Sprintf("%[1]s >= %[2]s AND %[1]s < %[3]s", column, args.Arg(s.from), args.Arg(s.to))
}

// begun is a conversation that began in one of the periods.
type begun struct {
	id           int64
	at           time.Time
	fromCustomer bool
	team, person *int64
	state        string
	replied      *time.Time
	kept         *string
}

func readBegun(ctx context.Context, tx pgx.Tx, u auth.User, a *asked, s span, each func(begun)) error {
	args := &compat.Query{}
	// The clock that began with the first message has the hours of then.
	rows, err := tx.Query(ctx, `SELECT c.id, c.created_at, `+customers+`, c.team, c.assignee, c.state,
			(SELECT min(p.created_at) FROM conversation_parts p WHERE p.conversation_id = c.id AND `+replies+`),
			(SELECT `+sla.KeptSQL+` FROM response_clocks k WHERE k.conversation_id = c.id AND k.kind = 'first_reply' ORDER BY k.id LIMIT 1)
		FROM conversations c WHERE `+within("c.created_at", s, args)+" AND "+a.sees(u, args)+" ORDER BY c.id", args.Args...)
	if err != nil {
		return err
	}
	var b begun
	_, err = pgx.ForEachRow(rows, []any{&b.id, &b.at, &b.fromCustomer, &b.team, &b.person, &b.state, &b.replied, &b.kept}, func() error {
		each(b)
		return nil
	})
	return err
}

// answer returns how long the first reply took.
func (b *begun) answer(o *sla.Office) (office, all time.Duration) {
	return took(o.Hours(b.kept, b.team), b.at, *b.replied)
}

// took returns the office time and all time. A reply can have an older date than its question.
func took(hours *sla.CompiledSchedule, from, to time.Time) (office, all time.Duration) {
	if !to.After(from) {
		return 0, 0
	}
	return hours.Elapsed(from, to), to.Sub(from)
}

// closing is one time that a conversation was closed.
type closing struct {
	conversation int64
	at           time.Time
	team, person *int64
	// asked is the first message of a customer since the conversation was closed before.
	asked *time.Time
	kept  *string
}

func readClosings(ctx context.Context, tx pgx.Tx, u auth.User, a *asked, s span, each func(closing)) error {
	args := &compat.Query{}
	return closings(ctx, tx, within("p.created_at", s, args)+" AND "+a.sees(u, args), args, each)
}

// The clock for closing comes first: it follows a conversation to the hours of another team.
func closings(ctx context.Context, tx pgx.Tx, condition string, args *compat.Query, each func(closing)) error {
	rows, err := tx.Query(ctx, `SELECT c.id, p.created_at, c.team, p.admin, m.created_at,
			(SELECT `+sla.KeptSQL+` FROM response_clocks k WHERE k.conversation_id = c.id AND k.started_at = m.created_at ORDER BY k.kind = 'closing' DESC, k.id LIMIT 1)
		FROM conversation_parts p JOIN conversations c ON c.id = p.conversation_id
		LEFT JOIN LATERAL (SELECT q.created_at FROM conversation_parts q WHERE q.conversation_id = c.id AND q.id < p.id AND q.public AND q.author_type IN ('user', 'lead')
			AND q.id > coalesce((SELECT max(b.id) FROM conversation_parts b WHERE b.conversation_id = c.id AND b.kind = 'close' AND b.id < p.id), 0) ORDER BY q.id LIMIT 1) m ON true
		WHERE `+closes+" AND "+condition+" ORDER BY p.id", args.Args...)
	if err != nil {
		return err
	}
	var one closing
	_, err = pgx.ForEachRow(rows, []any{&one.conversation, &one.at, &one.team, &one.person, &one.asked, &one.kept}, func() error {
		each(one)
		return nil
	})
	return err
}

func (c *closing) took(o *sla.Office) (office, all time.Duration) {
	return took(o.Hours(c.kept, c.team), *c.asked, c.at)
}

// table keeps rows of Work by number. 0 is for nobody.
type table map[int64]*Work

func (t table) of(id *int64) *Work {
	var n int64
	if id != nil {
		n = *id
	}
	if t[n] == nil {
		t[n] = &Work{}
	}
	return t[n]
}

// count reads the whole report. tx sees everything as it is at one moment.
func count(ctx context.Context, tx pgx.Tx, u auth.User, a *asked) (*report, error) {
	r := &report{From: a.days[0], To: a.days[len(a.days)-1], All: u.Access.Conversations == access.All, Everyone: u.Access.May(access.SeeTeammateNumbers)}
	r.Before.From, r.Before.To = a.before.from.Unix(), a.before.to.Unix()
	for _, day := range a.days {
		r.Days = append(r.Days, &Day{Day: day})
	}
	office, err := sla.ReadOffice(ctx, tx)
	if err != nil {
		return nil, err
	}
	teams, people := table{}, table{}
	for _, part := range []struct {
		span
		*Numbers
		now bool
	}{{a.now, &r.Numbers, true}, {a.before, &r.Earlier, false}} {
		n := part.Numbers
		var first, done Times
		err := readBegun(ctx, tx, u, a, part.span, func(b begun) {
			day := &Day{}
			if part.now {
				day = r.Days[a.day(b.at)]
			}
			switch {
			case !b.fromCustomer:
				n.FromTeam++
				day.FromTeam++
				return
			case b.replied != nil:
				inOffice, all := b.answer(office)
				first.add(inOffice, all)
				day.firstReply.add(inOffice, all)
			case b.state == "closed":
				n.ClosedNoReply++
			default:
				n.NoReply++
				day.noReply++
			}
			n.FromCustomers++
			day.FromCustomers++
		})
		if err != nil {
			return nil, err
		}
		if err := readClosings(ctx, tx, u, a, part.span, func(c closing) {
			n.Closed++
			day := &Day{}
			if part.now {
				day = r.Days[a.day(c.at)]
				teams.of(c.team).Closed++
				people.of(c.person).Closed++
			}
			day.Closed++
			if c.asked != nil {
				inOffice, all := c.took(office)
				done.add(inOffice, all)
				day.done.add(inOffice, all)
			}
		}); err != nil {
			return nil, err
		}
		n.FirstReply, n.Closing = first.sum(), done.sum()
		if err := targets(ctx, tx, u, a, part.span, n); err != nil {
			return nil, err
		}
		args := &compat.Query{}
		rows, err := tx.Query(ctx, "SELECT p.created_at FROM conversation_parts p JOIN conversations c ON c.id = p.conversation_id WHERE "+
			within("p.created_at", part.span, args)+" AND "+a.sees(u, args)+" AND "+reopens, args.Args...)
		if err != nil {
			return nil, err
		}
		var at time.Time
		if _, err := pgx.ForEachRow(rows, []any{&at}, func() error {
			n.Reopened++
			if part.now {
				r.Days[a.day(at)].reopened++
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	if err := workload(ctx, tx, u, a, r, teams, people); err != nil {
		return nil, err
	}
	r.OfficeHours = office.Limited
	return r, nil
}

func targets(ctx context.Context, tx pgx.Tx, u auth.User, a *asked, s span, n *Numbers) error {
	args := &compat.Query{}
	rows, err := tx.Query(ctx, `SELECT k.kind, count(*) FILTER (WHERE k.result = 'met'), count(*) FILTER (WHERE k.result = 'missed' OR (k.ended_at IS NULL AND (k.missed_at IS NOT NULL OR k.ends_at < now())))
		FROM response_clocks k JOIN conversations c ON c.id = k.conversation_id
		WHERE k.target_ms IS NOT NULL AND `+within("k.started_at", s, args)+" AND "+a.sees(u, args)+" GROUP BY k.kind", args.Args...)
	if err != nil {
		return err
	}
	var kind string
	var t Target
	_, err = pgx.ForEachRow(rows, []any{&kind, &t.Met, &t.Missed}, func() error {
		one := t
		if one == (Target{}) {
			return nil
		}
		switch kind {
		case sla.FirstReply:
			n.Targets.FirstReply = &one
		case sla.NextReply:
			n.Targets.NextReply = &one
		case sla.Closing:
			n.Targets.Closing = &one
		}
		return nil
	})
	return err
}

// workload counts what everyone has now and did in the period. Without the permission,
// only the reader's own row stays.
func workload(ctx context.Context, tx pgx.Tx, u auth.User, a *asked, r *report, teams, people table) error {
	args := &compat.Query{}
	rows, err := tx.Query(ctx, `SELECT c.team, c.assignee, count(*) FILTER (WHERE c.state = 'open'), count(*) FILTER (WHERE c.state = 'snoozed'), count(*) FILTER (WHERE `+waits+`)
		FROM conversations c WHERE c.state <> 'closed' AND `+a.sees(u, args)+" GROUP BY c.team, c.assignee", args.Args...)
	if err != nil {
		return err
	}
	var team, person *int64
	var open, snoozed, waiting int
	if _, err := pgx.ForEachRow(rows, []any{&team, &person, &open, &snoozed, &waiting}, func() error {
		all := []*Work{&r.Now, teams.of(team)}
		if person != nil {
			all = append(all, people.of(person))
		}
		for _, w := range all {
			w.Open, w.Snoozed, w.Waiting = w.Open+open, w.Snoozed+snoozed, w.Waiting+waiting
		}
		return nil
	}); err != nil {
		return err
	}
	args = &compat.Query{}
	if rows, err = tx.Query(ctx, `SELECT grouping(c.team) = 0, c.team, p.admin, count(*), count(DISTINCT c.id)
		FROM conversation_parts p JOIN conversations c ON c.id = p.conversation_id
		WHERE `+replies+" AND "+within("p.created_at", a.now, args)+" AND "+a.sees(u, args)+" GROUP BY GROUPING SETS ((c.team), (p.admin))", args.Args...); err != nil {
		return err
	}
	var byTeam bool
	var sent, answered int
	if _, err := pgx.ForEachRow(rows, []any{&byTeam, &team, &person, &sent, &answered}, func() error {
		w := teams.of(team)
		if !byTeam {
			w = people.of(person)
		}
		w.Replies, w.Answered = sent, answered
		return nil
	}); err != nil {
		return err
	}

	// Teams without anything show too, unless one of them was chosen. So do active teammates.
	if r.Teams, err = named(ctx, tx, teams, "SELECT id, name, "+strconv.FormatBool(a.team == "any")+" FROM teams ORDER BY lower(name), id"); err != nil {
		return err
	}
	only := "true"
	if !r.Everyone {
		only = fmt.Sprintf("number = %d", u.Number)
		delete(people, 0)
	}
	r.People, err = named(ctx, tx, people, "SELECT number, name, active FROM users WHERE "+only+" ORDER BY lower(name), number")
	return err
}

// named returns the rows of a table in the order of a query, which has the number, the name,
// and whether an empty row shows. What nobody has comes last.
func named(ctx context.Context, tx pgx.Tx, t table, query string) ([]*Work, error) {
	rows, err := tx.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	all := []*Work{}
	var id int64
	var name string
	var always bool
	_, err = pgx.ForEachRow(rows, []any{&id, &name, &always}, func() error {
		w := t[id]
		if w == nil {
			if !always {
				return nil
			}
			w = &Work{}
		}
		text, called := strconv.FormatInt(id, 10), name
		w.ID, w.Name = &text, &called
		all = append(all, w)
		return nil
	})
	if w := t[0]; w != nil && *w != (Work{}) {
		all = append(all, w)
	}
	return all, err
}
