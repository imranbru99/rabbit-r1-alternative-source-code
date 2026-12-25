// Package app contains the product modules.
package app

import "github.com/imranbru99/rabbit-r1-alternative-source-code/internal/platform"

// Brand is the product description used on every page.
var Brand = platform.Brand{
	Name: "Thimble", Tagline: "Say it, snap it, keep it",
	Description: "Thimble turns the phone you already own into a pocket assistant. Hold one button to talk, catch notes, photos and tasks even without a connection, and teach it actions by example. It runs on your own server.",
	Repo:        "https://github.com/imranbru99/rabbit-r1-alternative-source-code",
	Features: []platform.Feature{
		{Icon: "mic", Title: "One button for your thumb", Text: "Hold it to talk, tap it to type. Answers land on a stack of cards that you flick away when you are done."},
		{Icon: "bolt", Title: "Caught without a connection", Text: "Notes, photos and recordings wait on the phone while you are in a tunnel, and go out by themselves when the connection returns."},
		{Icon: "play", Title: "Actions you teach", Text: "Say an example sentence, tap the words that change, paste one web request. From then on the sentence does the work."},
		{Icon: "shield", Title: "You see it before it happens", Text: "Every request that can change something is shown word for word, and nothing is sent until you say yes."},
		{Icon: "book", Title: "A journal you can search", Text: "Captures become notes and tasks, sorted into pockets, with reminders. Export everything as CSV or as a ZIP file with your photos."},
		{Icon: "key", Title: "Phones you can cut off", Text: "Connect a phone with a QR code or a short code. Lost it? One click in the panel, and it can neither read nor send."},
	},
	FAQ: []platform.QA{
		{Q: "Is Thimble a device?", A: "No. It is software for a phone you already have. There is no hardware and no firmware. The phone opens a web app that you can put on the home screen."},
		{Q: "Do I need a language model?", A: "No. Notes, photos, tasks with reminders, search, sums and taught actions work without one. A connected model adds free answers, and it can recognise an action when you say it differently."},
		{Q: "What happens to my photos?", A: "They are checked, saved again without place and camera data, and stored in the database on your server. Only you can open them until you share a capture. If you connect a model that reads images, it receives the photo to describe it."},
		{Q: "How does it understand speech?", A: "In one of two ways, and you choose. A speech model connected by your workspace writes down what you said, or the speech recognition of your browser does, which may send sound to the maker of the browser. With neither, the recording is kept as a voice note."},
		{Q: "Can it order things or use my apps for me?", A: "Only through actions that you taught. An action is a web request to a service with an address for it. Thimble does not press buttons in other apps or websites."},
		{Q: "Does it remind me when the app is closed?", A: "A due task puts a card on the stack and a notification in the panel. Thimble does not send push messages to a closed app."},
		{Q: "Is this the Rabbit R1 software?", A: "No. Thimble is an independent project with its own code and has no connection to Rabbit Inc."},
	},
	Plans: []platform.Plan{
		{Key: "free", Name: "One pocket", Blurb: "For yourself and one or two phones.", Limits: map[string]int64{"questions": 200, "seats": 2, "devices": 2, "actions": 5, "storage": 200}, Perks: []string{"2 phones, 2 seats", "5 taught actions", "200 model answers a month", "200 MB for photos and recordings"}},
		{Key: "team", Name: "Workwear", Blurb: "For crews that are out all day.", Price: 1900, Limits: map[string]int64{"questions": 5000, "seats": 15, "devices": 30, "actions": 100, "storage": 10240}, Perks: []string{"30 phones, 15 seats", "100 taught actions", "5,000 model answers a month", "10 GB for photos and recordings"}},
		{Key: "org", Name: "Overcoat", Blurb: "For organisations with room for more.", Price: 9900, Limits: map[string]int64{"questions": -1, "seats": -1, "devices": -1, "actions": -1, "storage": -1}, Perks: []string{"Unlimited phones and seats", "Unlimited taught actions", "Unlimited model answers", "Unlimited storage"}},
	},
	Nav: []platform.NavItem{
		{Href: "/app/journal", Label: "Journal", Icon: "book", Min: "viewer"}, {Href: "/app/pockets", Label: "Pockets", Icon: "folder", Min: "viewer"}, {Href: "/app/actions", Label: "Taught actions", Icon: "play", Min: "viewer"}, {Href: "/app/devices", Label: "Phones", Icon: "mic", Min: "viewer"}, {Href: "/app/credentials", Label: "Keys", Icon: "key", Min: "manager"}, {Href: "/app/senses", Label: "Models", Icon: "cpu", Min: "manager"},
	},
	Metrics: map[string]string{"questions": "model answers"},
	Post: platform.Post{Title: "Catch it first, sort it later", Summary: "A thought on a building site has about five seconds.",
		Body: "Your hands are full, the phone is in a pocket and the idea is good. If catching it takes longer than the thought itself, it is gone.\n\nSpeak or type it as it comes, without a title and without a folder. Sort once a day at a table, with coffee. Half of the notes will turn out to be finished already, and the others now have your full attention.\n\nThimble has one button for this, and it also catches when there is no connection. What it does with a note is shown to you before it happens."},
	About:     []string{"A good thought lasts about as long as it takes to unlock a phone, find an app and wait for it to load.", "Thimble shortens that to one press of the thumb. It is made for people who work standing up: on site, in the shop, on the train. What they catch belongs to them and stays on a server they control."},
	DocsIntro: "Send captures from other tools, ask from a script and confirm actions through the REST API.",
}
