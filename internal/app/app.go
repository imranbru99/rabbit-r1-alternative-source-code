package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/imranbru99/rabbit-r1-alternative-source-code/internal/platform"
)

type (
	// Row is a database record.
	Row = platform.Row
	ctx = platform.Ctx
)

const schema = `
CREATE TABLE IF NOT EXISTS devices(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, name TEXT NOT NULL, agent TEXT NOT NULL DEFAULT '', hash TEXT NOT NULL UNIQUE, created_at INTEGER NOT NULL, seen_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_devices ON devices(workspace_id,user_id);
CREATE TABLE IF NOT EXISTS pairings(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, hash TEXT NOT NULL UNIQUE, expires_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS captures(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, uid TEXT NOT NULL, kind TEXT NOT NULL DEFAULT 'note', media TEXT NOT NULL DEFAULT '', text TEXT NOT NULL DEFAULT '', seen TEXT NOT NULL DEFAULT '', state TEXT NOT NULL DEFAULT '', problem TEXT NOT NULL DEFAULT '', pocket_id INTEGER NOT NULL DEFAULT 0, done INTEGER NOT NULL DEFAULT 0, due INTEGER NOT NULL DEFAULT 0, reminded INTEGER NOT NULL DEFAULT 0, shared INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, UNIQUE(user_id,uid));
CREATE INDEX IF NOT EXISTS ix_captures ON captures(workspace_id,created_at);
CREATE INDEX IF NOT EXISTS ix_due ON captures(due) WHERE kind='task' AND done=0 AND reminded=0 AND due>0;
CREATE TABLE IF NOT EXISTS media(capture_id INTEGER PRIMARY KEY REFERENCES captures(id) ON DELETE CASCADE, workspace_id INTEGER NOT NULL, type TEXT NOT NULL, size INTEGER NOT NULL, data BLOB NOT NULL);
CREATE INDEX IF NOT EXISTS ix_media ON media(workspace_id,size);
CREATE VIRTUAL TABLE IF NOT EXISTS words USING fts5(text, seen, tokenize='porter unicode61 remove_diacritics 2');
INSERT INTO words(words,rank) VALUES('secure-delete',1);
CREATE TRIGGER IF NOT EXISTS captures_new AFTER INSERT ON captures BEGIN INSERT INTO words(rowid,text,seen) VALUES(new.id,new.text,new.seen); END;
CREATE TRIGGER IF NOT EXISTS captures_edit AFTER UPDATE OF text,seen ON captures BEGIN UPDATE words SET text=new.text,seen=new.seen WHERE rowid=new.id; END;
CREATE TRIGGER IF NOT EXISTS captures_gone AFTER DELETE ON captures BEGIN DELETE FROM words WHERE rowid=old.id; END;
CREATE TRIGGER IF NOT EXISTS pockets_gone AFTER DELETE ON pockets BEGIN UPDATE captures SET pocket_id=0 WHERE pocket_id=old.id; END;
CREATE TABLE IF NOT EXISTS cards(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, uid TEXT NOT NULL, question TEXT NOT NULL DEFAULT '', title TEXT NOT NULL DEFAULT '', body TEXT NOT NULL DEFAULT '', status TEXT NOT NULL, engine TEXT NOT NULL DEFAULT '', capture_id INTEGER NOT NULL DEFAULT 0, run_id INTEGER NOT NULL DEFAULT 0, refs TEXT NOT NULL DEFAULT '[]', kept INTEGER NOT NULL DEFAULT 0, hidden INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, UNIQUE(user_id,uid));
CREATE INDEX IF NOT EXISTS ix_cards ON cards(workspace_id,user_id,id);
CREATE TABLE IF NOT EXISTS steps(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, action_id INTEGER NOT NULL REFERENCES actions(id) ON DELETE CASCADE, pos INTEGER NOT NULL, data TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS ix_steps ON steps(action_id,pos);
CREATE TABLE IF NOT EXISTS runs(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, action_id INTEGER NOT NULL, card_id INTEGER NOT NULL DEFAULT 0, name TEXT NOT NULL, said TEXT NOT NULL DEFAULT '', vals TEXT NOT NULL, steps TEXT NOT NULL, log TEXT NOT NULL, cursor INTEGER NOT NULL DEFAULT 0, test INTEGER NOT NULL DEFAULT 0, guess INTEGER NOT NULL DEFAULT 0, status TEXT NOT NULL, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_runs ON runs(action_id,user_id,id);
CREATE TABLE IF NOT EXISTS senses(workspace_id INTEGER PRIMARY KEY, sight INTEGER NOT NULL DEFAULT 0, speech TEXT NOT NULL DEFAULT '');
`

const cut = "The server stopped at this moment. The last request may or may not have reached the service."

type service struct {
	a    *platform.App
	jobs chan struct{}
}

// Setup registers modules and pages.
func Setup(bg context.Context, a *platform.App) error {
	s := &service{a: a, jobs: make(chan struct{}, 16)}
	for _, m := range s.modules() {
		if err := a.AddResource(m); err != nil {
			return err
		}
	}
	if _, err := a.DB.Exec(schema); err != nil {
		return err
	}
	// work that was interrupted by a restart is reported, never repeated
	for _, q := range []string{
		"UPDATE cards SET status='failed',title=CASE WHEN title='' THEN 'No answer' ELSE title END,body='" + cut + "' WHERE status='working' OR run_id IN (SELECT id FROM runs WHERE status='running')",
		"UPDATE runs SET status='failed' WHERE status='running'",
		"UPDATE captures SET state='failed',problem='The server stopped while this was read.' WHERE state='working'",
	} {
		if _, err := a.DB.Exec(q); err != nil {
			return err
		}
	}
	s.phoneRoutes()
	s.journalRoutes()
	s.actionRoutes()
	s.apiRoutes()
	a.Dashboard = s.desk
	a.Starter = s.starter
	a.Every(bg, 20*time.Second, func(context.Context) { s.remind() })
	a.Every(bg, time.Hour, func(context.Context) {
		_, _ = a.DB.Run("DELETE FROM pairings WHERE expires_at<?", platform.Now())
	})
	return nil
}

// background limits how many slow jobs run at the same time.
func (s *service) background(f func()) {
	go func() {
		s.jobs <- struct{}{}
		defer func() {
			<-s.jobs
			if v := recover(); v != nil {
				slog.Error("background", "value", v)
			}
		}()
		f()
	}()
}

// tell refreshes the open pages of a person.
func (s *service) tell(user int64, event string, id int64) {
	s.a.Hub.Publish(fmt.Sprintf("user:%d", user), event, Row{"id": id})
}

// remind puts a card on the stack when a task is due.
func (s *service) remind() {
	rs, _ := s.a.DB.All("SELECT id,workspace_id,user_id,text FROM captures WHERE kind='task' AND done=0 AND reminded=0 AND due>0 AND due<=? LIMIT 200", platform.Now())
	for _, r := range rs {
		if n, err := s.a.DB.Changed("UPDATE captures SET reminded=1 WHERE id=? AND reminded=0", r.I("id")); err != nil || n == 0 {
			continue
		}
		id := r.I("id")
		_, _ = s.a.DB.Insert("cards", Row{"workspace_id": r.I("workspace_id"), "user_id": r.I("user_id"), "uid": "due-" + platform.Token(12), "title": "Due now", "status": "ready", "refs": pack([]int64{id}), "created_at": platform.Now(), "updated_at": platform.Now()})
		s.a.Notify(r.I("user_id"), "Due now: "+platform.Trunc(100, r.S("text")), fmt.Sprintf("/app/journal/%d", id))
		s.tell(r.I("user_id"), "card", 0)
	}
}

func (s *service) modules() []*platform.Resource {
	return []*platform.Resource{
		{Key: "actions", Title: "Taught actions", Singular: "action", Order: "name", Limit: "actions", Desc: "Say a sentence, and Thimble does what you showed it once. Every request that can change something is shown to you first.", Show: s.action, Check: s.checkAction, Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true},
			{Name: "example", Label: "Example sentence", Type: "text", Required: true, Help: "Say it as you would on a normal day, for example: log 3 hours on Harbour"},
			{Name: "sentence", Label: "Sentence with blanks", Type: "text", Required: true, List: true, Help: "Tap the words above that change every time, or write the blanks yourself: log {hours} hours on {project}"},
			{Name: "about", Label: "What it is for", Type: "text"},
			{Name: "status", Label: "Status", Type: "select", Options: []string{"active", "draft"}, Default: "active", List: true},
		}},
		{Key: "credentials", Title: "Keys", Singular: "key", Order: "name", Write: "manager", Desc: "Passwords and tokens that taught actions may use. They are stored encrypted, never shown again and only sent to their own service.", Check: func(c *ctx, r Row) error {
			if strings.ContainsAny(r.S("name"), "{}\n") {
				return platform.UserError("The name cannot contain braces.")
			}
			if m := originRe.FindStringSubmatch(r.S("site")); m == nil || strings.ContainsAny(m[1], "@{} \\") {
				return platform.UserError("The service must be an address such as https://api.example.com.")
			}
			if s.a.DB.Int("SELECT COUNT(*) FROM credentials WHERE workspace_id=? AND name=? COLLATE NOCASE AND id<>?", c.WSID(), r.S("name"), r.I("id")) > 0 {
				return platform.UserError("There is already a key with this name.")
			}
			return nil
		}, Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true, Help: "Use it in a step as {key:Name}"},
			{Name: "site", Label: "Service", Type: "url", Required: true, List: true, Help: "The only address this key is sent to. Changing it removes the stored key."},
			{Name: "value", Label: "Key", Type: "secret"},
		}},
		{Key: "pockets", Title: "Pockets", Singular: "pocket", Order: "name", Desc: "Places to sort captures into, such as a project or a trip.", Show: func(c *ctx, r Row) error {
			return c.Go(fmt.Sprintf("/app/journal?pocket=%d", r.I("id")), "")
		}, Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true},
			{Name: "about", Label: "What belongs here", Type: "text", List: true},
		}},
	}
}

func (s *service) checkAction(c *ctx, r Row) error {
	r["sentence"] = strings.Join(strings.Fields(r.S("sentence")), " ")
	if _, err := compile(r.S("sentence")); err != nil {
		return err
	}
	if _, ok := match(r.S("sentence"), r.S("example")); !ok {
		return platform.UserError("The example does not fit the sentence. Both must use the same fixed words.")
	}
	if s.a.DB.Int("SELECT COUNT(*) FROM actions WHERE workspace_id=? AND sentence=? COLLATE NOCASE AND id<>?", c.WSID(), r.S("sentence"), r.I("id")) > 0 {
		return platform.UserError("Another action already listens to this sentence.")
	}
	return nil
}

func (s *service) action(c *ctx, r Row) error {
	_, rs, err := s.steps(r.I("id"))
	if err != nil {
		return err
	}
	names := blanks(r.S("sentence"))
	known, unknown := map[string]bool{}, []string{}
	for _, n := range names {
		known[n] = true
	}
	for _, x := range rs {
		st := x["step"].(Step)
		for _, m := range blankRe.FindAllStringSubmatch(st.URL+" "+st.Head+" "+st.Body+" "+st.Text, -1) {
			if !known[m[1]] {
				known[m[1]] = true
				unknown = append(unknown, m[0])
			}
		}
		if st.Save != "" {
			known[st.Save] = true
		}
	}
	vals, _ := match(r.S("sentence"), r.S("example"))
	fields := []Row{}
	for _, n := range names {
		fields = append(fields, Row{"name": n, "value": vals[n]})
	}
	runs, _ := s.a.DB.All("SELECT id,said,status,test,created_at FROM runs WHERE action_id=? AND user_id=? ORDER BY id DESC LIMIT 8", r.I("id"), c.UID())
	keys := []Row{}
	if c.Can("editor") {
		keys, _ = s.a.DB.All("SELECT name,site FROM credentials WHERE workspace_id=? ORDER BY name", c.WSID())
	}
	return c.Render("action", Row{"Title": r.S("name"), "Rec": r, "Steps": rs, "Blanks": fields, "Unknown": unknown, "Runs": runs, "Keys": keys, "Write": c.Can("editor")})
}

func (s *service) actionRoutes() {
	a := s.a
	a.Member("POST /app/actions/{id}/steps", "editor", func(c *ctx) error {
		r, err := a.Record("actions", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		to, id := fmt.Sprintf("/app/actions/%d", r.I("id")), Row{"n": c.F("step")}.I("n")
		var old Row
		if id > 0 {
			if old, _ = a.DB.One("SELECT * FROM steps WHERE id=? AND action_id=?", id, r.I("id")); old == nil {
				return platform.ErrNotFound
			}
		}
		switch do := c.F("do"); {
		case do == "delete" && old != nil:
			_, err = a.DB.Run("DELETE FROM steps WHERE id=?", id)
			c.Audit("actions.step", "deleted a step of "+r.S("name"))
			if err != nil {
				return err
			}
			return c.Go(to, "Step removed.")
		case do == "up" && old != nil:
			p, _ := a.DB.One("SELECT * FROM steps WHERE action_id=? AND (pos<? OR (pos=? AND id<?)) ORDER BY pos DESC,id DESC LIMIT 1", r.I("id"), old.I("pos"), old.I("pos"), id)
			if p != nil {
				if _, err := a.DB.Run("UPDATE steps SET pos=CASE id WHEN ? THEN ? ELSE ? END WHERE id IN (?,?)", id, p.I("pos"), old.I("pos"), id, p.I("id")); err != nil {
					return err
				}
			}
			return c.Go(to, "Order changed.")
		}
		var st Step
		vals, _ := match(r.S("sentence"), r.S("example"))
		if c.F("kind") == "curl" {
			if st, err = curl(c.F("curl")); err != nil {
				return err
			}
			st = learn(st, vals)
		} else {
			st = Step{Kind: c.F("kind"), Method: c.F("method"), URL: c.F("url"), Head: strings.Join(lines(c.F("head")), "\n"), Body: c.F("body"), Save: c.F("save"), Path: c.F("path"), Text: c.F("text"), Task: c.F("task") != "", Ask: c.F("ask") != ""}
			if c.F("learn") != "" {
				st = learn(st, vals)
			}
		}
		if err := st.check(); err != nil {
			return err
		}
		if old != nil {
			_, err = a.DB.Run("UPDATE steps SET data=? WHERE id=?", pack(st), id)
		} else {
			var n int64
			n, err = a.DB.Changed("INSERT INTO steps(workspace_id,action_id,pos,data) SELECT ?1,?2,COALESCE(MAX(pos),0)+1,?3 FROM steps WHERE action_id=?2 HAVING COUNT(*)<8", c.WSID(), r.I("id"), pack(st))
			if err == nil && n == 0 {
				return platform.UserError("An action can have eight steps.")
			}
		}
		if err != nil {
			return err
		}
		c.Audit("actions.step", "changed the steps of "+r.S("name"))
		return c.Go(to, "Step saved. Test it before you rely on it.")
	})
	a.Member("POST /app/actions/{id}/test", "editor", func(c *ctx) error {
		r, err := a.Record("actions", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		vals := map[string]string{}
		for _, n := range blanks(r.S("sentence")) {
			if vals[n] = c.F("v_" + n); vals[n] == "" {
				return platform.UserError("Fill in {" + n + "} for the test.")
			}
		}
		id, err := s.start(person(c), r, 0, fillText(r.S("sentence"), vals), vals, true, false)
		if err != nil {
			return err
		}
		s.advance(id, false)
		return c.Go(fmt.Sprintf("/app/tries/%d", id), "")
	})
	mine := func(c *ctx) (*run, error) {
		x, err := s.load(c.ID("id"))
		if err == nil && (x.I("workspace_id") != c.WSID() || x.I("user_id") != c.UID()) {
			err = platform.ErrNotFound
		}
		return x, err
	}
	a.Member("GET /app/tries/{id}", "viewer", func(c *ctx) error {
		x, err := mine(c)
		if err != nil {
			return err
		}
		logs := []Row{}
		for _, l := range x.log {
			logs = append(logs, Row{"title": l.Title, "detail": l.Detail, "reply": l.Reply, "ok": l.OK, "ms": l.Millis})
		}
		return c.Render("try", Row{"Title": x.S("name"), "Run": x.Row, "Log": logs, "Next": x.next(), "Write": c.Can("editor"), "Exists": a.DB.Int("SELECT COUNT(*) FROM actions WHERE id=? AND workspace_id=?", x.I("action_id"), c.WSID()) > 0})
	})
	a.Member("POST /app/tries/{id}", "editor", func(c *ctx) error {
		x, err := mine(c)
		if err != nil {
			return err
		}
		if err := s.answer(person(c), x.I("id"), Row{"n": c.F("step")}.I("n"), c.F("do") == "yes"); err != nil {
			return err
		}
		// most services answer at once, so wait a moment instead of showing a spinner
		for range 20 {
			if a.DB.Int("SELECT COUNT(*) FROM runs WHERE id=? AND status='running'", x.I("id")) == 0 {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		return c.Go(fmt.Sprintf("/app/tries/%d", x.I("id")), "")
	})
	a.Member("GET /app/senses", "manager", func(c *ctx) error {
		r, _ := a.DB.One("SELECT * FROM senses WHERE workspace_id=?", c.WSID())
		return c.Render("senses", Row{"Title": "Models", "Rec": r, "Model": s.model(c.WS)})
	})
	a.Member("POST /app/senses", "manager", func(c *ctx) error {
		if _, err := a.DB.Run("INSERT INTO senses(workspace_id,sight,speech) VALUES(?,?,?) ON CONFLICT(workspace_id) DO UPDATE SET sight=excluded.sight,speech=excluded.speech", c.WSID(), c.F("sight") != "", platform.Trunc(120, c.F("speech"))); err != nil {
			return err
		}
		c.Audit("senses.update", "")
		return c.Go("/app/senses", "Saved.")
	})
	a.Member("POST /app/send", "editor", func(c *ctx) error {
		if _, err := s.receive(c, person(c)); err != nil {
			return err
		}
		return c.Go("/app", "")
	})
	a.Member("POST /app/cards/{id}", "viewer", func(c *ctx) error {
		if err := s.press(c, person(c), c.ID("id")); err != nil {
			return err
		}
		return c.Go("/app", map[string]string{"keep": "Kept in your journal."}[c.F("do")])
	})
}

func (s *service) desk(c *ctx) (string, Row, error) {
	w := person(c)
	cs, err := s.cards(w, 8)
	if err != nil {
		return "", nil, err
	}
	open, _, err := s.journal(w, filter{Kind: "open"}, 1, 7)
	if err != nil {
		return "", nil, err
	}
	last, _, err := s.journal(w, filter{}, 1, 6)
	if err != nil {
		return "", nil, err
	}
	busy := false
	for _, x := range cs {
		busy = busy || x.S("status") == "working"
	}
	acts, _ := s.a.DB.All("SELECT name,example FROM actions WHERE workspace_id=? AND status='active' ORDER BY id LIMIT 4", c.WSID())
	phones, _ := s.a.DB.All("SELECT name,seen_at FROM devices WHERE workspace_id=? AND user_id=? ORDER BY seen_at DESC LIMIT 4", c.WSID(), c.UID())
	return "dash", Row{"Title": "Today", "Cards": cs, "Open": open, "Last": last, "Busy": busy, "Actions": acts, "Phones": phones, "Write": c.Can("editor"), "Model": s.model(c.WS).Ready()}, nil
}

func (s *service) apiRoutes() {
	a := s.a
	body := func(c *ctx) (*who, parcel, error) {
		w, p := person(c), parcel{}
		if strings.HasPrefix(c.R.Header.Get("Content-Type"), "multipart/") {
			return w, p, nil
		}
		var in struct {
			Text, Kind, UID string
		}
		if json.NewDecoder(c.R.Body).Decode(&in) != nil {
			return w, p, platform.UserError("Send a JSON object.")
		}
		return w, parcel{uid: in.UID, kind: in.Kind, text: in.Text, at: platform.Now()}, nil
	}
	get := func(c *ctx, w *who, id int64, code int) error {
		r, err := s.one(w, id)
		if err != nil {
			return err
		}
		o := brief(r, w)
		o["created_at"], o["due"] = r.I("created_at"), r.I("due")
		return c.JSON(code, o)
	}
	a.API("GET /api/v1/captures", "viewer", func(c *ctx) error {
		w, page := person(c), max(1, Row{"n": c.F("page")}.I("n"))
		rs, more, err := s.journal(w, filterOf(c), page, 50)
		if err != nil {
			return err
		}
		out := []Row{}
		for _, r := range rs {
			o := brief(r, w)
			o["created_at"], o["due"] = r.I("created_at"), r.I("due")
			out = append(out, o)
		}
		return c.JSON(200, Row{"data": out, "page": page, "more": more})
	})
	a.API("POST /api/v1/captures", "editor", func(c *ctx) error {
		w, p, err := body(c)
		if err != nil {
			return err
		}
		var out Row
		if p.at == 0 {
			out, err = s.receive(c, w)
		} else {
			out, err = s.take(w, p)
		}
		if err != nil {
			return err
		}
		if out.I("capture") == 0 {
			return c.JSON(200, out)
		}
		return get(c, w, out.I("capture"), 201)
	})
	a.API("GET /api/v1/captures/{id}", "viewer", func(c *ctx) error { return get(c, person(c), c.ID("id"), 200) })
	a.API("GET /api/v1/captures/{id}/media", "viewer", func(c *ctx) error { return s.media(c, person(c)) })
	a.API("DELETE /api/v1/captures/{id}", "editor", func(c *ctx) error {
		w := person(c)
		r, err := s.one(w, c.ID("id"))
		if err != nil {
			return err
		}
		if r.I("user_id") != c.UID() && !c.Can("manager") {
			return platform.ErrForbidden
		}
		if _, err := a.DB.Run("DELETE FROM captures WHERE id=?", r.I("id")); err != nil {
			return err
		}
		c.W.WriteHeader(204)
		return nil
	})
	card := func(c *ctx, w *who, id int64) error {
		for range 600 {
			cs, err := s.show(w, "id=?", 1, id)
			if err != nil {
				return err
			}
			if len(cs) == 0 {
				return platform.ErrNotFound
			}
			if cs[0].S("status") != "working" && a.DB.Int("SELECT COUNT(*) FROM runs WHERE card_id=? AND status='running'", id) == 0 {
				return c.JSON(200, cs[0])
			}
			select {
			case <-c.R.Context().Done():
				return nil
			case <-time.After(100 * time.Millisecond):
			}
		}
		return c.JSON(202, Row{"id": id, "status": "working"})
	}
	a.API("POST /api/v1/ask", "editor", func(c *ctx) error {
		w, p, err := body(c)
		if err != nil {
			return err
		}
		p.intent = "ask"
		out, err := s.take(w, p)
		if err != nil {
			return err
		}
		return card(c, w, out.I("card"))
	})
	a.API("GET /api/v1/cards/{id}", "viewer", func(c *ctx) error { return card(c, person(c), c.ID("id")) })
	a.API("POST /api/v1/cards/{id}", "editor", func(c *ctx) error {
		w := person(c)
		var in struct {
			Do   string
			Step int64
		}
		if json.NewDecoder(c.R.Body).Decode(&in) != nil || (in.Do != "yes" && in.Do != "no") {
			return platform.UserError(`Send {"do": "yes", "step": 0} or {"do": "no", "step": 0}.`)
		}
		r, err := a.DB.One("SELECT run_id FROM cards WHERE id=? AND workspace_id=? AND user_id=?", c.ID("id"), c.WSID(), c.UID())
		if err != nil {
			return err
		}
		if r == nil || r.I("run_id") == 0 {
			return platform.ErrNotFound
		}
		if err := s.answer(w, r.I("run_id"), in.Step, in.Do == "yes"); err != nil {
			return err
		}
		return card(c, w, c.ID("id"))
	})
}
