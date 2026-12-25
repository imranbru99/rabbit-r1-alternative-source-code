package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/imranbru99/rabbit-r1-alternative-source-code/internal/agent"
	"github.com/imranbru99/rabbit-r1-alternative-source-code/internal/platform"
)

// A run keeps its own copy of the steps, so that a confirmation is always for what was shown.
// Status: waiting (for the person), running, done, failed, cancelled.

const patience = 3600 // a question for confirmation is valid for one hour

// Line is one finished step in the log of a run.
type Line struct {
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Reply  string `json:"reply"`
	OK     bool   `json:"ok"`
	Millis int64  `json:"ms"`
}

func (s *service) steps(action int64) ([]Step, []Row, error) {
	rows, err := s.a.DB.All("SELECT * FROM steps WHERE action_id=? ORDER BY pos,id", action)
	out := []Step{}
	for _, r := range rows {
		var st Step
		if err := json.Unmarshal([]byte(r.S("data")), &st); err != nil {
			return nil, nil, err
		}
		r["step"] = st
		out = append(out, st)
	}
	return out, rows, err
}

func pack(v any) string { b, _ := json.Marshal(v); return string(b) }

// start creates a run, which advance then carries out. test pauses before every step, guess before the first one.
func (s *service) start(w *who, action Row, card int64, said string, vals map[string]string, test, guess bool) (int64, error) {
	steps, _, err := s.steps(action.I("id"))
	if err != nil {
		return 0, err
	}
	if len(steps) == 0 {
		return 0, platform.UserError("The action “" + action.S("name") + "” has no steps yet.")
	}
	for k, v := range vals {
		vals[k] = plain(platform.Trunc(500, v))
	}
	id, err := s.a.DB.Insert("runs", Row{"workspace_id": w.ws.I("id"), "user_id": w.user.I("id"), "action_id": action.I("id"), "card_id": card, "name": action.S("name"), "said": platform.Trunc(500, said), "vals": pack(vals), "steps": pack(steps), "log": "[]", "test": test, "guess": guess, "status": "running", "created_at": platform.Now(), "updated_at": platform.Now()})
	if err != nil {
		return 0, err
	}
	return id, nil
}

// plain stops a spoken or received value from naming a stored key.
func plain(v string) string { return strings.ReplaceAll(v, "{key:", "{ key:") }

type run struct {
	Row
	steps []Step
	vals  map[string]string
	log   []Line
}

func (s *service) load(id int64) (*run, error) {
	r, err := s.a.DB.One("SELECT * FROM runs WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, platform.ErrNotFound
	}
	x := &run{Row: r}
	return x, errors.Join(json.Unmarshal([]byte(r.S("steps")), &x.steps), json.Unmarshal([]byte(r.S("vals")), &x.vals), json.Unmarshal([]byte(r.S("log")), &x.log))
}

// next describes the step a run is waiting for, exactly as it will be sent. Keys are shown by name only.
func (x *run) next() Row {
	i := int(x.I("cursor"))
	if x.S("status") != "waiting" || i >= len(x.steps) {
		return nil
	}
	st := x.steps[i]
	r := Row{"at": i, "n": i + 1, "of": len(x.steps), "kind": st.Kind, "effect": st.Effect()}
	switch st.Kind {
	case "request":
		q, err := st.fill(x.vals)
		if err != nil {
			r["problem"] = err.Error()
		}
		r["title"], r["method"], r["url"], r["head"], r["body"] = q.Method+" "+host(q.URL), q.Method, q.URL, q.Head, q.Body
	case "keep":
		r["title"], r["body"] = map[bool]string{true: "Add a task", false: "Keep a note"}[st.Task], fillText(st.Text, x.vals)
	default:
		r["title"], r["body"] = "Show a card", fillText(st.Text, x.vals)
	}
	return r
}

func host(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	return p.Host
}

// answer is the person's yes or no to the step on display.
func (s *service) answer(w *who, id, step int64, yes bool) error {
	x, err := s.load(id)
	if err != nil {
		return err
	}
	if x.I("user_id") != w.user.I("id") || x.I("workspace_id") != w.ws.I("id") {
		return platform.ErrNotFound
	}
	to := "running"
	if !yes {
		to = "cancelled"
	} else if x.S("status") == "waiting" && x.I("updated_at") < platform.Now()-patience {
		to = "cancelled"
	}
	n, err := s.a.DB.Changed("UPDATE runs SET status=?,updated_at=? WHERE id=? AND status='waiting' AND cursor=?", to, platform.Now(), id, step)
	if err != nil {
		return err
	}
	if n == 0 {
		return platform.UserError("This step was already answered.")
	}
	if to == "cancelled" {
		text := "Stopped. This step was not carried out."
		if yes {
			text = "This request was older than an hour, so it was not carried out. Say it again to start over."
		}
		s.close(x, "cancelled", text)
		return nil
	}
	s.card(x, "working", "")
	s.background(func() { s.advance(id, true) })
	return nil
}

// advance carries out steps until the run ends or needs a yes.
func (s *service) advance(id int64, approved bool) {
	for {
		x, err := s.load(id)
		if err != nil || x.S("status") != "running" {
			return
		}
		i := int(x.I("cursor"))
		if i >= len(x.steps) {
			s.close(x, "done", "")
			return
		}
		st := x.steps[i]
		if !approved && (st.Effect() || x.B("test") || (x.B("guess") && i == 0)) {
			_, _ = s.a.DB.Run("UPDATE runs SET status='waiting',updated_at=? WHERE id=?", platform.Now(), id)
			s.card(x, "waiting", "")
			return
		}
		approved = false
		at := time.Now()
		l := s.do(x, st)
		l.Millis = time.Since(at).Milliseconds()
		x.log = append(x.log, l)
		if _, err := s.a.DB.Run("UPDATE runs SET cursor=cursor+1,vals=?,log=?,updated_at=? WHERE id=?", pack(x.vals), pack(x.log), platform.Now(), id); err != nil {
			return
		}
		if !l.OK {
			s.close(x, "failed", l.Title+" did not work. "+l.Reply)
			return
		}
	}
}

func (s *service) close(x *run, status, text string) {
	_, _ = s.a.DB.Run("UPDATE runs SET status=?,updated_at=? WHERE id=?", status, platform.Now(), x.I("id"))
	if status == "done" {
		for i, st := range x.steps {
			if st.Kind == "say" && i < len(x.log) {
				text = x.log[i].Reply
			}
		}
		if text == "" {
			text = "Done."
			if n := len(x.log); n > 0 && x.log[n-1].Reply != "" {
				text = platform.Trunc(600, x.log[n-1].Reply)
			}
		}
	}
	s.card(x, map[string]string{"done": "ready", "failed": "failed", "cancelled": "cancelled"}[status], text)
}

// card shows the state of a run on its card.
func (s *service) card(x *run, status, text string) {
	if x.I("card_id") > 0 {
		_, _ = s.a.DB.Run("UPDATE cards SET status=?,title=?,body=?,updated_at=? WHERE id=?", status, x.S("name"), platform.Trunc(4000, text), platform.Now(), x.I("card_id"))
	}
	s.tell(x.I("user_id"), "card", x.I("card_id"))
}

func (s *service) do(x *run, st Step) Line {
	switch st.Kind {
	case "say":
		return Line{Title: "Show a card", Reply: fillText(st.Text, x.vals), OK: true}
	case "keep":
		l := Line{Title: "Keep a note", Reply: fillText(st.Text, x.vals)}
		c := Row{"workspace_id": x.I("workspace_id"), "user_id": x.I("user_id"), "uid": "run-" + x.S("id") + "-" + x.S("cursor"), "kind": "note", "text": platform.Trunc(6000, l.Reply), "created_at": platform.Now(), "updated_at": platform.Now()}
		if st.Task {
			u, _ := s.a.DB.One("SELECT timezone FROM users WHERE id=?", x.I("user_id"))
			l.Title, c["kind"] = "Add a task", "task"
			if text, t, ok := When(l.Reply, time.Now().In(zone(u.S("timezone")))); ok && text != "" {
				c["text"], c["due"] = text, t.Unix()
			}
		}
		if _, err := s.a.DB.Insert("captures", c); err != nil {
			l.Reply = "The journal could not be written."
			return l
		}
		l.OK = true
		return l
	}
	return s.send(x, st)
}

func (s *service) send(x *run, st Step) Line {
	l := Line{Title: st.Method + " " + host(st.URL)}
	fail := func(t string) Line { l.Reply = t; return l }
	q, err := st.fill(x.vals)
	if err != nil {
		return fail(err.Error())
	}
	l.Detail = strings.TrimSpace(q.Method + " " + q.URL + "\n" + q.Head + "\n\n" + q.Body)
	hidden := []string{}
	unlock := func(t string, f func(string) string) string {
		return keyRe.ReplaceAllStringFunc(t, func(m string) string {
			name := strings.TrimSpace(keyRe.FindStringSubmatch(m)[1])
			k, _ := s.a.DB.One("SELECT site,value FROM credentials WHERE workspace_id=? AND name=? COLLATE NOCASE", x.I("workspace_id"), name)
			v := s.a.Open(k.S("value"))
			if v == "" {
				err = platform.UserError("The key “" + name + "” is missing.")
				return ""
			}
			if !sameSite(k.S("site"), q.URL) {
				err = platform.UserError("The key “" + name + "” may only be sent to " + host(k.S("site")) + ".")
				return ""
			}
			hidden = append(hidden, v, url.QueryEscape(v))
			return f(v)
		})
	}
	same := func(v string) string { return v }
	address, head := unlock(q.URL, url.QueryEscape), unlock(q.Head, same)
	body := unlock(q.Body, func(v string) string {
		if t := strings.TrimSpace(q.Body); strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[") {
			b := quoted(v)
			return b[1 : len(b)-1]
		}
		return v
	})
	if err != nil {
		return fail(err.Error())
	}
	cover := func(t string) string {
		for _, h := range hidden {
			t = strings.ReplaceAll(t, h, "•••")
		}
		return t
	}
	c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rq, err := http.NewRequestWithContext(c, q.Method, address, strings.NewReader(body))
	if err != nil {
		return fail("The address is not valid.")
	}
	for _, h := range lines(head) {
		k, v, _ := strings.Cut(h, ":")
		rq.Header.Set(k, strings.TrimSpace(v))
	}
	if body != "" && rq.Header.Get("Content-Type") == "" {
		rq.Header.Set("Content-Type", "application/json")
	}
	if rq.Header.Get("User-Agent") == "" {
		rq.Header.Set("User-Agent", "Thimble")
	}
	cl := agent.Client(s.a.Cfg.AllowPrivateNet, 30*time.Second)
	// a redirect could lead to another service than the one that was confirmed
	cl.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	rs, err := cl.Do(rq)
	if err != nil {
		if strings.Contains(err.Error(), "addresses are blocked") {
			return fail("The address is private, and this server does not allow private addresses.")
		}
		if c.Err() != nil || strings.Contains(err.Error(), "Timeout") {
			return fail("The service did not answer in 30 seconds. It may still have received the request.")
		}
		return fail("The service could not be reached.")
	}
	defer rs.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(rs.Body, 64<<10))
	text := string(raw)
	if strings.Contains(rs.Header.Get("Content-Type"), "html") {
		text = agent.Text(text)
	}
	text = strings.TrimSpace(strings.ToValidUTF8(cover(text), ""))
	l.Reply = platform.Trunc(3000, text)
	switch {
	case rs.StatusCode >= 300 && rs.StatusCode < 400:
		return fail("The service answered with a redirect to " + platform.Trunc(200, cover(rs.Header.Get("Location"))) + ". Use that address in the step.")
	case rs.StatusCode >= 400:
		return fail(strings.TrimSpace(fmt.Sprintf("The service answered with error %d. %s", rs.StatusCode, platform.Trunc(400, text))))
	}
	if st.Save != "" {
		v, ok := pick(text, st.Path)
		if !ok {
			return fail("The reply has no “" + st.Path + "”. " + platform.Trunc(400, text))
		}
		x.vals[st.Save] = plain(platform.Trunc(4000, v))
	}
	l.OK = true
	return l
}

func sameSite(a, b string) bool {
	x, e1 := url.Parse(a)
	y, e2 := url.Parse(b)
	return e1 == nil && e2 == nil && x.Host != "" && strings.EqualFold(x.Host, y.Host) && x.Scheme == y.Scheme
}

var wordRe = regexp.MustCompile(`[\p{L}\p{N}]{2,}`)

// find picks the taught action that a sentence belongs to.
func (s *service) find(ws int64, text string) (Row, map[string]string) {
	rs, _ := s.a.DB.All("SELECT * FROM actions WHERE workspace_id=? AND status='active' ORDER BY id LIMIT 500", ws)
	var best Row
	var vals map[string]string
	for _, r := range rs {
		if v, ok := match(r.S("sentence"), text); ok && (best == nil || weight(r.S("sentence")) > weight(best.S("sentence"))) {
			best, vals = r, v
		}
	}
	return best, vals
}

// offer lists the taught actions as tools, so that a model can recognise a loosely worded request.
func (s *service) offer(ws int64) ([]agent.Tool, map[string]Row) {
	rs, _ := s.a.DB.All("SELECT a.* FROM actions a WHERE workspace_id=? AND status='active' AND EXISTS(SELECT 1 FROM steps WHERE action_id=a.id) ORDER BY id LIMIT 30", ws)
	ts, by := []agent.Tool{}, map[string]Row{}
	for _, r := range rs {
		p := map[string]string{}
		for _, b := range blanks(r.S("sentence")) {
			p[b] = "The value for {" + b + "}, copied from what the person said"
		}
		n := "action_" + r.S("id")
		ts, by[n] = append(ts, agent.Tool{Name: n, Desc: r.S("name") + ". Said as: " + r.S("sentence") + ". " + r.S("about"), Params: p}), r
	}
	return ts, by
}
