package app

import (
	"archive/zip"
	"encoding/csv"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/imranbru99/rabbit-r1-alternative-source-code/internal/platform"
)

func safe(svg string) template.HTML { return template.HTML(svg) }

// Private captures belong to one person. Shared ones can be read by the whole workspace.
const mayRead = " c.workspace_id=? AND (c.user_id=? OR c.shared=1)"

const columns = "SELECT c.id,c.user_id,c.kind,c.media,c.text,c.seen,c.state,c.problem,c.pocket_id,c.done,c.due,c.shared,c.created_at,c.updated_at,p.name AS pocket,u.name AS author FROM captures c LEFT JOIN pockets p ON p.id=c.pocket_id AND p.workspace_id=c.workspace_id LEFT JOIN users u ON u.id=c.user_id WHERE" + mayRead

type filter struct {
	Q, Kind, Whose string
	Pocket         int64
}

func filterOf(c *ctx) filter {
	return filter{Q: platform.Trunc(200, c.F("q")), Kind: c.F("kind"), Whose: c.F("whose"), Pocket: Row{"n": c.F("pocket")}.I("n")}
}

// terms writes a full-text query in which every word may be the beginning of a longer one.
func terms(q, join string) string {
	out := []string{}
	for _, w := range wordRe.FindAllString(q, 12) {
		out = append(out, `"`+w+`"*`)
	}
	return strings.Join(out, join)
}

func (s *service) journal(w *who, f filter, page, size int64) ([]Row, bool, error) {
	q, args := columns, []any{w.ws.I("id"), w.user.I("id")}
	if f.Q != "" {
		t := terms(f.Q, " ")
		if t == "" {
			return nil, false, nil
		}
		q, args = q+" AND c.id IN (SELECT rowid FROM words WHERE words MATCH ?)", append(args, t)
	}
	order := "c.created_at DESC,c.id DESC"
	switch f.Kind {
	case "note", "task":
		q, args = q+" AND c.kind=?", append(args, f.Kind)
	case "photo", "voice":
		q, args = q+" AND c.media=?", append(args, f.Kind)
	case "open":
		q += " AND c.kind='task' AND c.done=0"
		order = "c.due=0,c.due,c.created_at DESC"
	}
	switch f.Whose {
	case "mine":
		q, args = q+" AND c.user_id=?", append(args, w.user.I("id"))
	case "shared":
		q += " AND c.shared=1"
	}
	if f.Pocket > 0 {
		q, args = q+" AND c.pocket_id=?", append(args, f.Pocket)
	}
	rs, err := s.a.DB.All(q+" ORDER BY "+order+" LIMIT ? OFFSET ?", append(args, size+1, max(0, page-1)*size)...)
	if err != nil {
		return nil, false, err
	}
	more := int64(len(rs)) > size
	if more {
		rs = rs[:size]
	}
	now := platform.Now()
	for _, r := range rs {
		r["mine"] = r.I("user_id") == w.user.I("id")
		r["when"], r["dueText"] = say(r.I("created_at"), w.loc), say(r.I("due"), w.loc)
		r["late"] = r.I("due") > 0 && r.I("due") < now && !r.B("done")
		r["title"] = title(r)
	}
	return rs, more, nil
}

func title(r Row) string {
	t := r.S("text")
	if t == "" {
		t = r.S("seen")
	}
	if t == "" {
		t = map[string]string{"photo": "Photo without text", "voice": "Voice note"}[r.S("media")]
	}
	t, _, _ = strings.Cut(t, "\n")
	return platform.Trunc(160, t)
}

func brief(r Row, w *who) Row {
	o := Row{}
	for _, k := range []string{"id", "kind", "media", "text", "seen", "state", "problem", "when", "dueText", "pocket"} {
		o[k] = r[k]
	}
	o["done"], o["shared"], o["mine"], o["late"] = r.B("done"), r.B("shared"), r["mine"], r["late"]
	if r.I("user_id") != w.user.I("id") {
		o["author"] = r.S("author")
	}
	return o
}

// one loads a capture that the person may read.
func (s *service) one(w *who, id int64) (Row, error) {
	r, err := s.a.DB.One(columns+" AND c.id=?", w.ws.I("id"), w.user.I("id"), id)
	if err == nil && r == nil {
		err = platform.ErrNotFound
	}
	return r, err
}

// change edits one capture. The author can do everything, others may tick off shared tasks, managers may also remove shared entries.
func (s *service) change(c *ctx, w *who, id int64) error {
	r, err := s.one(w, id)
	if err != nil {
		return err
	}
	mine, do := r.I("user_id") == w.user.I("id"), c.F("do")
	ws := w.ws.I("id")
	set := func(q string, args ...any) error {
		_, err := s.a.DB.Run("UPDATE captures SET updated_at="+fmt.Sprint(platform.Now())+","+q+" WHERE id=? AND workspace_id=?", append(args, id, ws)...)
		return err
	}
	if do == "done" || do == "open" {
		if r.S("kind") != "task" {
			return platform.UserError("Only tasks can be ticked off.")
		}
		return set("done=?", do == "done")
	}
	if do == "delete" && (mine || c.Can("manager")) {
		_, err := s.a.DB.Run("DELETE FROM captures WHERE id=? AND workspace_id=?", id, ws)
		c.Audit("captures.delete", fmt.Sprint(id))
		return err
	}
	if !mine {
		return platform.UserError("Only the person who captured this can change it.")
	}
	switch do {
	case "share":
		return set("shared=1")
	case "unshare":
		return set("shared=0")
	case "note":
		return set("kind='note',done=0,due=0")
	case "task":
		return set("kind='task'")
	case "sense":
		sight, speech := s.senses(w.ws)
		if (r.S("media") == "photo" && !sight) || (r.S("media") == "voice" && speech == "") || r.S("media") == "" {
			return platform.UserError("No connected model can do this. A manager can set one up under Models.")
		}
		n, err := s.a.DB.Changed("UPDATE captures SET state='working',problem='' WHERE id=? AND state<>'working'", id)
		if err == nil && n > 0 {
			s.background(func() { s.sense(w.ws, id) })
		}
		return err
	case "save":
		text, kind := platform.Trunc(6000, c.F("text")), c.F("kind")
		if text == "" && r.S("media") == "" {
			return platform.UserError("The text is empty. Delete the entry if you no longer need it.")
		}
		if kind != "task" {
			kind = "note"
		}
		due := r.I("due")
		if c.R.Form.Has("due") {
			due = 0
			if v := c.F("due"); v != "" && kind == "task" {
				t, err := time.ParseInLocation("2006-01-02T15:04", v, w.loc)
				if err != nil {
					return platform.UserError("The date is not valid.")
				}
				due = t.Unix()
			}
		}
		pocket := r.I("pocket_id")
		if c.R.Form.Has("pocket") {
			if pocket = (Row{"n": c.F("pocket")}).I("n"); pocket != 0 {
				if _, err := s.a.Record("pockets", ws, pocket); err != nil {
					return platform.UserError("This pocket does not exist.")
				}
			}
		}
		return set("text=?,kind=?,pocket_id=?,reminded=CASE WHEN due=? THEN reminded ELSE 0 END,due=?", text, kind, pocket, due, due)
	}
	return platform.UserError("Nothing was changed.")
}

// media sends a photo or a recording to a person who may read the capture.
func (s *service) media(c *ctx, w *who) error {
	if _, err := s.one(w, c.ID("id")); err != nil {
		return err
	}
	m, err := s.a.DB.One("SELECT * FROM media WHERE capture_id=?", c.ID("id"))
	if err != nil || m == nil {
		return platform.ErrNotFound
	}
	h := c.W.Header()
	h.Set("Content-Type", m.S("type"))
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Content-Disposition", fmt.Sprintf(`inline; filename="capture-%d.%s"`, c.ID("id"), extension(m.S("type"))))
	h.Set("Cache-Control", "private, no-store")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	http.ServeContent(c.W, c.R, "", time.Time{}, strings.NewReader(m.S("data")))
	return nil
}

func (s *service) journalRoutes() {
	a := s.a
	a.Member("GET /app/journal", "viewer", func(c *ctx) error {
		f, page := filterOf(c), max(1, Row{"n": c.F("page")}.I("n"))
		rs, more, err := s.journal(person(c), f, page, 30)
		if err != nil {
			return err
		}
		ps, _ := a.DB.All("SELECT id,name FROM pockets WHERE workspace_id=? ORDER BY name", c.WSID())
		return c.Render("journal", Row{"Title": "Journal", "Rows": rs, "More": more, "Page": page, "Next": page + 1, "Prev": page - 1, "F": f, "Pockets": ps})
	})
	a.Member("GET /app/journal/export", "viewer", func(c *ctx) error { return s.export(c) })
	a.Member("GET /app/journal/{id}", "viewer", func(c *ctx) error {
		w := person(c)
		r, err := s.one(w, c.ID("id"))
		if err != nil {
			return err
		}
		ps, _ := a.DB.All("SELECT id,name FROM pockets WHERE workspace_id=? ORDER BY name", c.WSID())
		due := ""
		if d := r.I("due"); d > 0 {
			due = time.Unix(d, 0).In(w.loc).Format("2006-01-02T15:04")
		}
		sight, speech := s.senses(c.WS)
		return c.Render("capture", Row{"Title": map[string]string{"note": "Note", "task": "Task"}[r.S("kind")], "Rec": r, "Mine": r.I("user_id") == c.UID(), "Pockets": ps, "Due": due, "When": say(r.I("created_at"), w.loc), "Zone": w.loc.String(),
			"Can": (r.S("media") == "photo" && sight) || (r.S("media") == "voice" && speech != ""), "Size": a.DB.Int("SELECT size FROM media WHERE capture_id=?", r.I("id")) / 1024})
	})
	a.Member("GET /app/journal/{id}/media", "viewer", func(c *ctx) error { return s.media(c, person(c)) })
	a.Member("POST /app/journal/{id}", "editor", func(c *ctx) error {
		if err := s.change(c, person(c), c.ID("id")); err != nil {
			return err
		}
		if c.F("do") == "delete" {
			return c.Go("/app/journal", "Deleted.")
		}
		to := fmt.Sprintf("/app/journal/%d", c.ID("id"))
		if c.F("back") == "desk" {
			to = "/app"
		} else if c.F("back") == "journal" {
			to = "/app/journal"
		}
		return c.Go(to, "Saved.")
	})
}

func guard(s string) string {
	if formulaStart(s) {
		return "'" + s
	}
	return s
}

// export writes the filtered journal as CSV, or as a ZIP file with readable text and all photos and recordings.
func (s *service) export(c *ctx) error {
	w, f := person(c), filterOf(c)
	rs, _, err := s.journal(w, f, 1, 50000)
	if err != nil {
		return err
	}
	day := time.Now().In(w.loc).Format("2006-01-02")
	table := func(out io.Writer) {
		x := csv.NewWriter(out)
		_ = x.Write([]string{"id", "captured", "kind", "media", "text", "description", "pocket", "done", "due", "shared", "author"})
		for _, r := range rs {
			due := ""
			if r.I("due") > 0 {
				due = time.Unix(r.I("due"), 0).In(w.loc).Format(time.RFC3339)
			}
			_ = x.Write([]string{r.S("id"), time.Unix(r.I("created_at"), 0).In(w.loc).Format(time.RFC3339), r.S("kind"), r.S("media"), guard(r.S("text")), guard(r.S("seen")), guard(r.S("pocket")), fmt.Sprint(r.B("done")), due, fmt.Sprint(r.B("shared")), guard(r.S("author"))})
		}
		x.Flush()
	}
	h := c.W.Header()
	h.Set("Cache-Control", "no-store")
	if c.F("as") != "zip" {
		h.Set("Content-Type", "text/csv; charset=utf-8")
		h.Set("Content-Disposition", `attachment; filename="journal-`+day+`.csv"`)
		table(c.W)
		return nil
	}
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", `attachment; filename="journal-`+day+`.zip"`)
	z := zip.NewWriter(c.W)
	if o, err := z.Create("journal.csv"); err == nil {
		table(o)
	}
	if o, err := z.Create("journal.md"); err == nil {
		fmt.Fprintf(o, "# Journal, %s\n", day)
		last := ""
		for _, r := range rs {
			t := time.Unix(r.I("created_at"), 0).In(w.loc)
			if d := t.Format("Monday, 2 January 2006"); d != last {
				fmt.Fprintf(o, "\n## %s\n", d)
				last = d
			}
			mark := ""
			if r.S("kind") == "task" {
				mark = map[bool]string{true: "[x] ", false: "[ ] "}[r.B("done")]
			}
			fmt.Fprintf(o, "\n- %s%s %s\n", mark, t.Format("15:04"), strings.ReplaceAll(r.S("text"), "\n", "\n  "))
			if r.S("seen") != "" {
				fmt.Fprintf(o, "  > %s\n", strings.ReplaceAll(r.S("seen"), "\n", "\n  > "))
			}
			if r.S("media") != "" {
				fmt.Fprintf(o, "  (%s %s in the folder media)\n", r.S("media"), r.S("id"))
			}
		}
	}
	for _, r := range rs {
		if r.S("media") == "" {
			continue
		}
		if m, _ := s.a.DB.One("SELECT type,data FROM media WHERE capture_id=?", r.I("id")); m != nil {
			if o, err := z.CreateHeader(&zip.FileHeader{Name: "media/" + r.S("id") + "." + extension(m.S("type")), Method: zip.Store}); err == nil {
				_, _ = io.WriteString(o, m.S("data"))
			}
		}
	}
	return z.Close()
}

// formulaStart tells whether a spreadsheet could run the text as a formula, also after blanks or with full-width signs.
func formulaStart(s string) bool {
	t := strings.TrimLeft(s, " \t\r\n\u00a0\ufeff\u3000")
	return t != "" && strings.ContainsRune("=+-@＝＋－＠", []rune(t)[0]) || s != "" && strings.ContainsRune("\t\r", rune(s[0]))
}
