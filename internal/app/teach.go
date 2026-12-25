package app

import (
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/imranbru99/rabbit-r1-alternative-source-code/internal/platform"
)

// A sentence such as "log {hours} hours on {project}" is what a person says to start an action.
// The words in braces are blanks: they change every time.

var (
	blankRe = regexp.MustCompile(`\{([a-z][a-z0-9_]{0,23})\}`)
	fixedRe = regexp.MustCompile(`\{[a-z][a-z0-9_]{0,23}\}|\{key:[^{}\n]{1,60}\}`)
	keyRe   = regexp.MustCompile(`\{key:([^{}\n]{1,60})\}`)
)

func blanks(sentence string) []string {
	out := []string{}
	for _, m := range blankRe.FindAllStringSubmatch(sentence, -1) {
		out = append(out, m[1])
	}
	return out
}

// compile turns a sentence into an expression that matches it as a whole.
func compile(sentence string) (*regexp.Regexp, error) {
	sentence = strings.TrimSpace(sentence)
	names := blanks(sentence)
	rest := blankRe.ReplaceAllString(sentence, "\x00")
	if strings.ContainsAny(rest, "{}") {
		return nil, platform.UserError("A blank looks like {project}: small letters, digits and _ in braces.")
	}
	if len([]rune(sentence)) > 200 || len(names) > 6 {
		return nil, platform.UserError("Use at most 200 characters and 6 blanks in a sentence.")
	}
	for i, n := range names {
		if slices.Contains(names[:i], n) {
			return nil, platform.UserError("The blank {" + n + "} appears twice. Give each blank its own name.")
		}
	}
	letters := 0
	for _, r := range rest {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	if letters < 2 {
		return nil, platform.UserError("A sentence needs at least one fixed word besides the blanks.")
	}
	parts := strings.Split(rest, "\x00")
	for _, p := range parts[1:max(1, len(parts)-1)] {
		if strings.TrimSpace(p) == "" {
			return nil, platform.UserError("Put a word between two blanks, so that it is clear where one ends.")
		}
	}
	var b strings.Builder
	b.WriteString(`(?is)^`)
	for i, p := range parts {
		words := strings.Fields(p)
		for j, w := range words {
			words[j] = regexp.QuoteMeta(w)
		}
		lit := strings.Join(words, `\s+`)
		if i > 0 && strings.HasPrefix(p, " ") {
			lit = `\s+` + lit
		}
		if i < len(parts)-1 && strings.HasSuffix(p, " ") && strings.TrimSpace(p) != "" {
			lit += `\s+`
		}
		b.WriteString(lit)
		if i < len(parts)-1 {
			b.WriteString(`(.+?)`)
		}
	}
	b.WriteString(`\s*$`)
	return regexp.Compile(b.String())
}

// match returns the values of the blanks when text is this sentence.
func match(sentence, text string) (map[string]string, bool) {
	re, err := compile(sentence)
	if err != nil {
		return nil, false
	}
	m := re.FindStringSubmatch(strings.TrimRight(strings.TrimSpace(text), ".!?"))
	if m == nil {
		return nil, false
	}
	out := map[string]string{}
	for i, n := range blanks(sentence) {
		out[n] = strings.TrimSpace(m[i+1])
	}
	return out, true
}

// weight prefers the sentence with more fixed words when several match.
func weight(sentence string) int { return len(blankRe.ReplaceAllString(sentence, "")) }

// Step is one thing an action does.
type Step struct {
	Kind   string `json:"kind"` // request, keep, say
	Method string `json:"method,omitempty"`
	URL    string `json:"url,omitempty"`
	Head   string `json:"head,omitempty"`
	Body   string `json:"body,omitempty"`
	Save   string `json:"save,omitempty"` // blank that receives a part of the reply
	Path   string `json:"path,omitempty"` // where that part is, such as items.0.name
	Text   string `json:"text,omitempty"`
	Task   bool   `json:"task,omitempty"`
	Ask    bool   `json:"ask,omitempty"` // confirm although it only reads
}

// Effect reports whether the step can change something outside the journal.
func (s Step) Effect() bool { return s.Kind == "request" && (s.Method != "GET" || s.Ask) }

var (
	originRe = regexp.MustCompile(`^(https?://[^/?#]+)(.*)$`)
	methods  = []string{"GET", "POST", "PUT", "PATCH", "DELETE"}
	headRe   = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]+$")
)

// check reports mistakes in a step before it is stored.
func (s *Step) check() error {
	switch s.Kind {
	case "keep", "say":
		if s.Text = strings.TrimSpace(s.Text); s.Text == "" {
			return platform.UserError("Write the text of this step.")
		}
		if len(s.Text) > 4000 {
			return platform.UserError("The text of a step can have 4,000 characters.")
		}
		*s = Step{Kind: s.Kind, Text: s.Text, Task: s.Task && s.Kind == "keep"}
		return nil
	case "request":
	default:
		return platform.UserError("Choose what the step does.")
	}
	s.Text, s.Task = "", false
	if !slices.Contains(methods, s.Method) {
		return platform.UserError("Choose GET, POST, PUT, PATCH or DELETE.")
	}
	m := originRe.FindStringSubmatch(s.URL)
	if m == nil || strings.ContainsAny(s.URL, " \t\r\n") {
		return platform.UserError("The address must start with http:// or https:// and contain no spaces.")
	}
	if strings.ContainsAny(m[1], "{}@\\") {
		return platform.UserError("The host name must be fixed. Blanks can be used after it.")
	}
	if u, err := url.Parse(m[1]); err != nil || u.Hostname() == "" {
		return platform.UserError("The address is not valid.")
	}
	if len(s.URL) > 2000 || len(s.Head) > 4000 || len(s.Body) > 20000 {
		return platform.UserError("This request is too long.")
	}
	for _, h := range lines(s.Head) {
		k, _, ok := strings.Cut(h, ":")
		if !ok || !headRe.MatchString(k) {
			return platform.UserError("Write each header as Name: value on its own line.")
		}
		if k = strings.ToLower(k); k == "host" || k == "content-length" || k == "transfer-encoding" || k == "connection" {
			return platform.UserError("The header " + k + " is set automatically.")
		}
	}
	if s.Save != "" && !blankRe.MatchString("{"+s.Save+"}") {
		return platform.UserError("The name for the reply uses small letters, digits and _.")
	}
	if s.Method == "GET" && s.Body != "" {
		return platform.UserError("A GET request has no body.")
	}
	return nil
}

func lines(s string) []string {
	out := []string{}
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r", ""), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// Request is a step with every blank filled in.
type Request struct{ Method, URL, Head, Body string }

// fill puts the values into a request, each one escaped for the place where it stands.
func (s Step) fill(vals map[string]string) (Request, error) {
	r := Request{Method: s.Method}
	m := originRe.FindStringSubmatch(s.URL)
	if m == nil {
		return r, platform.UserError("The address is not valid.")
	}
	path, rest := m[2], ""
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path, rest = path[:i], path[i:]
	}
	bad := ""
	put := func(t string, f func(string) string) string {
		return blankRe.ReplaceAllStringFunc(t, func(b string) string {
			if v, ok := vals[b[1:len(b)-1]]; ok {
				return f(v)
			}
			return b
		})
	}
	r.URL = m[1] + put(path, func(v string) string {
		if v == "." || v == ".." {
			bad = "“" + v + "” cannot be part of an address."
		}
		return url.PathEscape(v)
	}) + put(rest, url.QueryEscape)
	r.Head = put(s.Head, func(v string) string {
		if strings.ContainsFunc(v, unicode.IsControl) {
			bad = "A header value cannot contain a line break."
		}
		return v
	})
	switch t := strings.TrimSpace(s.Body); {
	case strings.Contains(strings.ToLower(s.Head), "x-www-form-urlencoded"):
		r.Body = put(s.Body, url.QueryEscape)
	case strings.HasPrefix(t, "{") || strings.HasPrefix(t, "["):
		r.Body = fillJSON(s.Body, vals)
	default:
		r.Body = put(s.Body, func(v string) string { return v })
	}
	if bad != "" {
		return r, platform.UserError(bad)
	}
	return r, nil
}

// fillJSON keeps a value inside its place: text stays text, and only real numbers and booleans go in without quotes.
func fillJSON(body string, vals map[string]string) string {
	var b strings.Builder
	inside := false
	for i := 0; i < len(body); i++ {
		switch c := body[i]; {
		case inside && c == '\\' && i+1 < len(body):
			b.WriteString(body[i : i+2])
			i++
			continue
		case c == '"':
			inside = !inside
		case c == '{':
			if loc := blankRe.FindStringSubmatchIndex(body[i:]); loc != nil && loc[0] == 0 {
				if v, ok := vals[body[i+loc[2]:i+loc[3]]]; ok {
					q := quoted(v)
					var x any
					plain := json.Unmarshal([]byte(v), &x) == nil
					switch x.(type) {
					case float64, bool, nil:
					default:
						plain = false
					}
					switch {
					case inside:
						b.WriteString(q[1 : len(q)-1])
					case plain:
						b.WriteString(strings.TrimSpace(v))
					default:
						b.WriteString(q)
					}
					i += loc[1] - 1
					continue
				}
			}
		}
		b.WriteByte(body[i])
	}
	return b.String()
}

// quoted writes a JSON string the way a person would, with & and < left as they are.
func quoted(v string) string {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v)
	return strings.TrimSpace(b.String())
}

// fillText fills a text that is only shown.
func fillText(t string, vals map[string]string) string {
	return blankRe.ReplaceAllStringFunc(t, func(b string) string {
		if v, ok := vals[b[1:len(b)-1]]; ok {
			return v
		}
		return b
	})
}

// learn marks the values of the example sentence inside an example request.
func learn(s Step, vals map[string]string) Step {
	names := []string{}
	for n, v := range vals {
		if v != "" {
			names = append(names, n)
		}
	}
	slices.SortFunc(names, func(a, b string) int {
		if d := len(vals[b]) - len(vals[a]); d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	swap := func(t string) string {
		for _, n := range names {
			for _, v := range []string{vals[n], url.PathEscape(vals[n]), url.QueryEscape(vals[n])} {
				t = whole(t, v, "{"+n+"}")
			}
		}
		return t
	}
	if m := originRe.FindStringSubmatch(s.URL); m != nil {
		s.URL = m[1] + swap(m[2])
	}
	s.Body = swap(s.Body)
	return s
}

// whole replaces v where it is not part of a longer word or an existing blank.
func whole(t, v, by string) string {
	if v == "" {
		return t
	}
	var b strings.Builder
	last := 0
	for _, m := range fixedRe.FindAllStringIndex(t, -1) {
		b.WriteString(swapWord(t[last:m[0]], v, by) + t[m[0]:m[1]])
		last = m[1]
	}
	return b.String() + swapWord(t[last:], v, by)
}

func swapWord(t, v, by string) string {
	var b strings.Builder
	word := func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
	}
	for i := 0; ; {
		j := strings.Index(t[i:], v)
		if j < 0 {
			b.WriteString(t[i:])
			return b.String()
		}
		at := i + j
		before, _ := utf8.DecodeLastRuneInString(t[:at])
		after, _ := utf8.DecodeRuneInString(t[at+len(v):])
		b.WriteString(t[i:at])
		// a decimal such as 3.5 is not the number 3
		dot := (after == '.' || after == ',') && len(t) > at+len(v)+1 && unicode.IsDigit(rune(t[at+len(v)+1])) && unicode.IsDigit(rune(v[len(v)-1]))
		if (at > 0 && word(before)) || (at+len(v) < len(t) && word(after)) || dot {
			b.WriteString(v)
		} else {
			b.WriteString(by)
		}
		i = at + len(v)
	}
}

// curl reads the command that developer tools and API documentation offer to copy.
func curl(cmd string) (Step, error) {
	s := Step{Kind: "request"}
	words, err := shell(cmd)
	if err != nil {
		return s, err
	}
	if len(words) < 2 || words[0] != "curl" {
		return s, platform.UserError("Paste a command that starts with curl.")
	}
	data, heads, get := []string{}, []string{}, false
	for i := 1; i < len(words); i++ {
		w := words[i]
		next := func() string {
			if i+1 < len(words) {
				i++
				return words[i]
			}
			return ""
		}
		if len(w) > 2 && w[0] == '-' && w[1] != '-' && strings.ContainsRune("XHdu", rune(w[1])) {
			words = slices.Insert(words, i+1, w[2:])
			w = w[:2]
		}
		if k, v, ok := strings.Cut(w, "="); ok && strings.HasPrefix(w, "--") {
			words = slices.Insert(words, i+1, v)
			w = k
		}
		switch w {
		case "-X", "--request":
			s.Method = strings.ToUpper(next())
		case "-H", "--header":
			heads = append(heads, next())
		case "-d", "--data", "--data-raw", "--data-ascii", "--data-binary", "--data-urlencode", "--json":
			v := next()
			if strings.HasPrefix(v, "@") {
				return s, platform.UserError("The command reads a file. Paste the content of the file instead.")
			}
			if data = append(data, v); w == "--json" {
				heads = append(heads, "Content-Type: application/json")
			}
		case "-G", "--get":
			get = true
		case "--url":
			s.URL = next()
		case "-L", "--location", "-s", "--silent", "-S", "--show-error", "-i", "--include", "-v", "--verbose", "-f", "--fail", "--compressed", "-sS", "-sSL", "-fsSL":
		case "-o", "--output", "-m", "--max-time", "-A", "--user-agent", "-e", "--referer", "--connect-timeout":
			next()
		default:
			if strings.HasPrefix(w, "-") {
				return s, platform.UserError("The option " + platform.Trunc(30, w) + " is not supported. Fill in the request by hand.")
			}
			s.URL = w
		}
	}
	if s.URL != "" && !strings.Contains(s.URL, "://") {
		s.URL = "https://" + s.URL
	}
	s.Body = strings.Join(data, "&")
	if get {
		sep := "?"
		if strings.Contains(s.URL, "?") {
			sep = "&"
		}
		if s.Body != "" {
			s.URL += sep + s.Body
		}
		s.Body = ""
	}
	if s.Method == "" {
		s.Method = "GET"
		if s.Body != "" {
			s.Method = "POST"
		}
	}
	typed := false
	for _, h := range heads {
		typed = typed || strings.HasPrefix(strings.ToLower(h), "content-type")
	}
	if s.Body != "" && !typed {
		heads = append(heads, "Content-Type: application/x-www-form-urlencoded")
	}
	s.Head = strings.Join(heads, "\n")
	return s, s.check()
}

func shell(s string) ([]string, error) {
	out, cur, open, quote := []string{}, strings.Builder{}, false, rune(0)
	rs := []rune(strings.NewReplacer("\\\r\n", " ", "\\\n", " ").Replace(strings.TrimSpace(s)))
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case quote == '\'' && r != '\'', quote == '"' && r != '"' && r != '\\':
			cur.WriteRune(r)
		case quote != 0 && r == quote:
			quote = 0
		case r == '\\' && i+1 < len(rs):
			i++
			if quote == '"' && !strings.ContainsRune("\"\\$`", rs[i]) {
				cur.WriteRune('\\')
			}
			cur.WriteRune(rs[i])
			open = true
		case r == '\'' || r == '"':
			quote, open = r, true
		case unicode.IsSpace(r):
			if open {
				out = append(out, cur.String())
				cur.Reset()
				open = false
			}
		default:
			cur.WriteRune(r)
			open = true
		}
	}
	if quote != 0 {
		return nil, platform.UserError("A quotation mark in the command is not closed.")
	}
	if open {
		out = append(out, cur.String())
	}
	return out, nil
}

// pick reads one part of a JSON reply. An empty path returns the whole reply.
func pick(reply, path string) (string, bool) {
	if path = strings.TrimSpace(path); path == "" {
		return strings.TrimSpace(reply), true
	}
	d := json.NewDecoder(strings.NewReader(reply))
	d.UseNumber()
	var x any
	if d.Decode(&x) != nil {
		return "", false
	}
	for _, p := range strings.Split(path, ".") {
		switch v := x.(type) {
		case map[string]any:
			n, ok := v[p]
			if !ok {
				return "", false
			}
			x = n
		case []any:
			i, err := strconv.Atoi(p)
			if err != nil || i < 0 || i >= len(v) {
				return "", false
			}
			x = v[i]
		default:
			return "", false
		}
	}
	switch v := x.(type) {
	case string:
		return v, true
	case json.Number:
		return v.String(), true
	}
	b, _ := json.Marshal(x)
	return string(b), true
}
