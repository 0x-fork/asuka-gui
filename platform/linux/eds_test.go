package linux_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/asuka/internal/appbuild"
	"github.com/egoist/asuka/lang/compile"
)

// edsApp drives platform/calendar and platform/contacts against
// Evolution Data Server: a calendar made, a repeating event created, one
// occurrence moved, one deleted, the rest from the fourth on made a
// series of its own, the series deleted, the calendar deleted; a contact
// created, updated, given a picture and deleted; the changes heard. Each
// line says what it found, then the app writes DIR/done.
const edsApp = `
import platform/calendar
import platform/contacts
import platform/host
import platform/fs
import std/time

fn titles(es: [calendar.Event]) -> string = es.map(e => e.title).joined(",")

async fn calendarSteps() throws -> string {
  var log: [string] = ["{try await calendar.request()}"]
  let made = try await calendar.createCalendar("Asuka Test", color: "#ff0000")
  log.push("made:{(try await calendar.calendars()).any(c => c.id == made.id && c.title == "Asuka Test" && c.writable)}")
  let start = time.date(2026, 12, 7, hour: 10)
  let id = try await calendar.create(calendar.Event(calendarId: made.id, title: "Standup", start: start, end: start + 30min,
    recurrence: calendar.Recurrence(frequency: .daily, count: 4), alarms: [10min]))
  let from = start - 1h
  let to = start + 120h
  let es = try await calendar.events(from: from, to: to, calendars: [made.id])
  log.push("created:{es.count()} {titles(es)} same:{es.all(e => e.id == id)} rule:{es[0].recurrence?.count ?? -1} alarms:{es[0].alarms}")
  var second = es[1]
  second.title = "Moved"
  second.start = second.start + 2h
  second.end = second.end + 2h
  try await calendar.update(second, span: .this)
  let moved = try await calendar.events(from: from, to: to, calendars: [made.id])
  log.push("this:{titles(moved)} at:{moved[1].start.hour()} was:{moved[1].occurrence.hour()} rule:{moved[1].recurrence != none}")
  try await calendar.delete(moved[2], span: .this)
  let fewer = try await calendar.events(from: from, to: to, calendars: [made.id])
  log.push("deleted:{titles(fewer)}")
  var last = fewer[2]
  last.title = "Later"
  last.recurrence = calendar.Recurrence(frequency: .daily, count: 1)
  try await calendar.update(last, span: .future)
  let split = try await calendar.events(from: from, to: to, calendars: [made.id])
  log.push("future:{titles(split)} new:{split[2].id != id}")
  let first = try await calendar.event(id)
  log.push("event:{first?.title ?? "none"} {first?.start.day() ?? 0}")
  try await calendar.delete(calendar.Event(id: id))
  log.push("all:{titles(try await calendar.events(from: from, to: to, calendars: [made.id]))}")
  log.push("gone:{try await calendar.event(id) == none}")
  try await calendar.deleteCalendar(made.id)
  log.push("calendar gone:{!(try await calendar.calendars()).any(c => c.id == made.id)}")
  return log.joined(" ")
}

async fn contactSteps() throws -> string {
  var log: [string] = ["{try await contacts.request()}"]
  let id = try await contacts.create(contacts.Contact(givenName: "Ada", familyName: "Lovelace", phones: [contacts.Item(label: "mobile", value: "+44 1")],
    addresses: [contacts.Address(label: "home", street: "12 St James's Sq", city: "London", postalCode: "SW1Y", country: "UK")]))
  var c = (try await contacts.contact(id))!
  log.push("created:{c.name} {c.phones.count()} {c.addresses.map(a => "{a.label} {a.street}, {a.city}").joined(";")}")
  c.middleName = "King"
  c.nickname = "Countess"
  c.emails = [contacts.Item(label: "work", value: "ada@example.com")]
  c.birthday = "1815-12-10"
  try await contacts.update(c)
  let u = (try await contacts.contact(id))!
  log.push("updated:{u.middleName} {u.nickname} {u.emails.count()} {u.phones.count()} {u.birthday}")
  let png = fs.join(["DIR", "ada.png"])
  try fs.write(png, data: host.u8(137).concat("PNG\r\n".bytes()).concat(host.u8(26)).concat("\nfake".bytes()))
  try await contacts.setImage(id, png)
  let path = try await contacts.image(id)
  log.push("image:{(try await contacts.contact(id))!.hasImage} {path.hasSuffix(".png")} {(try fs.read(path)).count()}")
  try await contacts.update(u)
  log.push("kept:{(try await contacts.contact(id))!.hasImage}")
  try await contacts.setImage(id, "")
  log.push("removed:{!(try await contacts.contact(id))!.hasImage} {try await contacts.image(id) == ""}")
  try await contacts.delete(id)
  log.push("gone:{try await contacts.contact(id) == none}")
  do {
    try await contacts.delete(id)
  } catch e {
    log.push(e.message)
  }
  return log.joined(" ")
}

component EDS {
  state cal = "?"
  state book = "?"
  state heard = "?"
  Column {
    Text("calendar: {cal}")
    Text("contacts: {book}")
    Text("changes: {heard}")
  }
  task {
    var n = 0
    for await _ in contacts.changes() {
      n += 1
      heard = "contacts {n}"
    }
  }
  task {
    do {
      cal = try await calendarSteps()
    } catch e {
      cal = "error {e.message}"
    }
    do {
      book = try await contactSteps()
    } catch e {
      book = "error {e.message}"
    }
    try? fs.write(fs.join(["DIR", "done"]), data: "done".bytes())
  }
}

app { EDS() }
`

// TestEDS: platform/calendar and platform/contacts read and written in
// Evolution Data Server (the session's, D-Bus starting it), where the
// system has it.
func TestEDS(t *testing.T) {
	onLinux(t)
	if !hasEDS() {
		t.Skip("no Evolution Data Server (apt install evolution-data-server)")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "app")
	res := compile.Files(map[string][]byte{"app.asuka": []byte(strings.ReplaceAll(edsApp, "DIR", dir))}, &compile.Options{Platform: "linux"})
	if err := res.Err(); err != nil {
		t.Fatalf("the app doesn't compile:\n%v", err)
	}
	if err := appbuild.LinuxExe(target(), appbuild.StripTests(res.Module), nil, exe); err != nil {
		t.Fatal(err)
	}
	d := script(t, dir, exe, "waitfor:"+filepath.Join(dir, "done"), "wait:1s", "snap:done")
	dump := d["done"]
	t.Logf("%s", dump)
	shows(t, dump, "EDS", []string{
		"calendar: full made:true created:4 Standup,Standup,Standup,Standup same:true rule:4 alarms:[10min]" +
			" this:Standup,Moved,Standup,Standup at:12 was:10 rule:true deleted:Standup,Moved,Standup" +
			" future:Standup,Moved,Later new:true event:Standup 7 all:Later gone:true calendar gone:true",
		"contacts: allowed created:Ada Lovelace 1 home 12 St James's Sq, London updated:King Countess 1 1 1815-12-10" +
			" image:true true 12 kept:true removed:true true gone:true contacts: no such contact",
	})
	if !strings.Contains(dump, `"changes: contacts `) {
		t.Errorf("no change heard:\n%s", dump)
	}
}

// hasEDS says whether the system has Evolution Data Server's libraries.
func hasEDS() bool {
	return hasLib("libebook-1.2.so.*", "libebook-contacts-1.2.so.*", "libecal-2.0.so.*", "libedataserver-1.2.so.*", "libical-glib.so.*")
}

// hasLib says whether the system has a library of each soname pattern.
func hasLib(patterns ...string) bool {
	for _, p := range patterns {
		found := false
		for _, d := range []string{"/usr/lib/x86_64-linux-gnu", "/usr/lib/aarch64-linux-gnu", "/usr/lib64", "/usr/lib"} {
			if m, _ := filepath.Glob(filepath.Join(d, p)); len(m) > 0 {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
