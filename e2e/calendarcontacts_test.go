//go:build e2e

package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// platform/calendar and platform/contacts against the system's own
// stores, through examples/services' buttons: a repeating event made, one
// occurrence moved on its own, the series deleted; a contact made,
// edited, deleted. What the app says is checked, and what the system's
// store then holds (what its Calendar and Contacts apps show): iOS's
// databases in the simulator's data, Android's providers through adb.

// storeView reads what the system's stores hold.
type storeView struct {
	events   func() []string // the events' titles (one a row: a series once, a moved occurrence once more)
	contacts func() []string // "given middle family|job title" of each contact named Asuka
}

// statusLine waits for the app's status line that starts with prefix.
func statusLine(t *testing.T, s screen, prefix string) string {
	t.Helper()
	deadline := time.Now().Add(within)
	var got []string
	for time.Now().Before(deadline) {
		got = s.texts()
		for _, l := range got {
			if strings.HasPrefix(l, prefix) {
				return l
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("no status %q; the screen shows %q", prefix, got)
	return ""
}

// storeHolds waits for the store to say what ok wants.
func storeHolds(t *testing.T, what string, read func() []string, ok func([]string) bool) {
	t.Helper()
	deadline := time.Now().Add(within)
	var got []string
	for time.Now().Before(deadline) {
		if got = read(); ok(got) {
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatalf("%s: the store holds %q", what, got)
}

func countOf(xs []string, x string) int {
	n := 0
	for _, s := range xs {
		if s == x {
			n++
		}
	}
	return n
}

func calendarContacts(t *testing.T, s screen, v storeView) {
	// What an earlier run left.
	s.tap("Delete the series")
	statusLine(t, s, "")
	s.tap("Delete the contact")
	statusLine(t, s, "deleted ")

	s.tap("Add a repeating event")
	if got := statusLine(t, s, "added "); !strings.Contains(got, ": 5 occurrences") {
		t.Fatalf("add: %q", got)
	}
	storeHolds(t, "the series", v.events, func(e []string) bool { return countOf(e, "Asuka standup") == 1 })

	s.tap("Move its second occurrence")
	got := statusLine(t, s, "moved: ")
	if strings.Count(got, "Asuka standup (moved)") != 1 || strings.Count(got, "Asuka standup ") != 5 {
		t.Fatalf("move: %q", got)
	}
	storeHolds(t, "the moved occurrence", v.events, func(e []string) bool {
		return countOf(e, "Asuka standup") == 1 && countOf(e, "Asuka standup (moved)") == 1
	})

	s.tap("Delete the series")
	if got := statusLine(t, s, "deleted: "); got != "deleted: 0 occurrences left" {
		t.Fatalf("delete: %q", got)
	}
	storeHolds(t, "the series deleted", v.events, func(e []string) bool {
		return countOf(e, "Asuka standup") == 0 && countOf(e, "Asuka standup (moved)") == 0
	})

	s.tap("Create a contact")
	statusLine(t, s, "created ")
	storeHolds(t, "the contact", v.contacts, func(c []string) bool { return len(c) == 1 && c[0] == "Ada  Asuka|Tester" })
	s.tap("Edit the contact")
	if got := statusLine(t, s, "edited "); !strings.Contains(got, "Engineer, 2 phones, Cupertino, born 1815-12-10") {
		t.Fatalf("edit: %q", got)
	}
	storeHolds(t, "the contact edited", v.contacts, func(c []string) bool { return len(c) == 1 && c[0] == "Ada Lovelace Asuka|Engineer" })
	s.tap("Delete the contact")
	if got := statusLine(t, s, "deleted "); got != "deleted 1 contacts" {
		t.Fatalf("delete contact: %q", got)
	}
	storeHolds(t, "the contact deleted", v.contacts, func(c []string) bool { return len(c) == 0 })
}

func TestCalendarContactsIOS(t *testing.T) {
	s := iosApp(t, "services", "dev.asuka.services")
	for _, svc := range []string{"calendar", "contacts"} {
		run(t, "xcrun", "simctl", "privacy", s.udid, "grant", svc, s.bundle)
	}
	s.relaunch()
	home, _ := os.UserHomeDir()
	lib := filepath.Join(home, "Library/Developer/CoreSimulator/Devices", s.udid, "data/Library")
	query := func(db, q string) []string {
		out, err := exec.Command("sqlite3", "-readonly", filepath.Join(lib, db), q).Output()
		if err != nil {
			return []string{"error: " + err.Error()}
		}
		var rows []string
		for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			if l != "" {
				rows = append(rows, l)
			}
		}
		return rows
	}
	calendarContacts(t, s, storeView{
		events: func() []string {
			return query("Calendar/Calendar.sqlitedb", "SELECT summary FROM CalendarItem WHERE summary LIKE 'Asuka standup%' AND hidden = 0")
		},
		contacts: func() []string {
			return query("AddressBook/AddressBook.sqlitedb", "SELECT ifnull(First,'') || ' ' || ifnull(Middle,'') || ' ' || ifnull(Last,'') || '|' || ifnull(JobTitle,'') FROM ABPerson WHERE Last = 'Asuka'")
		},
	})
}

func TestCalendarContactsAndroid(t *testing.T) {
	s := androidApp(t, "services", "dev.asuka.services")
	for _, p := range []string{"READ_CALENDAR", "WRITE_CALENDAR", "READ_CONTACTS", "WRITE_CONTACTS"} {
		s.adb("shell", "pm", "grant", s.pkg, "android.permission."+p)
	}
	// adb shell joins its arguments into the device shell's command line:
	// each is quoted for it (a where clause's spaces, quotes, parentheses).
	quoted := func(args ...string) []string {
		q := make([]string, len(args))
		for i, a := range args {
			q[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
		return q
	}
	content := func(args ...string) []string {
		out, err := s.adb(append([]string{"shell", "content", "query"}, quoted(args...)...)...)
		if err != nil {
			return []string{"error: " + err.Error()}
		}
		var rows []string
		for _, l := range strings.Split(out, "\n") {
			if i := strings.Index(l, "title="); i >= 0 {
				rows = append(rows, strings.TrimSpace(l[i+len("title="):]))
			} else if i := strings.Index(l, "display_name="); i >= 0 {
				rows = append(rows, strings.TrimSpace(l[i+len("display_name="):]))
			}
		}
		return rows
	}
	calendarContacts(t, s, storeView{
		events: func() []string {
			return content("--uri", "content://com.android.calendar/events", "--projection", "title",
				"--where", "title LIKE 'Asuka standup%' AND deleted = 0 AND (eventStatus IS NULL OR eventStatus != 2)")
		},
		contacts: func() []string {
			// The name rows' parts and the organization's title, by contact.
			names := content("--uri", "content://com.android.contacts/contacts", "--projection", "display_name", "--where", "display_name LIKE 'Ada%Asuka'")
			var out []string
			for _, n := range names {
				parts := strings.Fields(n)
				middle := ""
				if len(parts) == 3 {
					middle = parts[1]
				}
				job, _ := s.adb(append([]string{"shell", "content", "query"}, quoted("--uri", "content://com.android.contacts/data", "--projection", "data4",
					"--where", "mimetype = 'vnd.android.cursor.item/organization' AND display_name = '"+n+"'")...)...)
				title := ""
				if i := strings.Index(job, "data4="); i >= 0 {
					title = strings.TrimSpace(job[i+len("data4="):])
				}
				out = append(out, "Ada "+middle+" Asuka|"+title)
			}
			return out
		},
	})
}
