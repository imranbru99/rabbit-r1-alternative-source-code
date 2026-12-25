package app

import (
	"embed"
	"fmt"
	"time"

	"github.com/imranbru99/rabbit-r1-alternative-source-code/internal/platform"
)

//go:embed demo/*.jpg
var pictures embed.FS

func (s *service) teach(ws, owner int64, name, example, sentence, about string, steps ...Step) error {
	id, err := s.a.DB.Insert("actions", Row{"workspace_id": ws, "created_by": owner, "created_at": platform.Now(), "name": name, "example": example, "sentence": sentence, "about": about, "status": "active"})
	for i, st := range steps {
		if err == nil {
			_, err = s.a.DB.Insert("steps", Row{"workspace_id": ws, "action_id": id, "pos": i + 1, "data": pack(st)})
		}
	}
	return err
}

// starter gives a new workspace two actions that work without any outside service.
func (s *service) starter(ws, owner int64) error {
	for _, p := range []string{"Work", "Home"} {
		if _, err := s.a.DB.Insert("pockets", Row{"workspace_id": ws, "created_by": owner, "created_at": platform.Now(), "name": p}); err != nil {
			return err
		}
	}
	if err := s.teach(ws, owner, "Remember the parking space", "parked at level 3 C14", "parked at {place}", "Keeps the place in the journal", Step{Kind: "keep", Text: "The car is parked at {place}."}, Step{Kind: "say", Text: "Got it: {place}. Ask “find parked” when you need it."}); err != nil {
		return err
	}
	return s.teach(ws, owner, "Lend something", "lent the ladder to Jonas", "lent {thing} to {person}", "Makes a task to get it back in two weeks", Step{Kind: "keep", Text: "Get {thing} back from {person} in 2 weeks", Task: true}, Step{Kind: "say", Text: "I will remind you to get {thing} back from {person} in two weeks."})
}

// Seed adds sample records for the demo.
func Seed(a *platform.App, ws, owner int64) error {
	s := &service{a: a, jobs: make(chan struct{}, 4)}
	if err := s.starter(ws, owner); err != nil {
		return err
	}
	now := time.Now().UTC()
	pocket, err := a.DB.Insert("pockets", Row{"workspace_id": ws, "created_by": owner, "created_at": now.Unix(), "name": "Harbour site", "about": "New wing of the museum"})
	if err != nil {
		return err
	}
	if _, err := a.DB.Insert("credentials", Row{"workspace_id": ws, "created_by": owner, "created_at": now.Unix(), "name": "Timesheet", "site": "https://time.example.com", "value": a.Seal("demo-token")}); err != nil {
		return err
	}
	if err := s.teach(ws, owner, "Log hours", "log 3 hours on Harbour", "log {hours} hours on {project}", "Adds an entry to the timesheet",
		Step{Kind: "request", Method: "POST", URL: "https://time.example.com/api/entries", Head: "Authorization: Bearer {key:Timesheet}\nContent-Type: application/json", Body: "{\"project\": \"{project}\", \"hours\": {hours}}", Save: "entry", Path: "id"},
		Step{Kind: "say", Text: "{hours} hours on {project} are in the timesheet, entry {entry}."}); err != nil {
		return err
	}
	at := func(days, hour, minute int) int64 {
		t := time.Date(now.Year(), now.Month(), now.Day()-days, hour, minute, 0, 0, time.UTC)
		if days >= 0 && t.After(now) {
			t = now.Add(-time.Duration(40-minute/2) * time.Minute)
		}
		return t.Unix()
	}
	evening := time.Date(now.Year(), now.Month(), now.Day(), 17, 30, 0, 0, time.UTC).Unix()
	if evening < now.Unix()+600 {
		evening += 86400
	}
	for i, c := range []struct {
		kind, text, seen, file string
		at, due                int64
		done, shared, pocket   bool
	}{
		{kind: "note", text: "Paint for the stairwell is RAL 7044, two buckets left in the basement", at: at(6, 9, 12), pocket: true, shared: true},
		{kind: "task", text: "Send the corrected offer to Petra", at: at(5, 14, 3), done: true},
		{kind: "note", text: "Lunch with Amira", seen: "Receipt from Café Molo for two people: soup of the day, fish plate, two coffees. Total 43.60.", file: "receipt", at: at(4, 13, 25)},
		{kind: "note", text: "Idea: put the opening hours on the glass, not on the wall. People read them while they wait at the door.", at: at(3, 17, 48), pocket: true},
		{kind: "task", text: "Order two rolls of the wide masking tape", at: at(2, 10, 31), pocket: true, shared: true},
		{kind: "note", text: "Plan for the ground floor", seen: "Whiteboard with a floor plan. Three rooms: Foyer, Hall A, Hall B. An arrow marks the entrance. Written below: test walk 3 April, signs in SV, EN, AR.", file: "board", at: at(1, 11, 2), pocket: true, shared: true},
		{kind: "task", text: "Call the lift company about the noise", at: at(1, 16, 20), due: at(-1, 9, 0)},
		{kind: "note", text: "Parked here", seen: "A concrete pillar in a car park with the sign P3 and C 14.", file: "pillar", at: at(0, 8, 5)},
		{kind: "task", text: "Pick up the keys from Jonas", at: at(0, 8, 40), due: evening},
	} {
		r := Row{"workspace_id": ws, "user_id": owner, "uid": fmt.Sprint("sample-", i), "kind": c.kind, "text": c.text, "seen": c.seen, "done": c.done, "shared": c.shared, "due": c.due, "created_at": c.at, "updated_at": c.at}
		if c.pocket {
			r["pocket_id"] = pocket
		}
		if c.file != "" {
			r["media"], r["state"] = "photo", "done"
		}
		id, err := a.DB.Insert("captures", r)
		if err != nil {
			return err
		}
		if c.file != "" {
			b, err := pictures.ReadFile("demo/" + c.file + ".jpg")
			if err != nil {
				return err
			}
			if _, err := a.DB.Insert("media", Row{"capture_id": id, "workspace_id": ws, "type": "image/jpeg", "size": len(b), "data": b}); err != nil {
				return err
			}
		}
	}
	u, err := a.DB.One("SELECT * FROM users WHERE id=?", owner)
	if err != nil {
		return err
	}
	w, err := a.DB.One("SELECT * FROM workspaces WHERE id=?", ws)
	if err != nil {
		return err
	}
	p := &who{user: u, ws: w, role: "owner", loc: time.UTC}
	for i, q := range []string{"find paint", "18% of 1240", "log 3 hours on Harbour"} {
		if _, err := s.take(p, parcel{uid: fmt.Sprint("sample-card-", i), intent: "ask", text: q, at: platform.Now()}); err != nil {
			return err
		}
	}
	for _, d := range []string{"Olivia's phone"} {
		if _, err := s.addDevice(w, owner, d, "Mozilla/5.0 (Linux; Android 16; Pixel 9)"); err != nil {
			return err
		}
	}
	return nil
}
