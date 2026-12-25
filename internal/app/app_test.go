package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/imranbru99/rabbit-r1-alternative-source-code/internal/platform"
	"github.com/imranbru99/rabbit-r1-alternative-source-code/web"
)

func TestMatch(t *testing.T) {
	for _, c := range []struct {
		sentence, text string
		want           map[string]string
	}{
		{"log {hours} hours on {project}", "Log 3 hours on Harbour Wing.", map[string]string{"hours": "3", "project": "Harbour Wing"}},
		{"parked at {place}", "parked  at P3 C14!", map[string]string{"place": "P3 C14"}},
		{"{who} is here", "Anna is here", map[string]string{"who": "Anna"}},
		{"lights off", "lights off", map[string]string{}},
		{"price of {x}? (now)", "price of tea? (now)", map[string]string{"x": "tea"}},
	} {
		if v, ok := match(c.sentence, c.text); !ok || !maps.Equal(v, c.want) {
			t.Errorf("%q: %v %v", c.text, v, ok)
		}
	}
	for s, x := range map[string]string{"log {hours} hours": "please log 3 hours", "lights off": "lights offline", "parked at {place}": "parked at "} {
		if v, ok := match(s, x); ok {
			t.Errorf("%q matched %q: %v", s, x, v)
		}
	}
	for _, s := range []string{"{a}", "{a} {b} is", "say {A}", "say {a} and {a}", "say {", ""} {
		if _, err := compile(s); err == nil {
			t.Errorf("%q was accepted", s)
		}
	}
}

func TestLearn(t *testing.T) {
	s, err := curl("curl -X POST 'https://api.example.com/v3/entries?for=Harbour%20Wing' \\\n  -H \"Authorization: Bearer {key:Time}\" -H 'Content-Type: application/json' --data-raw '{\"project\":\"Harbour Wing\",\"hours\":3,\"rate\":3.5,\"note\":\"v3\"}'")
	if err != nil {
		t.Fatal(err)
	}
	s = learn(s, map[string]string{"hours": "3", "project": "Harbour Wing"})
	if s.URL != "https://api.example.com/v3/entries?for={project}" || s.Body != `{"project":"{project}","hours":{hours},"rate":3.5,"note":"v3"}` || s.Method != "POST" {
		t.Errorf("%+v", s)
	}
	if x := learn(Step{URL: "https://a.example.com/{hours}/hours", Body: `{"n":3}`}, map[string]string{"n": "3", "word": "hours"}); x.URL != "https://a.example.com/{hours}/{word}" || x.Body != `{"n":{n}}` {
		t.Errorf("%+v", x)
	}
	r, err := s.fill(map[string]string{"hours": "4.5", "project": `A&B "x"` + "\n"})
	if err != nil || r.URL != "https://api.example.com/v3/entries?for=A%26B+%22x%22%0A" || !json.Valid([]byte(r.Body)) || !strings.Contains(r.Body, `"hours":4.5,`) {
		t.Errorf("%+v %v", r, err)
	}
	if s, err := curl(`curl -G https://a.example.com/find -d q=tea -d n=2`); err != nil || s.URL != "https://a.example.com/find?q=tea&n=2" || s.Method != "GET" {
		t.Errorf("%+v %v", s, err)
	}
	for _, c := range []string{"wget x", "curl", "curl -F a=b https://a.example.com", "curl -d @file https://a.example.com", "curl 'https://a.example.com", "curl file:///etc/passwd", "curl https://{host}/x", "curl https://u:p@a.example.com/"} {
		if s, err := curl(c); err == nil {
			t.Errorf("%q was accepted: %+v", c, s)
		}
	}
}

func TestFillStaysInPlace(t *testing.T) {
	s := Step{Kind: "request", Method: "POST", URL: "https://a.example.com/x/{v}?q={v}", Body: `{"a":{v},"b":"{v}","c":"\"{v}"}`}
	for _, v := range []string{`1,"admin":true`, `"}`, `\`, "null", "1e3", "[1]", `{"x":1}`, "a/b?c#d"} {
		r, err := s.fill(map[string]string{"v": v})
		if err != nil {
			t.Fatal(err)
		}
		var x map[string]any
		if json.Unmarshal([]byte(r.Body), &x) != nil || len(x) != 3 || x["b"] != v || x["c"] != `"`+v {
			t.Errorf("%q broke out of the body: %s", v, r.Body)
		}
		if strings.Count(r.URL, "/") != 4 || strings.Count(r.URL, "?") != 1 || strings.Contains(r.URL, "#") {
			t.Errorf("%q broke out of the address: %s", v, r.URL)
		}
	}
	if _, err := s.fill(map[string]string{"v": ".."}); err == nil {
		t.Error("path traversal accepted")
	}
	if _, err := (Step{Kind: "request", Method: "GET", URL: "https://a.example.com/", Head: "X: {v}"}).fill(map[string]string{"v": "a\r\nCookie: b"}); err == nil {
		t.Error("header break accepted")
	}
}

func TestPick(t *testing.T) {
	j := `{"data":[{"id":12345678901234567890,"ok":true}],"name":"x"}`
	for p, want := range map[string]string{"data.0.id": "12345678901234567890", "name": "x", "data.0.ok": "true", "": j} {
		if v, ok := pick(j, p); !ok || v != want {
			t.Errorf("%s: %s", p, v)
		}
	}
	for _, p := range []string{"data.1", "data.x", "name.y", "none"} {
		if _, ok := pick(j, p); ok {
			t.Error("found", p)
		}
	}
}

func TestWhen(t *testing.T) {
	now := time.Date(2026, 12, 23, 15, 4, 5, 0, time.UTC) // a Wednesday
	for in, want := range map[string]string{
		"call Anna tomorrow at 9":       "call Anna|2026-12-24 09:00",
		"call Anna at 5 pm":             "call Anna|2026-12-23 17:00",
		"call Anna at 9":                "call Anna|2026-12-24 09:00",
		"water plants on friday":        "water plants|2026-12-25 09:00",
		"next Wednesday at 14:30 stand": "stand|2026-12-30 14:30",
		"in 20 minutes check the oven":  "check the oven|2026-12-23 15:24",
		"renew pass on 3 March":         "renew pass|2027-03-03 09:00",
		"renew pass on March 3rd at 8":  "renew pass|2027-03-03 08:00",
		"get it back in 2 weeks":        "get it back|2027-01-06 15:04",
		"cinema tonight":                "cinema|2026-12-23 20:00",
	} {
		s, at, ok := When(in, now)
		if got := s + "|" + at.Format("2006-01-02 15:04"); !ok || got != want {
			t.Errorf("%q: %s", in, got)
		}
	}
	for _, in := range []string{"buy 3 lamps", "meet at the station", "on 31 feb nothing", "may be late"} {
		if s, _, ok := When(in, now); ok || s != in {
			t.Errorf("%q was read as a time: %q", in, s)
		}
	}
}

func TestSum(t *testing.T) {
	for in, want := range map[string]string{"18% of 1240": "223.2", "What is 12*7?": "84", "3 plus 4": "7", "10/2": "5", "0.1+0.2": "0.3"} {
		if v, ok := sum(in); !ok || v != want {
			t.Errorf("%q: %s %v", in, v, ok)
		}
	}
	for _, in := range []string{"2026-12-24", "24/12/2026", "42", "call 030 1234", "1/0", "--"} {
		if v, ok := sum(in); ok {
			t.Errorf("%q became %s", in, v)
		}
	}
}

func picture(w, h int) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{220, 30, 30, 255}
			if x >= w/2 {
				c = color.RGBA{30, 30, 220, 255}
			}
			m.SetRGBA(x, y, c)
		}
	}
	return m
}

func TestMedia(t *testing.T) {
	var j, p bytes.Buffer
	_ = jpeg.Encode(&j, picture(400, 200), nil)
	_ = png.Encode(&p, picture(3200, 800))
	// the camera was turned by a quarter and wrote down a place
	exif := []byte("Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00SECRETPLACE")
	raw := append([]byte{0xff, 0xd8, 0xff, 0xe1}, binary.BigEndian.AppendUint16(nil, uint16(len(exif)+2))...)
	raw = append(append(raw, exif...), j.Bytes()[2:]...)
	kind, mime, out, err := Media(raw)
	if err != nil || kind != "photo" || mime != "image/jpeg" || bytes.Contains(out, []byte("SECRETPLACE")) || bytes.Contains(out, []byte("Exif")) {
		t.Fatal(kind, mime, err)
	}
	m, _ := jpeg.Decode(bytes.NewReader(out))
	if m.Bounds().Dx() != 200 || m.Bounds().Dy() != 400 {
		t.Fatal("not turned:", m.Bounds())
	}
	if r, _, b, _ := m.At(100, 50).RGBA(); r < b {
		t.Error("turned the wrong way")
	}
	if _, _, out, err = Media(p.Bytes()); err != nil {
		t.Fatal(err)
	}
	if c, _ := jpeg.DecodeConfig(bytes.NewReader(out)); c.Width != 1600 || c.Height != 400 {
		t.Error("not made smaller", c.Width, c.Height)
	}
	huge := append([]byte{}, p.Bytes()...)
	binary.BigEndian.PutUint32(huge[16:], 60000)
	binary.BigEndian.PutUint32(huge[20:], 60000)
	for n, b := range map[string][]byte{"svg": []byte("<svg onload=x>"), "html": []byte("<html>"), "gif": []byte("GIF89a...."), "cut": j.Bytes()[:200], "huge": huge, "large": make([]byte, maxFile+1), "empty": {}} {
		if _, _, _, err := Media(b); err == nil {
			t.Error("accepted", n)
		}
	}
	if k, m, _, err := Media([]byte("\x1a\x45\xdf\xa3 sound")); k != "voice" || m != "audio/webm" || err != nil {
		t.Error(k, m, err)
	}
	for n := range 40 { // a damaged header must not stop the server
		orientation(raw[:n])
	}
}

func setup(t *testing.T) (*service, *who) {
	t.Helper()
	a, err := platform.New(platform.Config{DataDir: t.TempDir(), Secret: "x", BaseURL: "http://localhost"}, Brand, web.FS)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.DB.Close() })
	bg, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	if err := Setup(bg, a); err != nil {
		t.Fatal(err)
	}
	u, err := a.CreateUser("Ann", "ann@demo.test", "long-password-1", "user")
	if err != nil {
		t.Fatal(err)
	}
	ws, err := a.CreateWorkspace("W", u)
	if err != nil {
		t.Fatal(err)
	}
	user, _ := a.DB.One("SELECT * FROM users WHERE id=?", u)
	w, _ := a.DB.One("SELECT * FROM workspaces WHERE id=?", ws)
	return &service{a: a, jobs: make(chan struct{}, 4)}, &who{user: user, ws: w, role: "owner", loc: time.UTC}
}

func TestPrivateAddressIsBlocked(t *testing.T) {
	hit := false
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hit = true }))
	defer srv.Close()
	s, w := setup(t)
	if err := s.teach(w.ws.I("id"), w.user.I("id"), "Peek", "peek inside", "peek inside", "", Step{Kind: "request", Method: "GET", URL: srv.URL}); err != nil {
		t.Fatal(err)
	}
	a, _ := s.find(w.ws.I("id"), "peek inside")
	id, err := s.start(w, a, 0, "peek inside", map[string]string{}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	s.advance(id, false)
	x, _ := s.load(id)
	if hit || x.S("status") != "failed" || !strings.Contains(x.log[0].Reply, "private") {
		t.Error("the private address was reached:", hit, x.Row)
	}
	_, _ = s.a.DB.Run("UPDATE workspaces SET llm_base=?,llm_model='m' WHERE id=?", srv.URL, w.ws.I("id"))
	w.ws, _ = s.a.DB.One("SELECT * FROM workspaces WHERE id=?", w.ws.I("id"))
	card, _ := s.a.DB.Insert("cards", Row{"workspace_id": w.ws.I("id"), "user_id": w.user.I("id"), "uid": "12345678", "status": "working", "created_at": 1, "updated_at": 1})
	s.think(w, card, "hello")
	if c, _ := s.a.DB.One("SELECT * FROM cards WHERE id=?", card); hit || !strings.Contains(c.S("body"), "private") {
		t.Error("the model address was reached:", c)
	}
}

func TestConfirmation(t *testing.T) {
	var mu sync.Mutex
	got := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, r.Method+" "+r.URL.String()+" "+r.Header.Get("Authorization")+" "+string(b))
		mu.Unlock()
		if r.URL.Path == "/move" {
			http.Redirect(w, r, "/new", http.StatusTemporaryRedirect)
			return
		}
		fmt.Fprintf(w, `{"id":7,"echo":%q}`, r.Header.Get("Authorization"))
	}))
	defer srv.Close()
	s, w := setup(t)
	s.a.Cfg.AllowPrivateNet = true
	ws, me := w.ws.I("id"), w.user.I("id")
	_, _ = s.a.DB.Insert("credentials", Row{"workspace_id": ws, "created_at": 1, "name": "Time", "site": srv.URL, "value": s.a.Seal("top-secret")})
	_, _ = s.a.DB.Insert("credentials", Row{"workspace_id": ws, "created_at": 1, "name": "Other", "site": "https://other.example.com", "value": s.a.Seal("other-secret")})
	_ = s.teach(ws, me, "Log", "log 3 on X", "log {n} on {p}", "", Step{Kind: "request", Method: "POST", URL: srv.URL + "/e", Head: "Authorization: Bearer {key:time}", Body: `{"n":{n},"p":"{p}"}`, Save: "id", Path: "id"}, Step{Kind: "say", Text: "Entry {id}"})
	begin := func(text string) *run {
		a, v := s.find(ws, text)
		id, err := s.start(w, a, 0, text, v, false, false)
		if err != nil {
			t.Fatal(err)
		}
		s.advance(id, false)
		x, _ := s.load(id)
		return x
	}
	finish := func(id int64) *run {
		for range 100 {
			if x, _ := s.load(id); x.S("status") != "running" {
				return x
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("still running")
		return nil
	}
	x := begin("log 3 on {key:Other}")
	if len(got) != 0 || x.S("status") != "waiting" || strings.Contains(pack(x.next()), "top-secret") {
		t.Fatal("sent before the yes, or the key is visible", got, x.next())
	}
	// ten impatient taps send one request
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() { _ = s.answer(w, x.I("id"), 0, true) })
	}
	wg.Wait()
	x = finish(x.I("id"))
	if len(got) != 1 || !strings.Contains(got[0], "Bearer top-secret") || strings.Contains(got[0], "other-secret") || x.S("status") != "done" || x.log[1].Reply != "Entry 7" {
		t.Error(got, x.S("status"), x.log)
	}
	if strings.Contains(x.S("log"), "top-secret") {
		t.Error("the echoed key was stored")
	}
	// another person, another step and a late answer are refused
	other := &who{user: Row{"id": me + 1}, ws: w.ws}
	x = begin("log 3 on X")
	if s.answer(other, x.I("id"), 0, true) == nil || s.answer(w, x.I("id"), 1, true) == nil {
		t.Error("wrong answer accepted")
	}
	_, _ = s.a.DB.Run("UPDATE runs SET updated_at=updated_at-4000 WHERE id=?", x.I("id"))
	_ = s.answer(w, x.I("id"), 0, true)
	if x = finish(x.I("id")); x.S("status") != "cancelled" || len(got) != 1 {
		t.Error("an old question was carried out", x.S("status"), len(got))
	}
	// a key does not go to another service, and a redirect is not followed
	_ = s.teach(ws, me, "Wrong", "wrong key", "wrong key", "", Step{Kind: "request", Method: "GET", URL: srv.URL + "/w?k={key:Other}"})
	if x = begin("wrong key"); x.S("status") != "failed" || len(got) != 1 {
		t.Error("key sent to another service", got)
	}
	_ = s.teach(ws, me, "Move", "move on", "move on", "", Step{Kind: "request", Method: "GET", URL: srv.URL + "/move"})
	if x = begin("move on"); x.S("status") != "failed" || len(got) != 2 {
		t.Error("redirect followed", got)
	}
}

func TestTwiceSentIsStoredOnce(t *testing.T) {
	s, w := setup(t)
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			if _, err := s.take(w, parcel{uid: "same-uid-1", text: "One note"}); err != nil {
				t.Error(err)
			}
			if _, err := s.take(w, parcel{uid: "same-uid-2", intent: "ask", text: "note One card"}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n, c := s.a.DB.Int("SELECT COUNT(*) FROM captures"), s.a.DB.Int("SELECT COUNT(*) FROM cards"); n != 2 || c != 1 {
		t.Error(n, "captures,", c, "cards")
	}
}

func TestLimits(t *testing.T) {
	s, w := setup(t)
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() { _, _ = s.addDevice(w.ws, w.user.I("id"), "p", "") })
	}
	wg.Wait()
	if n := s.a.DB.Int("SELECT COUNT(*) FROM devices"); n != 2 {
		t.Error("devices:", n)
	}
	_, _ = s.a.DB.Exec("INSERT INTO captures(id,workspace_id,user_id,uid,created_at,updated_at) VALUES(900,?,?,'x',1,1)", w.ws.I("id"), w.user.I("id"))
	_, _ = s.a.DB.Exec("INSERT INTO media(capture_id,workspace_id,type,size,data) VALUES(900,?,'audio/webm',?,x'00')", w.ws.I("id"), 200<<20-100)
	for i := range 6 {
		wg.Go(func() {
			_, _ = s.take(w, parcel{uid: fmt.Sprint("voice-uid-", i), file: append([]byte("\x1a\x45\xdf\xa3"), make([]byte, 56)...)})
		})
	}
	wg.Wait()
	if n := s.a.DB.Int("SELECT COUNT(*) FROM media"); n != 2 {
		t.Error("recordings beyond the plan:", n-1)
	}
}

func TestReminder(t *testing.T) {
	s, w := setup(t)
	_, _ = s.take(w, parcel{uid: "remind-01", kind: "task", text: "Open the door"})
	_, _ = s.a.DB.Exec("UPDATE captures SET due=?", platform.Now()-5)
	s.remind()
	s.remind()
	if n := s.a.DB.Int("SELECT COUNT(*) FROM cards WHERE title='Due now'"); n != 1 {
		t.Error("cards:", n)
	}
}
