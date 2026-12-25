package app

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/imranbru99/rabbit-r1-alternative-source-code/internal/platform"
	"github.com/imranbru99/rabbit-r1-alternative-source-code/internal/qr"
	"github.com/imranbru99/rabbit-r1-alternative-source-code/web"
)

// who is the person behind a request, from the panel or from a paired phone.
type who struct {
	user, ws Row
	role     string
	device   int64
	loc      *time.Location
}

func person(c *ctx) *who {
	return &who{user: c.User, ws: c.WS, role: c.Role, loc: zone(c.User.S("timezone"))}
}

const (
	alphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
	codeLife = 600
	cookie   = "thimble"
)

func newCode() string {
	b := make([]byte, 8)
	for i := range b {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		b[i] = alphabet[n.Int64()]
	}
	return string(b)
}

func cleanCode(s string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(alphabet, r) {
			return r
		}
		return -1
	}, strings.ToUpper(s))
}

// addDevice stores a phone and returns its secret. Only the hash of the secret is kept.
func (s *service) addDevice(ws Row, user int64, name, agent string) (string, error) {
	lim, ok := s.a.PlanOf(ws).Limits["devices"]
	if !ok || lim < 0 {
		lim = 1 << 40
	}
	if name = platform.Trunc(60, strings.TrimSpace(name)); name == "" {
		name = "Phone"
	}
	secret := platform.Token(32)
	n, err := s.a.DB.Changed("INSERT INTO devices(workspace_id,user_id,name,agent,hash,created_at,seen_at) SELECT ?1,?2,?3,?4,?5,?6,?6 WHERE (SELECT COUNT(*) FROM devices WHERE workspace_id=?1)<?7", ws.I("id"), user, name, platform.Trunc(200, agent), platform.Hash(secret), platform.Now(), lim)
	if err == nil && n == 0 {
		err = platform.UserError(fmt.Sprintf("Your plan includes %d phones. Disconnect one or upgrade.", lim))
	}
	return secret, err
}

func (s *service) setCookie(c *ctx, v string, age int) {
	http.SetCookie(c.W, &http.Cookie{Name: cookie, Value: v, Path: "/pocket", MaxAge: age, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(s.a.Cfg.BaseURL, "https://")})
}

// holder finds the person that a phone belongs to. Every request checks the account, the membership and the workspace again.
func (s *service) holder(c *ctx) *who {
	ck, err := c.R.Cookie(cookie)
	if err != nil || ck.Value == "" {
		return nil
	}
	d, _ := s.a.DB.One("SELECT d.*,m.role FROM devices d JOIN users u ON u.id=d.user_id AND u.status='active' JOIN members m ON m.user_id=d.user_id AND m.workspace_id=d.workspace_id JOIN workspaces w ON w.id=d.workspace_id AND w.status='active' WHERE d.hash=?", platform.Hash(ck.Value))
	if d == nil {
		return nil
	}
	w := &who{device: d.I("id"), role: d.S("role")}
	w.user, _ = s.a.DB.One("SELECT * FROM users WHERE id=?", d.I("user_id"))
	w.ws, _ = s.a.DB.One("SELECT * FROM workspaces WHERE id=?", d.I("workspace_id"))
	if w.user == nil || w.ws == nil {
		return nil
	}
	w.loc = zone(w.user.S("timezone"))
	if d.I("seen_at") < platform.Now()-60 {
		_, _ = s.a.DB.Run("UPDATE devices SET seen_at=? WHERE id=?", platform.Now(), w.device)
	}
	return w
}

func reply(c *ctx, code int, v any) error {
	c.W.Header().Set("Cache-Control", "no-store")
	return c.JSON(code, v)
}

func problem(c *ctx, err error) error {
	var ue platform.UserError
	switch {
	case errors.As(err, &ue):
		return reply(c, 422, Row{"error": ue.Error()})
	case errors.Is(err, platform.ErrNotFound):
		return reply(c, 404, Row{"error": "This no longer exists."})
	case errors.Is(err, platform.ErrForbidden):
		return reply(c, 403, Row{"error": "Your role can read, but not change anything."})
	}
	slog.Error("pocket", "path", c.R.URL.Path, "err", err)
	return reply(c, 500, Row{"error": "Something went wrong. Please try again."})
}

// phone registers an address for paired phones. The device cookie opens nothing outside /pocket.
func (s *service) phone(pattern, min string, h func(*ctx, *who) error) {
	s.a.Public(pattern, func(c *ctx) error {
		w := s.holder(c)
		if w == nil {
			return reply(c, 401, Row{"error": "This phone is not connected."})
		}
		c.User, c.WS, c.Role = w.user, w.ws, w.role
		if !c.Can(min) {
			return problem(c, platform.ErrForbidden)
		}
		if c.R.Method != "GET" && !s.a.Allow(fmt.Sprint("phone:", w.device), 120, time.Minute) {
			return reply(c, 429, Row{"error": "Too many requests. Wait a moment."})
		}
		if err := h(c, w); err != nil {
			return problem(c, err)
		}
		return nil
	})
}

const manifest = `{"id":"/pocket/","name":"Thimble","short_name":"Thimble","description":"Say it, snap it, keep it","start_url":"/pocket/","scope":"/pocket/","display":"standalone","orientation":"portrait","background_color":"#0d2b33","theme_color":"#0d2b33","icons":[{"src":"/static/icon-192.png","sizes":"192x192","type":"image/png"},{"src":"/static/icon-512.png","sizes":"512x512","type":"image/png"},{"src":"/static/icon-512.png","sizes":"512x512","type":"image/png","purpose":"maskable"}]}`

// version changes whenever a file of the phone app changes, so that phones load the new one.
func version() string {
	h := sha256.New()
	for _, f := range []string{"static/pocket.js", "static/pocket.css", "static/sw.js", "templates/pocket.html"} {
		b, _ := fs.ReadFile(web.FS, f)
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}

func (s *service) phoneRoutes() {
	a := s.a
	// the page holds no personal data, so it can be stored on the phone and opened without a connection
	a.Public("GET /pocket/{$}", func(c *ctx) error {
		c.User = nil
		c.W.Header().Set("Cache-Control", "no-cache")
		return c.Render("pocket", Row{"Title": "Pocket"})
	})
	a.Mux.HandleFunc("GET /pocket/manifest.webmanifest", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/manifest+json")
		_, _ = w.Write([]byte(manifest))
	})
	worker, _ := fs.ReadFile(web.FS, "static/sw.js")
	script := strings.Replace(string(worker), "@VERSION@", version(), 1)
	a.Mux.HandleFunc("GET /pocket/sw.js", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write([]byte(script))
	})
	a.Public("POST /pocket/api/pair", func(c *ctx) error {
		if !a.Allow("pair:"+c.IP(), 10, 10*time.Minute) || !a.Allow("pair", 300, 10*time.Minute) {
			return reply(c, 429, Row{"error": "Too many attempts. Wait ten minutes."})
		}
		p, err := a.DB.One("SELECT * FROM pairings WHERE hash=? AND expires_at>?", platform.Hash(cleanCode(c.F("code"))), platform.Now())
		if err != nil {
			return problem(c, err)
		}
		if p == nil {
			return problem(c, platform.UserError("This code is wrong or older than ten minutes. Create a new one in the panel."))
		}
		w, _ := a.DB.One("SELECT w.* FROM workspaces w JOIN members m ON m.workspace_id=w.id JOIN users u ON u.id=m.user_id AND u.status='active' WHERE w.id=? AND u.id=? AND w.status='active'", p.I("workspace_id"), p.I("user_id"))
		if w == nil {
			return problem(c, platform.UserError("This account can no longer connect phones."))
		}
		if n, err := a.DB.Changed("DELETE FROM pairings WHERE id=?", p.I("id")); err != nil || n == 0 {
			return problem(c, platform.UserError("This code was already used."))
		}
		secret, err := s.addDevice(w, p.I("user_id"), c.F("name"), c.R.UserAgent())
		if err != nil {
			return problem(c, err)
		}
		// a new account has no time zone yet, and the phone knows where it is
		if z := c.F("zone"); zone(z) != time.UTC {
			_, _ = a.DB.Run("UPDATE users SET timezone=? WHERE id=? AND timezone='UTC'", z, p.I("user_id"))
		}
		s.setCookie(c, secret, 400*86400)
		c.User, _ = a.DB.One("SELECT * FROM users WHERE id=?", p.I("user_id"))
		c.WS = w
		c.Audit("devices.pair", platform.Trunc(60, c.F("name")))
		a.Notify(p.I("user_id"), "A phone was connected: "+platform.Trunc(60, c.F("name")), "/app/devices")
		s.tell(p.I("user_id"), "paired", 0)
		return reply(c, 200, Row{"ok": true})
	})
	s.phone("GET /pocket/api/me", "viewer", func(c *ctx, w *who) error {
		sight, speech := s.senses(w.ws)
		d, _ := a.DB.One("SELECT name FROM devices WHERE id=?", w.device)
		acts, err := a.DB.All("SELECT name,sentence,example FROM actions WHERE workspace_id=? AND status='active' ORDER BY name LIMIT 100", w.ws.I("id"))
		if err != nil {
			return err
		}
		return reply(c, 200, Row{"who": fmt.Sprintf("%d-%d", w.user.I("id"), w.ws.I("id")), "name": w.user.S("name"), "workspace": w.ws.S("name"), "device": d.S("name"), "write": c.Can("editor"), "model": s.model(w.ws).Ready(), "sight": sight, "speech": speech != "", "actions": acts})
	})
	s.phone("POST /pocket/api/leave", "viewer", func(c *ctx, w *who) error {
		_, err := a.DB.Run("DELETE FROM devices WHERE id=?", w.device)
		s.setCookie(c, "", -1)
		c.Audit("devices.leave", "")
		if err != nil {
			return err
		}
		return reply(c, 200, Row{"ok": true})
	})
	s.phone("POST /pocket/api/send", "editor", func(c *ctx, w *who) error {
		out, err := s.receive(c, w)
		if err != nil {
			return err
		}
		return reply(c, 200, out)
	})
	s.phone("GET /pocket/api/cards", "viewer", func(c *ctx, w *who) error {
		cs, err := s.cards(w, 30)
		if err != nil {
			return err
		}
		return reply(c, 200, Row{"cards": cs})
	})
	s.phone("POST /pocket/api/cards/{id}", "viewer", func(c *ctx, w *who) error {
		if err := s.press(c, w, c.ID("id")); err != nil {
			return err
		}
		return reply(c, 200, Row{"ok": true})
	})
	s.phone("GET /pocket/api/journal", "viewer", func(c *ctx, w *who) error {
		rows, more, err := s.journal(w, filterOf(c), Row{"n": c.F("page")}.I("n"), 30)
		if err != nil {
			return err
		}
		out := []Row{}
		for _, r := range rows {
			out = append(out, brief(r, w))
		}
		return reply(c, 200, Row{"rows": out, "more": more})
	})
	s.phone("POST /pocket/api/captures/{id}", "editor", func(c *ctx, w *who) error {
		if err := s.change(c, w, c.ID("id")); err != nil {
			return err
		}
		return reply(c, 200, Row{"ok": true})
	})
	s.phone("GET /pocket/media/{id}", "viewer", func(c *ctx, w *who) error { return s.media(c, w) })

	// the panel
	a.Member("GET /app/devices", "viewer", func(c *ctx) error {
		q, args := "SELECT d.*,u.name AS owner FROM devices d JOIN users u ON u.id=d.user_id WHERE d.workspace_id=?", []any{c.WSID()}
		if !c.Can("manager") {
			q, args = q+" AND d.user_id=?", append(args, c.UID())
		}
		rs, err := a.DB.All(q+" ORDER BY d.seen_at DESC", args...)
		if err != nil {
			return err
		}
		return c.Render("devices", Row{"Title": "Phones", "Rows": rows(rs, c.UID()), "Base": a.Cfg.BaseURL})
	})
	a.Member("POST /app/devices/pair", "viewer", func(c *ctx) error {
		code := newCode()
		_, _ = a.DB.Run("DELETE FROM pairings WHERE expires_at<? OR (user_id=? AND workspace_id=?)", platform.Now(), c.UID(), c.WSID())
		if _, err := a.DB.Insert("pairings", Row{"workspace_id": c.WSID(), "user_id": c.UID(), "hash": platform.Hash(code), "expires_at": platform.Now() + codeLife}); err != nil {
			return err
		}
		link := a.Cfg.BaseURL + "/pocket/#" + code
		pic, err := qr.SVG(link)
		if err != nil {
			return platform.UserError("BASE_URL is too long for a QR code.")
		}
		c.W.Header().Set("Cache-Control", "no-store")
		return c.Render("pair", Row{"Title": "Connect a phone", "QR": safe(pic), "Code": code[:4] + " " + code[4:], "Address": a.Cfg.BaseURL + "/pocket/", "Local": local(a.Cfg.BaseURL), "Plain": !strings.HasPrefix(a.Cfg.BaseURL, "https://")})
	})
	a.Member("POST /app/devices/here", "viewer", func(c *ctx) error {
		if s.holder(c) != nil {
			return platform.UserError("This browser is already connected.")
		}
		secret, err := s.addDevice(c.WS, c.UID(), "This browser", c.R.UserAgent())
		if err != nil {
			return err
		}
		s.setCookie(c, secret, 400*86400)
		c.Audit("devices.pair", "This browser")
		http.Redirect(c.W, c.R, "/pocket/", http.StatusSeeOther)
		return nil
	})
	a.Member("POST /app/devices/{id}/revoke", "viewer", func(c *ctx) error {
		d, err := a.Record("devices", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		if d.I("user_id") != c.UID() && !c.Can("manager") {
			return platform.ErrNotFound
		}
		if _, err := a.DB.Run("DELETE FROM devices WHERE id=?", d.I("id")); err != nil {
			return err
		}
		c.Audit("devices.revoke", d.S("name"))
		return c.Go("/app/devices", "Disconnected. The phone can no longer send or read anything.")
	})
}

func rows(rs []Row, me int64) []Row {
	for _, r := range rs {
		r["mine"] = r.I("user_id") == me
		r["system"] = system(r.S("agent"))
	}
	return rs
}

func system(agent string) string {
	for _, p := range [][2]string{{"iPhone", "iPhone"}, {"iPad", "iPad"}, {"Android", "Android"}, {"Windows", "Windows"}, {"Macintosh", "Mac"}, {"Linux", "Linux"}} {
		if strings.Contains(agent, p[0]) {
			return p[1]
		}
	}
	return "Unknown system"
}

func local(base string) bool {
	h := host(base)
	if i := strings.LastIndex(h, ":"); i > 0 {
		h = h[:i]
	}
	return slices.Contains([]string{"localhost", "127.0.0.1", "[::1]", "0.0.0.0"}, h)
}
