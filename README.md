<p align="center"><img src="web/static/icon.svg" width="72" alt="Thimble logo"></p>
<h1 align="center">Thimble: Rabbit R1 alternative in Go</h1>
<p align="center">A self-hosted pocket assistant for the phone you already own: hold to talk, capture offline, teach it actions.<br>Full source code: pocket web app, desktop panel, team roles, billing, support desk and admin.</p>

> **This is software, not a device.** There is no hardware and no firmware here. Thimble is a web app that runs on your own server and can be added to the home screen of a phone.

<p align="center"><img src="docs/screenshots/phone-stack.jpg" width="230" alt="A card asks before a request is sent"> <img src="docs/screenshots/phone-listen.jpg" width="230" alt="Hold to talk"> <img src="docs/screenshots/phone-photo.jpg" width="230" alt="Photo with a caption"> <img src="docs/screenshots/phone-offline.jpg" width="230" alt="Two entries wait for a connection"></p>

## What it does

**In your pocket**

- **One big button**: hold it to talk, tap it to type, slide up to cancel
- **A stack of cards**: swipe through answers, clear them, or keep them in the journal
- **Offline queue**: notes, photos, recordings and questions wait on the phone and are sent once, with their original time, when the app is online again
- **Photos** are made smaller on the phone, checked by content on the server and saved again without place and camera data

**Actions you teach by example**

- Type a sentence such as `log 3 hours on Harbour` and tap the words that change
- Paste one `curl` command that works. Thimble finds the example values and turns them into blanks
- Test it step by step. Pass a part of one reply on to the next step
- A request that can change something is shown in full and sent only after you say yes. Ten impatient taps send it once
- Keys are stored encrypted, are sent only to their own service and are removed from the logs

**At your desk**

- A searchable journal of notes and tasks with pockets, reminders and sharing
- Export as CSV, or as a ZIP file with Markdown text, photos and recordings
- Connect phones by QR code or short code, and disconnect a lost one at once

**Without a language model** you still get notes, tasks, reminders, search, sums and taught actions.

## Screenshots

| Today | Teach by example |
| --- | --- |
| ![Desktop panel](docs/screenshots/today.jpg) | ![Tap the words that change](docs/screenshots/teach.jpg) |

| Steps of an action | Connect a phone |
| --- | --- |
| ![Action with its steps](docs/screenshots/action.jpg) | ![QR code and short code](docs/screenshots/pair.jpg) |

| Journal | A photo |
| --- | --- |
| ![Journal](docs/screenshots/journal.jpg) | ![Photo with its description](docs/screenshots/capture.jpg) |

| Public site | Journal on the phone |
| --- | --- |
| ![Home page](docs/screenshots/home.jpg) | <img src="docs/screenshots/phone-journal.jpg" width="230" alt="Journal on the phone"> |

The photos in the demo workspace are drawings, and their descriptions are sample texts.

## Connect your phone

1. Set `BASE_URL` to the HTTPS address of your server.
2. Open **Phones** in the panel and choose **Connect a phone**.
3. Scan the QR code, or open `/pocket/` on the phone and type the code. It works once and for ten minutes.
4. Add the page to the home screen.

To look around on one computer, choose **Use this browser** instead.

## API example

```bash
curl -X POST http://127.0.0.1:8080/api/v1/captures \
  -H "Authorization: Bearer $API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"kind": "task", "text": "Water the plants tomorrow at 9"}'
```

`POST /api/v1/ask` returns a card. When its status is `waiting`, it contains the exact request, and `POST /api/v1/cards/{id}` with `{"do": "yes", "step": 0}` carries it out.

## Business features in every workspace

| Area | What is included |
| --- | --- |
| Public site | Home, features, pricing, about, FAQ, blog, contact, status, API docs, terms, privacy, sitemap |
| Accounts | Sign-up, sign-in, password reset, device list, rate limits |
| Teams | Several workspaces per user, email invitations, seat limits |
| Billing | Plans with enforced limits, invoices, manual payment approval, Stripe Checkout with signed webhooks |
| Support | Ticket threads between customers and staff |
| API | REST API, scoped keys (read-only or read and write), 120 requests a minute per key |
| Data | Search, filters and CSV export in every module |
| Administration | Users, workspaces, invoices, support desk, messages, blog, email log, audit log, settings |
| Live updates | Notifications over server-sent events |

## Roles

| Role | Access |
| --- | --- |
| Owner | Everything in the workspace, including plan and payments |
| Manager | Team, API keys, models, stored keys, all phones, activity log |
| Editor | Capture, ask, teach and run actions |
| Viewer | Read shared entries and export |
| Support (platform) | Users and workspaces (read), tickets, contact messages |
| Administrator (platform) | The whole installation |

## Quick start

You need Go 1.27 or newer, or Docker.

```bash
git clone https://github.com/imranbru99/rabbit-r1-alternative-source-code.git
cd rabbit-r1-alternative-source-code
go run . -demo
```

Open http://127.0.0.1:8080 and sign in with `owner@demo.test` and `demo-pass-2026`. The same password works for `admin@`, `support@`, `manager@`, `editor@` and `viewer@demo.test`. The `-demo` flag is for local testing only.

### Production

```bash
cp .env.example .env
# set BASE_URL, ADMIN_EMAIL and ADMIN_PASSWORD in .env
docker compose up -d --build
```

Put a reverse proxy with HTTPS in front of port 8080 and set `TRUST_PROXY=true` in `.env`, so that limits count each visitor and not the proxy. The proxy has to add the visitor's address to `X-Forwarded-For`, and port 8080 should be reachable only through it. Back up the `data` volume: it holds the database and the encryption key.

## Connecting a language model

A model is optional. It adds free answers based on your journal, and it recognises a taught action when you say it in other words. You still confirm the action. Any endpoint in the OpenAI format works, hosted or on your own computer.

Under **Models** a manager can add two more abilities:

- **Images**: tick the box if the model reads images. New photos are then sent to it and described. Without this, photos are only stored.
- **Speech**: name a model that the same endpoint offers under `/audio/transcriptions`. Without it, recordings are kept as voice notes. Each person can also allow the speech recognition of their browser, which may send sound to the maker of the browser.

Set it for the whole server with `LLM_BASE_URL`, `LLM_API_KEY` and `LLM_MODEL`, or per workspace under **Settings**. Keys are stored encrypted with AES-GCM.

To let workspaces use a model on a private address, set `ALLOW_PRIVATE_NETWORK=true`. It is off by default so that users cannot reach your internal network.

## Technology

- Go with the standard library HTTP server, router and templates
- SQLite in WAL mode through a pure Go driver, so there is no CGO and no separate database
- Server-rendered pages with a small amount of plain JavaScript, no front-end build step
- One binary with every template and asset embedded
- PBKDF2 password hashing, cross-origin request protection, content security policy, private-address blocking for outgoing requests

```
main.go              start-up and shutdown
internal/platform    accounts, roles, billing, support, administration, module engine
internal/agent       model client and network safety
internal/qr          QR code encoder
internal/app         capture, cards, taught actions, phones, journal
web                  templates, styles, scripts
```

Run the checks with `go vet ./... && go test ./...`.

## Known limits

- The microphone, the home screen app and use without a connection need HTTPS, which is a rule of the browsers. Typing and photos work without it.
- Captures wait on the phone until the pocket app is open and online. There is no background sending while it is closed, and there are no push messages.
- The browser tests ran in Chrome with a phone-sized window and a simulated microphone. The app was not tried on physical phones or in Safari.
- Speech and image models were tested against a local stand-in server, not a hosted provider.
- Relative times such as "tomorrow at 9" are understood in English only.
- When a member is removed, their phones lose access at once, but their private captures stay in the database. Nobody else can see them in the app.
- Photos can be JPEG or PNG. The pocket app converts other formats where the browser can read them.

- One server process per database. SQLite suits small and medium teams, not multi-server clusters.
- Paid plans last one month and are renewed by a new payment. There is no automatic card renewal.
- The Docker files are provided as a starting point and were not run in the release checks.
- Stripe and email need your own accounts and keys. Test them with your credentials before launch.
- The terms and privacy pages are templates and need legal review.

## License

[MIT](LICENSE)

## Notice

Thimble is an independent project with its own code. It is not affiliated with, endorsed by or connected to Rabbit Inc. "Rabbit R1" is named only to describe what this project is an alternative to.

## Contact

Built and maintained by **Imran Ahmed**. For custom development, installation, integrations or a tailored version of this project:

- Contact: https://imrandev.bd/contact
- Website: https://imrandev.bd
- GitHub: https://github.com/imranbru99
