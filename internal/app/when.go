package app

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // time zones also work where the system has none
)

var (
	inRe    = regexp.MustCompile(`(?i)\bin (\d{1,3}|an?|half an) (minute|min|hour|day|week)s?\b`)
	dayRe   = regexp.MustCompile(`(?i)\b(?:on |next )?(today|tonight|tomorrow|monday|tuesday|wednesday|thursday|friday|saturday|sunday)\b`)
	dateRe  = regexp.MustCompile(`(?i)\bon (?:(\d{1,2})(?:st|nd|rd|th)? (jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*|(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]* (\d{1,2})(?:st|nd|rd|th)?)\b`)
	clockRe = regexp.MustCompile(`(?i)\bat (noon|midnight|(\d{1,2})(?:[:.](\d{2}))?(?: ?(am|pm))?)\b|\b(\d{1,2})(?::(\d{2}))? ?(am|pm)\b`)
	spaceRe = regexp.MustCompile(`\s+`)
)

const months = "jan feb mar apr may jun jul aug sep oct nov dec"

// When takes a time such as "tomorrow at 9" out of a sentence. A day without a time means nine o'clock.
func When(s string, now time.Time) (string, time.Time, bool) {
	drop := func(loc []int) { s = s[:loc[0]] + " " + s[loc[1]:] }
	tidy := func() string {
		return strings.TrimSpace(strings.Trim(spaceRe.ReplaceAllString(s, " "), " ,;"))
	}
	if m := inRe.FindStringSubmatchIndex(s); m != nil {
		n, unit := 1, strings.ToLower(s[m[4]:m[5]])
		num := strings.ToLower(s[m[2]:m[3]])
		if v, err := strconv.Atoi(num); err == nil {
			n = v
		}
		t := now
		switch {
		case unit == "day":
			t = now.AddDate(0, 0, n)
		case unit == "week":
			t = now.AddDate(0, 0, 7*n)
		case unit == "hour" && num == "half an":
			t = now.Add(30 * time.Minute)
		case unit == "hour":
			t = now.Add(time.Duration(n) * time.Hour)
		default:
			t = now.Add(time.Duration(n) * time.Minute)
		}
		drop(m[:2])
		return tidy(), t.Truncate(time.Minute), true
	}
	day, hour, minute, found, dated := now, 9, 0, false, false
	if m := dayRe.FindStringSubmatchIndex(s); m != nil {
		word := strings.ToLower(s[m[2]:m[3]])
		found, dated = true, true
		switch word {
		case "today":
			hour = min(now.Hour()+1, 23)
		case "tonight":
			hour = 20
		case "tomorrow":
			day = now.AddDate(0, 0, 1)
		default:
			for day = now.AddDate(0, 0, 1); strings.ToLower(day.Weekday().String()) != word; {
				day = day.AddDate(0, 0, 1)
			}
		}
		drop(m[:2])
	} else if m := dateRe.FindStringSubmatchIndex(s); m != nil {
		get := func(i int) string {
			if m[2*i] < 0 {
				return ""
			}
			return strings.ToLower(s[m[2*i]:m[2*i+1]])
		}
		n, _ := strconv.Atoi(get(1) + get(4))
		mon := time.Month(strings.Index(months, get(2)+get(3))/4 + 1)
		day = time.Date(now.Year(), mon, n, 0, 0, 0, 0, now.Location())
		if day.Month() == mon && n > 0 {
			if day.AddDate(0, 0, 1).Before(now) {
				day = day.AddDate(1, 0, 0)
			}
			found, dated = true, true
			drop(m[:2])
		} else {
			day = now
		}
	}
	if m := clockRe.FindStringSubmatchIndex(s); m != nil {
		get := func(i int) string {
			if m[2*i] < 0 {
				return ""
			}
			return strings.ToLower(s[m[2*i]:m[2*i+1]])
		}
		h, _ := strconv.Atoi(get(2) + get(5))
		mi, _ := strconv.Atoi(get(3) + get(6))
		switch half := get(4) + get(7); {
		case get(1) == "noon":
			h = 12
		case get(1) == "midnight":
			h, mi = 23, 59
		case half == "pm" && h < 12:
			h += 12
		case half == "am" && h == 12:
			h = 0
		}
		if h < 24 && mi < 60 {
			hour, minute, found = h, mi, true
			drop(m[:2])
		}
	}
	if !found {
		return strings.TrimSpace(s), time.Time{}, false
	}
	t := time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, now.Location())
	if !dated && !t.After(now) {
		t = t.AddDate(0, 0, 1)
	}
	return tidy(), t, true
}

func zone(names ...string) *time.Location {
	for _, n := range names {
		if n == "" || n == "UTC" || n == "Local" {
			continue
		}
		if l, err := time.LoadLocation(n); err == nil {
			return l
		}
	}
	return time.UTC
}

// say writes a time the way a person would.
func say(unix int64, loc *time.Location) string {
	if unix == 0 {
		return ""
	}
	t, now := time.Unix(unix, 0).In(loc), time.Now().In(loc)
	switch t.Format("2006-01-02") {
	case now.Format("2006-01-02"):
		return "today, " + t.Format("15:04")
	case now.AddDate(0, 0, 1).Format("2006-01-02"):
		return "tomorrow, " + t.Format("15:04")
	case now.AddDate(0, 0, -1).Format("2006-01-02"):
		return "yesterday, " + t.Format("15:04")
	}
	if t.Year() != now.Year() {
		return t.Format("2 Jan 2006, 15:04")
	}
	return t.Format("Mon 2 Jan, 15:04")
}
