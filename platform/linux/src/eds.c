// eds.c: platform/contacts and platform/calendar with Evolution Data Server
// (EDS), the store GNOME's apps share (GNOME Contacts and Calendar,
// Evolution, the online accounts' address books and calendars): the
// module's methods as macOS's.
//
// EDS asks nothing (a desktop app reads what the user's session does), so
// access is full when it has an address book (contacts) or a calendar
// (calendars), else it's as without EDS (system.c: contacts denied,
// calendars write only, adding opens a file, reading and writing fail
// "not allowed").
//
// Contacts: "list" reads every enabled address book's contacts (vCards),
// sorted by name; "contact" one by its UID, from whichever book has it;
// "pick" is a dialog over the window listing them with a search field (as
// AppKit's picker); "add" asks with an alert (the contact's name, phones
// and emails) and saves it in the default address book, as "create" does
// without asking. "update" replaces a contact's names, organization,
// title, phones, emails, addresses, birthday and note with the JSON's,
// keeping the rest of its vCard (its PHOTO, its other properties);
// "delete" removes it. "image" writes its PHOTO (inline, or the file its
// URI names) to the app's caches; "setImage" makes a file's bytes its
// inline PHOTO, or takes it away.
//
// Calendars: "calendars" are the enabled calendars (their color, account,
// whether they're writable), "events" each occurrence in the range (EDS
// expands repeating ones: each with its series' RRULE, its RECURRENCE-ID
// its occurrence), "event" one's master component. "add" asks with an
// alert (the title, the dates, the place) and saves the event in its
// calendar, or the default, as "create" does without asking. A repeating
// event's times are written in the device's zone (its VTIMEZONE added to
// the calendar), so it keeps its wall clock across daylight saving.
// "update" and "delete" take a span: "all" changes the master (moved by
// as much as the event's start moved from its occurrence), "this" the
// occurrence (a detached instance, EDS's E_CAL_OBJ_MOD_THIS: its
// RECURRENCE-ID), "future" cuts the series before the occurrence
// (E_CAL_OBJ_MOD_THIS_AND_FUTURE) and, for an update, saves the rest as a
// series of its own. "createCalendar" adds a local calendar (an ESource on
// "local-stub"), "deleteCalendar" removes one EDS lets be removed.
//
// "nextChange" (each module's) answers once something changed: each
// enabled source's client view (made the first time someone waits) and
// the registry's sources coming and going; what comes while nobody waits
// is one change. "stop" ("nextChange") fails the waiting one with
// "stopped". Without EDS nothing changes: it waits till stop.
//
// EDS's libraries are opened the first time (each optional); its calls
// block, so they run on a thread of their own, one at a time.
#include "host.h"

#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

void lx_contacts_request(ak_span args, reply *r);
void lx_contacts_list(ak_span args, reply *r);
void lx_contacts_pick(ak_span args, reply *r);
void lx_contacts_add(ak_span args, reply *r);
void lx_calendar_request(ak_span args, reply *r);
void lx_calendar_not_allowed(ak_span args, reply *r);
void lx_calendar_add(ak_span args, reply *r);
void lx_vcard(ak_buf *b, const dsk_json *c);
void lx_vcard_props(ak_buf *b, const dsk_json *c);
void lx_vevent(ak_buf *b, const char *uid, const dsk_json *e, const char *tzid);
void lx_vevent_props(ak_buf *b, const dsk_json *e, int64_t start, int64_t end, const char *tzid, bool rule);

#define BOOKS "Address Book"
#define CALENDARS "Calendar"

// EDS's ECalObjModType.
enum { MOD_THIS = 1 << 0, MOD_THIS_AND_FUTURE = 1 << 2, MOD_ALL = 0x07 };

static pthread_mutex_t mu = PTHREAD_MUTEX_INITIALIZER;  // one call at a time
static ESourceRegistry *reg;
static GHashTable *books, *cals;  // connected clients, by source UID

// ---- Loading (main thread) ----

static int loaded_book, loaded_cal;  // 0 not tried, 1 there, -1 not

static bool load_book(void) {
	if (!loaded_book) loaded_book = lx_lib_load(ASUKA_LIB_EDS) && lx_lib_load(ASUKA_LIB_EBOOKC) && lx_lib_load(ASUKA_LIB_EBOOK) && e_source_registry_new_sync && e_book_client_connect_sync && e_contact_new_from_vcard ? 1 : -1;
	return loaded_book > 0;
}

static bool load_cal(void) {
	if (!loaded_cal) loaded_cal = lx_lib_load(ASUKA_LIB_EDS) && lx_lib_load(ASUKA_LIB_ICAL) && lx_lib_load(ASUKA_LIB_ECAL) && e_source_registry_new_sync && e_cal_client_connect_sync && i_cal_component_new_from_string ? 1 : -1;
	return loaded_cal > 0;
}

// ---- EDS's calls (its thread, mu held) ----

static char *error_of(GError *e, const char *fallback) {
	char *s = g_strdup(e && e->message ? e->message : fallback);
	if (e) g_error_free(e);
	return s;
}

static ESourceRegistry *registry(char **err) {
	if (reg) return reg;
	GError *e = NULL;
	reg = e_source_registry_new_sync(NULL, &e);
	if (!reg) *err = error_of(e, "no evolution-data-server registry");
	return reg;
}

// A source: an address book or a calendar.
typedef struct {
	char *uid, *name, *account, *color;
	bool def;
} source_t;

typedef AK_VEC(source_t) sources;

static void sources_free(sources *s) {
	for (uint32_t i = 0; i < s->len; i++) {
		g_free(s->data[i].uid);
		g_free(s->data[i].name);
		g_free(s->data[i].account);
		g_free(s->data[i].color);
	}
	ak_vec_free(s);
}

// list_sources are the enabled sources of an extension (BOOKS,
// CALENDARS).
static bool list_sources(const char *ext, sources *out, char **err) {
	ESourceRegistry *r = registry(err);
	if (!r) return false;
	ESource *def = !strcmp(ext, BOOKS) ? e_source_registry_ref_default_address_book(r) : e_source_registry_ref_default_calendar(r);
	char *def_uid = def ? g_strdup(e_source_get_uid(def)) : NULL;
	if (def) g_object_unref(def);
	GList *list = e_source_registry_list_enabled(r, ext);
	for (GList *l = list; l; l = l->next) {
		ESource *src = l->data;
		source_t s = {g_strdup(e_source_get_uid(src)), g_strdup(e_source_get_display_name(src)), NULL, NULL, false};
		s.def = def_uid && !strcmp(s.uid, def_uid);
		const char *parent = e_source_get_parent(src);
		if (parent && *parent) {
			ESource *ps = e_source_registry_ref_source(r, parent);
			if (ps) {
				s.account = g_strdup(e_source_get_display_name(ps));
				g_object_unref(ps);
			}
		}
		if (!strcmp(ext, CALENDARS)) {
			ESourceExtension *x = e_source_get_extension(src, ext);
			if (x) s.color = g_ascii_strdown(S(e_source_selectable_get_color(x)), -1);
		}
		ak_vec_push(out, s);
		g_object_unref(src);
	}
	g_list_free(list);
	g_free(def_uid);
	return true;
}

// client is a connected client of a source (cached); uid NULL or "" is
// the default source.
static EClient *client(const char *uid, bool book, char **err) {
	ESourceRegistry *r = registry(err);
	if (!r) return NULL;
	ESource *src;
	if (str_empty(uid)) {
		src = book ? e_source_registry_ref_default_address_book(r) : e_source_registry_ref_default_calendar(r);
		if (!src) {
			*err = g_strdup(book ? "no default address book" : "no default calendar");
			return NULL;
		}
	} else {
		src = e_source_registry_ref_source(r, uid);
		if (!src) {
			*err = g_strdup_printf("no %s \"%s\"", book ? "address book" : "calendar", uid);
			return NULL;
		}
	}
	const char *id = e_source_get_uid(src);
	GHashTable **cache = book ? &books : &cals;
	if (!*cache) *cache = g_hash_table_new_full(g_str_hash, g_str_equal, g_free, g_object_unref);
	EClient *c = g_hash_table_lookup(*cache, id);
	if (!c) {
		GError *e = NULL;
		c = book ? (EClient *)e_book_client_connect_sync(src, 30, NULL, &e) : (EClient *)e_cal_client_connect_sync(src, 0 /* events */, 30, NULL, &e);
		if (!c)
			*err = error_of(e, "couldn't open it");
		else
			g_hash_table_insert(*cache, g_strdup(id), c);
	}
	g_object_unref(src);
	return c;
}

// ---- vCards and iCalendar ----

// A vCard's or iCalendar's property: its name (upper case, no group), its
// TYPE values (a bare parameter is one), its raw value.
typedef struct {
	char name[64];
	char types[256];  // upper case, ';' between
	char params[512];  // as written: ";CN=Ana;ROLE=CHAIR" ("" for none)
	const char *raw;
} vprop;

// next_prop reads the next of the lines (unfolded, NUL-ended), the name
// and parameters ending at the first ':' outside quotes: false at the end.
static bool next_prop(char **at, vprop *p) {
	while (**at) {
		char *line = *at, *end = strchr(line, '\n');
		*at = end ? end + 1 : line + strlen(line);
		if (end) *end = 0;
		bool quoted = false;
		char *colon = NULL;
		for (char *c = line; *c; c++) {
			if (*c == '"') quoted = !quoted;
			if (*c == ':' && !quoted) {
				colon = c;
				break;
			}
		}
		if (!colon) continue;
		*colon = 0;
		p->raw = colon + 1;
		p->types[0] = 0;
		char *semi = strchr(line, ';');
		snprintf(p->params, sizeof p->params, "%s", semi ? semi : "");
		if (semi) *semi = 0;
		char *dot = strrchr(line, '.');
		snprintf(p->name, sizeof p->name, "%s", dot ? dot + 1 : line);
		for (char *c = p->name; *c; c++) *c = (char)g_ascii_toupper(*c);
		for (char *kv = semi ? semi + 1 : NULL; kv;) {
			char *next = strchr(kv, ';');
			if (next) *next++ = 0;
			char *eq = strchr(kv, '=');
			const char *v = kv;
			if (eq) {
				*eq = 0;
				v = g_ascii_strcasecmp(kv, "TYPE") ? NULL : eq + 1;
			}
			if (v) {
				size_t k = strlen(p->types);
				snprintf(p->types + k, sizeof p->types - k, "%s%s;", k ? "" : ";", v);
			}
			kv = next;
		}
		for (char *c = p->types; *c; c++) *c = *c == ',' || *c == '"' ? (*c == ',' ? ';' : ' ') : (char)g_ascii_toupper(*c);
		return true;
	}
	return false;
}

// unfold is s with its folded lines joined and CRLFs made LFs (malloc'd).
static char *unfold(const char *s) {
	ak_buf b = {0};
	for (; *s; s++) {
		if (*s == '\r' && s[1] == '\n') continue;
		if (*s == '\n' && (s[1] == ' ' || s[1] == '\t')) {
			s++;
			continue;
		}
		ak_buf_u8(&b, (uint8_t)*s);
	}
	char *out = str_dup(ak_strn((const char *)b.data, b.len));
	ak_buf_free(&b);
	return out;
}

// text is a text value, unescaped (malloc'd); stop ends it at an
// unescaped ';' (a structured value's components) and says where.
static char *text(const char *raw, const char **stop) {
	ak_buf b = {0};
	const char *s = raw;
	for (; *s; s++) {
		if (stop && *s == ';') break;
		if (*s == '\\' && s[1]) {
			s++;
			ak_buf_u8(&b, *s == 'n' || *s == 'N' ? '\n' : (uint8_t)*s);
			continue;
		}
		ak_buf_u8(&b, (uint8_t)*s);
	}
	if (stop) *stop = *s == ';' ? s + 1 : NULL;
	char *out = str_dup(ak_strn((const char *)b.data, b.len));
	ak_buf_free(&b);
	return out;
}

static bool has_type(const vprop *p, const char *t) {
	char want[64];
	snprintf(want, sizeof want, ";%s;", t);
	return strstr(p->types, want) != NULL;
}

// label is a phone's or an email's label, of its TYPEs: the label
// platform/contacts has on the other platforms ("mobile", "home"...).
static const char *label(const vprop *p) {
	if (has_type(p, "CELL")) return "mobile";
	if (has_type(p, "FAX") && has_type(p, "HOME")) return "home fax";
	if (has_type(p, "FAX") && has_type(p, "WORK")) return "work fax";
	if (has_type(p, "FAX")) return "fax";
	if (has_type(p, "PAGER")) return "pager";
	if (has_type(p, "IPHONE")) return "iPhone";
	if (has_type(p, "MAIN")) return "main";
	if (has_type(p, "HOME")) return "home";
	if (has_type(p, "WORK")) return "work";
	if (has_type(p, "OTHER")) return "other";
	return "";
}

// birthday is a BDAY as platform/contacts has it: YYYY-MM-DD, or --MM-DD
// without a year; "" if it's not a date.
static void birthday(const char *s, char out[16]) {
	char d[16] = "";
	size_t n = 0;
	bool no_year = s[0] == '-' && s[1] == '-';
	for (const char *p = s; *p && *p != 'T' && n < sizeof d - 1; p++)
		if (*p != '-' && *p != ' ') d[n++] = *p;
	d[n] = 0;
	out[0] = 0;
	if (no_year && n == 4)
		snprintf(out, 16, "--%.2s-%.2s", d, d + 2);
	else if (n == 8)
		snprintf(out, 16, "%.4s-%.2s-%.2s", d, d + 4, d + 6);
}

// A contact as platform/contacts' JSON, and its name to sort by.
typedef struct {
	char *json, *name, *key, *subtitle, *haystack;
} contact_t;

static void contact_free(contact_t *c) {
	free(c->json);
	free(c->name);
	g_free(c->key);
	free(c->subtitle);
	g_free(c->haystack);
}

// param is a property's parameter (CN, ROLE, TZID...), its quotes taken
// off, in out ("" if it hasn't it).
static const char *param(const vprop *p, const char *key, char *out, size_t cap) {
	out[0] = 0;
	size_t k = strlen(key);
	for (const char *s = p->params; *s;) {
		if (*s == ';') s++;
		const char *end = s;
		bool quoted = false;
		while (*end && (quoted || *end != ';')) {
			if (*end == '"') quoted = !quoted;
			end++;
		}
		if ((size_t)(end - s) > k && s[k] == '=' && !g_ascii_strncasecmp(s, key, k)) {
			const char *v = s + k + 1;
			size_t n = (size_t)(end - v);
			if (n >= 2 && v[0] == '"' && v[n - 1] == '"') v++, n -= 2;
			snprintf(out, cap, "%.*s", (int)n, v);
			return out;
		}
		s = end;
	}
	return out;
}

// adr_label is an address's label, of its TYPEs.
static const char *adr_label(const vprop *p) {
	if (has_type(p, "HOME")) return "home";
	if (has_type(p, "WORK")) return "work";
	if (has_type(p, "OTHER")) return "other";
	return "";
}

static void jw_strs(dsk_jw *w, const char *const *keys, const char *const *vals, size_t n) {
	for (size_t i = 0; i < n; i++) {
		dsk_jw_key(w, keys[i]);
		dsk_jw_str(w, vals[i]);
	}
}

static contact_t contact_of(const char *card) {
	char *s = unfold(card), *at = s;
	char *id = NULL, *fn = NULL, *given = NULL, *middle = NULL, *family = NULL, *nick = NULL, *org = NULL, *title = NULL, *note = NULL;
	char bday[16] = "";
	bool photo = false;
	ak_buf phones = {0}, emails = {0}, adrs = {0}, hay = {0};
	char *first_phone = NULL, *first_email = NULL;
	vprop p;
	while (next_prop(&at, &p)) {
		char **slot = !strcmp(p.name, "UID") ? &id : !strcmp(p.name, "FN") ? &fn : !strcmp(p.name, "TITLE") ? &title : !strcmp(p.name, "NOTE") ? &note : !strcmp(p.name, "NICKNAME") ? &nick : NULL;
		if (slot) {
			free(*slot);
			*slot = text(p.raw, NULL);
		} else if (!strcmp(p.name, "N")) {
			const char *rest;
			free(family);
			free(given);
			free(middle);
			family = text(p.raw, &rest);
			given = rest ? text(rest, &rest) : str_dup(ak_cstr(""));
			middle = rest ? text(rest, &rest) : str_dup(ak_cstr(""));
		} else if (!strcmp(p.name, "ORG")) {
			const char *rest;
			free(org);
			org = text(p.raw, &rest);
		} else if (!strcmp(p.name, "PHOTO")) {
			photo = *p.raw != 0;
		} else if (!strcmp(p.name, "ADR")) {
			// The post office box, the extended address, the street, the
			// city, the region, the postal code, the country.
			char *part[7] = {0};
			const char *rest = p.raw;
			for (int k = 0; k < 7; k++) part[k] = rest ? text(rest, &rest) : str_dup(ak_cstr(""));
			char *street = *part[1] && *part[2] ? g_strdup_printf("%s\n%s", part[2], part[1]) : g_strdup(*part[2] ? part[2] : part[1]);
			dsk_jw w = {0};
			dsk_jw_obj(&w);
			const char *keys[] = {"label", "street", "city", "region", "postalCode", "country"};
			const char *vals[] = {adr_label(&p), street, part[3], part[4], part[5], part[6]};
			jw_strs(&w, keys, vals, AK_LEN(keys));
			dsk_jw_end(&w);
			g_free(street);
			for (int k = 0; k < 7; k++) free(part[k]);
			size_t n;
			char *j = dsk_jw_take(&w, &n);
			if (adrs.len) ak_buf_u8(&adrs, ',');
			ak_buf_put(&adrs, j, n);
			free(j);
		} else if (!strcmp(p.name, "TEL") || !strcmp(p.name, "EMAIL")) {
			bool tel = !strcmp(p.name, "TEL");
			ak_buf *b = tel ? &phones : &emails;
			char *v = text(p.raw, NULL);
			dsk_jw w = {0};
			dsk_jw_obj(&w);
			dsk_jw_key(&w, "label");
			dsk_jw_str(&w, label(&p));
			dsk_jw_key(&w, "value");
			dsk_jw_str(&w, v);
			dsk_jw_end(&w);
			size_t n;
			char *j = dsk_jw_take(&w, &n);
			if (b->len) ak_buf_u8(b, ',');
			ak_buf_put(b, j, n);
			free(j);
			ak_buf_printf(&hay, "\n%s", v);
			if (tel && !first_phone) first_phone = str_dup(ak_cstr(v));
			if (!tel && !first_email) first_email = str_dup(ak_cstr(v));
			free(v);
		} else if (!strcmp(p.name, "BDAY")) {
			char *v = text(p.raw, NULL);
			birthday(v, bday);
			free(v);
		}
	}
	free(s);
	char *name = str_dup(ak_cstr(S(fn)));
	if (!*name) {
		free(name);
		name = g_strstrip(g_strdup_printf("%s %s", S(given), S(family)));
		char *t = str_dup(ak_cstr(name));
		g_free(name);
		name = t;
		if (!*name) {
			free(name);
			name = str_dup(ak_cstr(*S(nick) ? S(nick) : S(org)));
		}
	}
	dsk_jw w = {0};
	dsk_jw_obj(&w);
	const char *keys[] = {"id", "name", "givenName", "middleName", "familyName", "nickname", "organization", "jobTitle", "birthday", "note"};
	const char *vals[] = {S(id), name, S(given), S(middle), S(family), S(nick), S(org), S(title), bday, S(note)};
	jw_strs(&w, keys, vals, AK_LEN(keys));
	ak_buf *lists[] = {&phones, &emails, &adrs};
	const char *list_keys[] = {"phones", "emails", "addresses"};
	ak_buf list = {0};
	for (size_t k = 0; k < AK_LEN(lists); k++) {
		ak_buf_reset(&list);
		ak_buf_printf(&list, "[%.*s]", (int)lists[k]->len, lists[k]->data ? (const char *)lists[k]->data : "");
		dsk_jw_key(&w, list_keys[k]);
		dsk_jw_json(&w, (const char *)list.data, list.len);
	}
	ak_buf_free(&list);
	dsk_jw_key(&w, "hasImage");
	dsk_jw_bool(&w, photo);
	dsk_jw_end(&w);
	size_t n;
	contact_t c = {dsk_jw_take(&w, &n), name, g_utf8_strdown(name, -1), NULL, NULL};
	c.subtitle = str_dup(ak_cstr(first_phone ? first_phone : first_email ? first_email : S(org)));
	char *h = g_strdup_printf("%s\n%s%s", name, S(org), lx_buf_cstr(&hay));
	c.haystack = g_utf8_strdown(h, -1);
	g_free(h);
	char *strs[] = {id, fn, given, middle, family, nick, org, title, note, first_phone, first_email};
	for (size_t k = 0; k < AK_LEN(strs); k++) free(strs[k]);
	ak_buf_free(&phones);
	ak_buf_free(&emails);
	ak_buf_free(&adrs);
	ak_buf_free(&hay);
	return c;
}

typedef AK_VEC(contact_t) contacts;

static int by_name(const void *a, const void *b) { return strcmp(((const contact_t *)a)->key, ((const contact_t *)b)->key); }

// all_contacts are the contacts of every enabled address book whose name
// has name (all: ""), sorted by name.
static bool all_contacts(const char *name, contacts *out, char **err) {
	sources srcs = {0};
	if (!list_sources(BOOKS, &srcs, err)) return false;
	char *sexp;
	if (*name) {
		ak_buf q = {0};
		ak_buf_u8(&q, '"');
		for (const char *p = name; *p; p++) {
			if (*p == '\\' || *p == '"') ak_buf_u8(&q, '\\');
			ak_buf_u8(&q, (uint8_t)*p);
		}
		ak_buf_u8(&q, '"');
		const char *qs = lx_buf_cstr(&q);
		sexp = g_strdup_printf("(or (contains \"full_name\" %s) (contains \"given_name\" %s) (contains \"family_name\" %s) (contains \"nickname\" %s))", qs, qs, qs, qs);
		ak_buf_free(&q);
	} else {
		sexp = g_strdup("(contains \"x-evolution-any-field\" \"\")");
	}
	char *first = NULL;
	for (uint32_t i = 0; i < srcs.len; i++) {
		char *e = NULL;
		EClient *c = client(srcs.data[i].uid, true, &e);
		GSList *list = NULL;
		GError *ge = NULL;
		if (c && !e_book_client_get_contacts_sync((EBookClient *)c, sexp, &list, NULL, &ge)) e = error_of(ge, "couldn't read the contacts");
		if (e) {
			if (!first)
				first = e;
			else
				g_free(e);
			continue;  // an account offline: the others
		}
		for (GSList *l = list; l; l = l->next) {
			char *card = e_vcard_to_string(l->data, 1);  // EVC_FORMAT_VCARD_30
			ak_vec_push(out, contact_of(S(card)));
			g_free(card);
			g_object_unref(l->data);
		}
		g_slist_free(list);
	}
	g_free(sexp);
	sources_free(&srcs);
	if (!out->len && first) {
		*err = first;
		return false;
	}
	g_free(first);
	if (out->len > 1) qsort(out->data, out->len, sizeof *out->data, by_name);
	return true;
}

// ---- Off the main thread ----

typedef struct job job;
struct job {
	void (*work)(job *j);  // on EDS's thread, mu held
	void (*done)(job *j);  // then on the main thread
	reply *r;
	char *err;
	ak_buf out;
	dsk_json *args;
	char *text;  // a vCard or a VEVENT to add
	contacts cs;
	bool has;  // the source kind's there
	bool book;
};

static void job_free(job *j) {
	ak_buf_free(&j->out);
	dsk_json_free(j->args);
	free(j->text);
	for (uint32_t i = 0; i < j->cs.len; i++) contact_free(&j->cs.data[i]);
	ak_vec_free(&j->cs);
	g_free(j->err);
	free(j);
}

static gboolean job_back(gpointer data) {
	job *j = data;
	j->done(j);
	return 0;
}

static gpointer job_thread(gpointer data) {
	job *j = data;
	pthread_mutex_lock(&mu);
	j->work(j);
	pthread_mutex_unlock(&mu);
	g_idle_add_full(G_PRIORITY_DEFAULT, job_back, j, NULL);
	return NULL;
}

static void run_job(job *j) { g_thread_unref(g_thread_new("asuka-eds", job_thread, j)); }

static void answer_out(job *j) {
	if (j->err)
		reply_err(j->r, "%s", j->err);
	else
		reply_ok(j->r, j->out.data, j->out.len);
	job_free(j);
}

// ---- EDS or not ----

typedef struct {
	method_fn eds, fallback;
	ak_buf args;
	reply *r;
} either_t;

static void has_work(job *j) {
	sources s = {0};
	char *err = NULL;
	j->has = list_sources(j->book ? BOOKS : CALENDARS, &s, &err) && s.len > 0;
	sources_free(&s);
	g_free(err);
}

static void has_done(job *j) {
	either_t *e = (either_t *)j->text;
	j->text = NULL;
	method_fn fn = j->has ? e->eds : e->fallback;
	fn(ak_strn((const char *)e->args.data, e->args.len), e->r);
	ak_buf_free(&e->args);
	free(e);
	job_free(j);
}

// either runs a method EDS's way when it has a source of the kind, else
// fallback's.
static void either(bool book, method_fn eds, method_fn fallback, ak_span args, reply *r) {
	if (!(book ? load_book() : load_cal())) {
		fallback(args, r);
		return;
	}
	either_t *e = calloc(1, sizeof *e);
	job *j = calloc(1, sizeof *j);
	if (!e || !j) abort();
	*e = (either_t){eds, fallback, {0}, r};
	ak_buf_put(&e->args, args.p, args.len);
	j->work = has_work;
	j->done = has_done;
	j->book = book;
	j->text = (char *)e;
	run_job(j);
}

// ---- The confirming alert ----

typedef struct {
	void (*done)(void *ctx, bool add);
	void *ctx;
} confirm_t;

static void on_confirm(AdwAlertDialog *d, const char *response, gpointer data) {
	(void)d;
	confirm_t *c = data;
	c->done(c->ctx, !strcmp(response, "add"));
	free(c);
}

// confirm asks with an alert over the window: its Add button (the
// default) or Cancel (Escape).
static void confirm(const char *title, const char *body, const char *add, void (*done)(void *ctx, bool add), void *ctx) {
	AdwDialog *d = adw_alert_dialog_new(title, body);
	AdwAlertDialog *a = (AdwAlertDialog *)d;
	adw_alert_dialog_add_response(a, "cancel", lx_word("cancel"));
	adw_alert_dialog_add_response(a, "add", add);
	adw_alert_dialog_set_response_appearance(a, "add", ADW_RESPONSE_SUGGESTED);
	adw_alert_dialog_set_default_response(a, "add");
	adw_alert_dialog_set_close_response(a, "cancel");
	confirm_t *c = malloc(sizeof *c);
	if (!c) abort();
	*c = (confirm_t){done, ctx};
	g_signal_connect(d, "response", G_CALLBACK(on_confirm), c);
	win *w = H.active_win ? H.active_win : H.main;
	adw_dialog_present(d, w ? (GtkWidget *)w->window : NULL);
}

// ---- Contacts ----

static void c_request(ak_span args, reply *r) {
	(void)args;
	reply_ok(r, "\3", 1);  // full
}

static void list_work(job *j) {
	if (!all_contacts(dsk_json_str(j->args, "name", ""), &j->cs, &j->err)) return;
	int limit = (int)dsk_json_num(j->args, "limit", 0);
	ak_buf_u8(&j->out, '[');
	for (uint32_t i = 0; i < j->cs.len && (limit <= 0 || (int)i < limit); i++) {
		if (i) ak_buf_u8(&j->out, ',');
		ak_buf_put(&j->out, j->cs.data[i].json, strlen(j->cs.data[i].json));
	}
	ak_buf_u8(&j->out, ']');
}

static void c_list(ak_span args, reply *r) {
	job *j = calloc(1, sizeof *j);
	if (!j) abort();
	j->work = list_work;
	j->done = answer_out;
	j->r = r;
	j->args = dsk_json_parse(args.p, args.len);
	run_job(j);
}

// The pick dialog.
typedef struct {
	AdwDialog *dialog;
	GtkWidget *list, *search, *cancel;
	AK_VEC(GtkWidget *) rows;
	job *j;  // its contacts
	bool done;
} picker;

static picker *picking;

// finish closes the dialog and answers the contact at i (-1: none).
static void finish(picker *p, int i) {
	if (!p || p->done) return;
	p->done = true;
	if (picking == p) picking = NULL;
	if (i >= 0 && (uint32_t)i < p->j->cs.len)
		reply_str(p->j->r, p->j->cs.data[i].json);
	else
		reply_ok(p->j->r, NULL, 0);
	// Its handlers go with it: the dialog says it closed once its closing
	// is done, after p is.
	GObject *with[] = {(GObject *)p->dialog, (GObject *)p->list, (GObject *)p->search, (GObject *)p->cancel};
	for (size_t k = 0; k < sizeof with / sizeof *with; k++) g_signal_handlers_disconnect_matched(with[k], G_SIGNAL_MATCH_DATA, 0, 0, NULL, NULL, p);
	adw_dialog_force_close(p->dialog);
	g_object_unref(p->dialog);
	job_free(p->j);
	ak_vec_free(&p->rows);
	free(p);
}

static void on_row(GtkListBox *l, GtkListBoxRow *row, gpointer data) {
	(void)l;
	finish(data, gtk_list_box_row_get_index(row));
}

static void on_cancel(GtkButton *b, gpointer data) {
	(void)b;
	finish(data, -1);
}

static void on_closed(AdwDialog *d, gpointer data) {
	(void)d;
	finish(data, -1);
}

// filter shows the rows whose contact has the query in its name,
// organization, phones or emails.
static void on_search(GtkSearchEntry *e, gpointer data) {
	picker *p = data;
	char *q = g_utf8_strdown(gtk_editable_get_text((GtkEditable *)e), -1);
	g_strstrip(q);
	for (uint32_t i = 0; i < p->rows.len; i++) gtk_widget_set_visible(p->rows.data[i], !*q || strstr(p->j->cs.data[i].haystack, q));
	g_free(q);
}

static void pick_done(job *j) {
	if (j->err) {
		answer_out(j);
		return;
	}
	if (picking) finish(picking, -1);  // one at a time
	picker *p = calloc(1, sizeof *p);
	if (!p) abort();
	p->j = j;
	p->dialog = g_object_ref_sink(adw_dialog_new());
	adw_dialog_set_content_width(p->dialog, 420);
	adw_dialog_set_content_height(p->dialog, 560);
	GtkWidget *tv = adw_toolbar_view_new(), *bar = adw_header_bar_new();
	adw_header_bar_set_show_start_title_buttons((AdwHeaderBar *)bar, 0);
	adw_header_bar_set_show_end_title_buttons((AdwHeaderBar *)bar, 0);
	GtkWidget *cancel = gtk_button_new_with_label(lx_word("cancel"));
	adw_header_bar_pack_start((AdwHeaderBar *)bar, cancel);
	p->search = gtk_search_entry_new();
	gtk_search_entry_set_placeholder_text((GtkSearchEntry *)p->search, lx_word("search"));
	gtk_widget_set_hexpand(p->search, 1);
	adw_header_bar_set_title_widget((AdwHeaderBar *)bar, p->search);
	adw_toolbar_view_add_top_bar((AdwToolbarView *)tv, bar);
	p->list = gtk_list_box_new();
	gtk_widget_add_css_class(p->list, "navigation-sidebar");
	for (uint32_t i = 0; i < j->cs.len; i++) {
		GtkWidget *row = adw_action_row_new();
		adw_preferences_row_set_use_markup((AdwPreferencesRow *)row, 0);
		adw_preferences_row_set_title((AdwPreferencesRow *)row, j->cs.data[i].name);
		if (*j->cs.data[i].subtitle) adw_action_row_set_subtitle((AdwActionRow *)row, j->cs.data[i].subtitle);
		gtk_list_box_row_set_activatable((GtkListBoxRow *)row, 1);
		gtk_list_box_append((GtkListBox *)p->list, row);
		ak_vec_push(&p->rows, row);
	}
	GtkWidget *sw = gtk_scrolled_window_new();
	gtk_scrolled_window_set_policy((GtkScrolledWindow *)sw, GTK_POLICY_NEVER, GTK_POLICY_AUTOMATIC);
	gtk_widget_set_vexpand(sw, 1);
	gtk_scrolled_window_set_child((GtkScrolledWindow *)sw, p->list);
	adw_toolbar_view_set_content((AdwToolbarView *)tv, sw);
	adw_dialog_set_child(p->dialog, tv);
	g_signal_connect(p->list, "row-activated", G_CALLBACK(on_row), p);
	g_signal_connect(p->search, "search-changed", G_CALLBACK(on_search), p);
	g_signal_connect(cancel, "clicked", G_CALLBACK(on_cancel), p);
	p->cancel = cancel;
	g_signal_connect(p->dialog, "closed", G_CALLBACK(on_closed), p);
	picking = p;
	win *w = H.active_win ? H.active_win : H.main;
	adw_dialog_present(p->dialog, w ? (GtkWidget *)w->window : NULL);
	gtk_widget_grab_focus(p->search);
}

static void pick_work(job *j) { all_contacts("", &j->cs, &j->err); }

static void c_pick(ak_span args, reply *r) {
	(void)args;
	job *j = calloc(1, sizeof *j);
	if (!j) abort();
	j->work = pick_work;
	j->done = pick_done;
	j->r = r;
	run_job(j);
}

static void add_contact_work(job *j) {
	EClient *c = client(NULL, true, &j->err);
	if (!c) return;
	EContact *contact = e_contact_new_from_vcard(j->text);
	if (!contact) {
		j->err = g_strdup("not a vCard");
		return;
	}
	char *uid = NULL;
	GError *e = NULL;
	if (!e_book_client_add_contact_sync((EBookClient *)c, contact, 0, &uid, NULL, &e))
		j->err = error_of(e, "couldn't save the contact");
	else
		ak_buf_u8(&j->out, 1);
	g_free(uid);
	g_object_unref(contact);
}

static void add_confirmed(void *ctx, bool add) {
	job *j = ctx;
	if (!add) {
		reply_ok(j->r, "\0", 1);
		job_free(j);
		return;
	}
	run_job(j);
}

// contact_alert is the add alert's title and body: the name, then the
// organization, phones and emails, a line each.
static void c_add(ak_span args, reply *r) {
	dsk_json *c = dsk_json_parse(args.p, args.len);
	if (!c) {
		reply_err(r, "contacts.add: bad arguments");
		return;
	}
	const char *given = dsk_json_str(c, "givenName", ""), *family = dsk_json_str(c, "familyName", ""), *org = dsk_json_str(c, "organization", ""), *job_title = dsk_json_str(c, "jobTitle", "");
	char *title = g_strstrip(g_strdup_printf("%s %s", given, family));
	if (!*title) {
		g_free(title);
		title = g_strdup(*dsk_json_str(c, "name", "") ? dsk_json_str(c, "name", "") : org);
	}
	ak_buf body = {0};
	if (*org && strcmp(title, org)) {
		if (*job_title)
			ak_buf_printf(&body, "%s · %s", job_title, org);
		else
			ak_buf_printf(&body, "%s", org);
	}
	static const char *const lists[] = {"phones", "emails"};
	for (int k = 0; k < 2; k++) {
		const dsk_json *l = dsk_json_get(c, lists[k]);
		for (size_t i = 0; l && l->type == DSK_JARR && i < l->n; i++) {
			const char *lb = dsk_json_str(&l->kids[i], "label", ""), *v = dsk_json_str(&l->kids[i], "value", "");
			ak_buf_printf(&body, "%s%s%s%s", body.len ? "\n" : "", lb, *lb ? ": " : "", v);
		}
	}
	const char *bday = dsk_json_str(c, "birthday", "");
	if (*bday) ak_buf_printf(&body, "%s%s", body.len ? "\n" : "", bday);
	job *j = calloc(1, sizeof *j);
	if (!j) abort();
	ak_buf card = {0};
	lx_vcard(&card, c);
	j->text = str_dup(ak_strn((const char *)card.data, card.len));
	ak_buf_free(&card);
	j->work = add_contact_work;
	j->done = answer_out;
	j->r = r;
	confirm(title, lx_buf_cstr(&body), lx_word("addToContacts"), add_confirmed, j);
	g_free(title);
	ak_buf_free(&body);
	dsk_json_free(c);
}

// ---- Times ----

// ical_ms is an ICalTime in ms since 1970: a date at UTC midnight, a
// floating time in the local zone.
static int64_t ical_ms(ICalTime *t, bool *all_day) {
	*all_day = false;
	if (!t) return 0;
	int y, mo, d, h = 0, mi = 0, s = 0;
	i_cal_time_get_date(t, &y, &mo, &d);
	struct tm tm = {.tm_year = y - 1900, .tm_mon = mo - 1, .tm_mday = d};
	if (i_cal_time_is_date(t)) {
		*all_day = true;
		return (int64_t)timegm(&tm) * 1000;
	}
	i_cal_time_get_time(t, &h, &mi, &s);
	tm.tm_hour = h;
	tm.tm_min = mi;
	tm.tm_sec = s;
	if (i_cal_time_is_utc(t)) return (int64_t)timegm(&tm) * 1000;
	ICalTimezone *z = i_cal_time_get_timezone(t);
	if (z) return (int64_t)i_cal_time_as_timet_with_zone(t, z) * 1000;
	tm.tm_isdst = -1;
	return (int64_t)mktime(&tm) * 1000;
}

// stamp reads an iCalendar date or date-time, YYYYMMDD[THHMMSS[Z]].
static bool stamp(const char *v, struct tm *tm, bool *date, bool *utc) {
	int y, mo, d, h = 0, mi = 0, s = 0;
	memset(tm, 0, sizeof *tm);
	*date = *utc = false;
	if (sscanf(v, "%4d%2d%2d", &y, &mo, &d) != 3) return false;
	*date = strlen(v) < 15 || v[8] != 'T';
	if (!*date && sscanf(v + 9, "%2d%2d%2d", &h, &mi, &s) != 3) return false;
	*utc = !*date && v[15] == 'Z';
	tm->tm_year = y - 1900;
	tm->tm_mon = mo - 1;
	tm->tm_mday = d;
	tm->tm_hour = h;
	tm->tm_min = mi;
	tm->tm_sec = s;
	return true;
}

// zone_of is a TZID's zone: the calendar's (its VTIMEZONE), else libical's
// own of the location it names.
static ICalTimezone *zone_of(ECalClient *c, const char *tzid) {
	ICalTimezone *z = NULL;
	if (c && e_cal_client_get_timezone_sync(c, tzid, &z, NULL, NULL) && z) return z;
	const char *loc = tzid, *pre = "/freeassociation.sourceforge.net/";
	if (g_str_has_prefix(loc, pre)) loc += strlen(pre);
	if (g_str_has_prefix(loc, "Tzfile/")) loc += strlen("Tzfile/");
	return i_cal_timezone_get_builtin_timezone(loc);
}

// prop_ms is a date or date-time property's time (DTSTART, RECURRENCE-ID)
// in ms: a date's UTC midnight, a TZID's in its zone, a floating one in the
// device's.
static int64_t prop_ms(ECalClient *c, const vprop *p, bool *date) {
	struct tm tm;
	bool utc;
	if (!stamp(p->raw, &tm, date, &utc)) return 0;
	if (*date || utc) return (int64_t)timegm(&tm) * 1000;
	char tzid[256];
	if (*param(p, "TZID", tzid, sizeof tzid)) {
		ICalTimezone *z = zone_of(c, tzid);
		ICalTime *t = z ? i_cal_time_new_from_string(p->raw) : NULL;
		if (t) {
			time_t v = i_cal_time_as_timet_with_zone(t, z);
			g_object_unref(t);
			return (int64_t)v * 1000;
		}
	}
	tm.tm_isdst = -1;
	return (int64_t)mktime(&tm) * 1000;
}

// duration_s reads an iCalendar duration (-PT15M, P1D, P1DT2H) in seconds.
static bool duration_s(const char *s, int64_t *out) {
	int64_t sign = 1, total = 0, n = 0;
	bool any = false;
	if (*s == '+') {
		s++;
	} else if (*s == '-') {
		sign = -1;
		s++;
	}
	if (*s++ != 'P') return false;
	for (; *s; s++) {
		if (*s >= '0' && *s <= '9') {
			n = n * 10 + (*s - '0');
			any = true;
			continue;
		}
		switch (*s) {
		case 'T': continue;
		case 'W': total += n * 7 * 86400; break;
		case 'D': total += n * 86400; break;
		case 'H': total += n * 3600; break;
		case 'M': total += n * 60; break;
		case 'S': total += n; break;
		default: return false;
		}
		n = 0;
	}
	*out = sign * total;
	return any;
}

// local_tzid is the device's zone's TZID, its VTIMEZONE added to the
// calendar, so what's written in it keeps its wall clock (NULL: UTC's, or
// a zone libical hasn't).
static const char *local_tzid(ECalClient *c) {
	GTimeZone *tz = g_time_zone_new_local();
	const char *id = tz ? g_time_zone_get_identifier(tz) : NULL;
	ICalTimezone *z = NULL;
	if (id && *id && strcmp(id, "UTC") && strcmp(id, "Etc/UTC")) z = i_cal_timezone_get_builtin_timezone(id);
	if (tz) g_time_zone_unref(tz);
	if (!z || !e_cal_client_add_timezone_sync(c, z, NULL, NULL)) return NULL;
	return i_cal_timezone_get_tzid(z);
}

// ---- Events as JSON ----

// The series' rules found for detached occurrences, by UID.
typedef struct {
	char *uid, *rule;
} rule_t;
typedef AK_VEC(rule_t) rules;

static void rules_free(rules *r) {
	for (uint32_t i = 0; i < r->len; i++) {
		free(r->data[i].uid);
		free(r->data[i].rule);
	}
	ak_vec_free(r);
}

// object_text is the component of uid (rid NULL: the master) as iCalendar
// (malloc'd), or NULL.
static char *object_text(ECalClient *c, const char *uid, const char *rid) {
	ICalComponent *comp = NULL;
	if (!e_cal_client_get_object_sync(c, uid, rid, &comp, NULL, NULL) || !comp) return NULL;
	char *s = i_cal_component_as_ical_string(comp);
	g_object_unref(comp);
	char *out = str_dup(ak_cstr(S(s)));
	g_free(s);
	return out;
}

// event_props walks the first VEVENT's properties: each with depth 0 its
// own, alarm true in its VALARMs. f's false stops.
typedef bool (*event_prop_fn)(void *ctx, const vprop *p, bool alarm);

static void event_props(const char *ical, event_prop_fn f, void *ctx) {
	char *u = unfold(ical), *at = u;
	bool in = false, alarm = false;
	int depth = 0;
	vprop p;
	while (next_prop(&at, &p)) {
		bool begin = !strcmp(p.name, "BEGIN"), end = !strcmp(p.name, "END");
		if (!in) {
			in = begin && !g_ascii_strcasecmp(p.raw, "VEVENT");
			continue;
		}
		if (begin) {
			if (!depth++) alarm = !g_ascii_strcasecmp(p.raw, "VALARM");
			continue;
		}
		if (end) {
			if (!depth) break;
			if (!--depth) alarm = false;
			continue;
		}
		if ((depth == 0 || (depth == 1 && alarm)) && !f(ctx, &p, alarm)) break;
	}
	free(u);
}

// rule_of is the RRULE of a VEVENT's text (malloc'd, "" for none).
static bool rule_prop(void *ctx, const vprop *p, bool alarm) {
	if (alarm || strcmp(p->name, "RRULE")) return true;
	*(char **)ctx = str_dup(ak_cstr(p->raw));
	return false;
}

static char *rule_of(const char *ical) {
	char *r = NULL;
	event_props(ical, rule_prop, &r);
	return r ? r : str_dup(ak_cstr(""));
}

// series_rule is uid's series' RRULE, found once a job.
static const char *series_rule(ECalClient *c, const char *uid, rules *cache) {
	for (uint32_t i = 0; i < cache->len; i++)
		if (!strcmp(cache->data[i].uid, uid)) return cache->data[i].rule;
	char *m = object_text(c, uid, NULL);
	rule_t r = {str_dup(ak_cstr(uid)), m ? rule_of(m) : str_dup(ak_cstr(""))};
	free(m);
	ak_vec_push(cache, r);
	return r.rule;
}

typedef struct {
	ECalClient *c;
	const char *me;
	char *uid, *title, *loc, *notes, *url, *rule;
	int64_t rid, dtstart, dtend, duration;
	bool has_rid, has_start, has_end, has_duration, date;
	ak_buf attendees, alarms;
} event_scan;

static void scan_free(event_scan *e) {
	char *strs[] = {e->uid, e->title, e->loc, e->notes, e->url, e->rule};
	for (size_t k = 0; k < AK_LEN(strs); k++) free(strs[k]);
	ak_buf_free(&e->attendees);
	ak_buf_free(&e->alarms);
}

static const char *role_of(const char *r) {
	if (!*r || !g_ascii_strcasecmp(r, "REQ-PARTICIPANT")) return "required";
	if (!g_ascii_strcasecmp(r, "OPT-PARTICIPANT")) return "optional";
	if (!g_ascii_strcasecmp(r, "CHAIR")) return "chair";
	if (!g_ascii_strcasecmp(r, "NON-PARTICIPANT")) return "nonParticipant";
	return "";
}

static const char *response_of(const char *s) {
	if (!*s || !g_ascii_strcasecmp(s, "NEEDS-ACTION")) return "pending";
	if (!g_ascii_strcasecmp(s, "ACCEPTED")) return "accepted";
	if (!g_ascii_strcasecmp(s, "DECLINED")) return "declined";
	if (!g_ascii_strcasecmp(s, "TENTATIVE")) return "tentative";
	if (!g_ascii_strcasecmp(s, "DELEGATED")) return "delegated";
	return "";
}

// is_me says whether an address is one of me's (the calendar's own,
// commas between).
static bool is_me(const char *me, const char *email) {
	if (!me || !*email) return false;
	size_t n = strlen(email);
	for (const char *s = me; *s;) {
		while (*s == ' ' || *s == ',') s++;
		const char *e = s;
		while (*e && *e != ',') e++;
		const char *t = e;
		while (t > s && t[-1] == ' ') t--;
		if ((size_t)(t - s) == n && !g_ascii_strncasecmp(s, email, n)) return true;
		s = e;
	}
	return false;
}

static bool scan_prop(void *ctx, const vprop *p, bool alarm) {
	event_scan *e = ctx;
	if (alarm) {
		char rel[32], val[32];
		int64_t secs;
		if (!strcmp(p->name, "TRIGGER") && g_ascii_strcasecmp(param(p, "RELATED", rel, sizeof rel), "END") && !*param(p, "VALUE", val, sizeof val) && duration_s(p->raw, &secs)) {
			if (e->alarms.len) ak_buf_u8(&e->alarms, ',');
			ak_buf_printf(&e->alarms, "%lld", (long long)(-secs / 60));
		}
		return true;
	}
	char **slot = !strcmp(p->name, "UID") ? &e->uid : !strcmp(p->name, "SUMMARY") ? &e->title : !strcmp(p->name, "LOCATION") ? &e->loc : !strcmp(p->name, "DESCRIPTION") ? &e->notes : NULL;
	if (slot) {
		free(*slot);
		*slot = text(p->raw, NULL);
	} else if (!strcmp(p->name, "URL") || !strcmp(p->name, "RRULE")) {
		char **s = !strcmp(p->name, "URL") ? &e->url : &e->rule;
		free(*s);
		*s = str_dup(ak_cstr(p->raw));
	} else if (!strcmp(p->name, "RECURRENCE-ID")) {
		bool date;
		e->rid = prop_ms(e->c, p, &date);
		e->has_rid = true;
	} else if (!strcmp(p->name, "DTSTART")) {
		e->dtstart = prop_ms(e->c, p, &e->date);
		e->has_start = true;
	} else if (!strcmp(p->name, "DTEND")) {
		bool date;
		e->dtend = prop_ms(e->c, p, &date);
		e->has_end = true;
	} else if (!strcmp(p->name, "DURATION")) {
		e->has_duration = duration_s(p->raw, &e->duration);
	} else if (!strcmp(p->name, "ATTENDEE")) {
		char cn[256], role[64], stat[64];
		const char *email = p->raw;
		if (!g_ascii_strncasecmp(email, "mailto:", 7)) email += 7;
		dsk_jw w = {0};
		dsk_jw_obj(&w);
		const char *keys[] = {"name", "email", "role", "response"};
		const char *vals[] = {param(p, "CN", cn, sizeof cn), email, role_of(param(p, "ROLE", role, sizeof role)), response_of(param(p, "PARTSTAT", stat, sizeof stat))};
		jw_strs(&w, keys, vals, AK_LEN(keys));
		dsk_jw_key(&w, "me");
		dsk_jw_bool(&w, is_me(e->me, email));
		dsk_jw_end(&w);
		size_t n;
		char *j = dsk_jw_take(&w, &n);
		if (e->attendees.len) ak_buf_u8(&e->attendees, ',');
		ak_buf_put(&e->attendees, j, n);
		free(j);
	}
	return true;
}

// event_json is an occurrence (from start to end) of a VEVENT in
// calendar cal as platform/calendar's JSON (malloc'd); master: the
// master component itself, its times its own.
static char *event_json(ECalClient *c, const char *cal, const char *ical, int64_t start, int64_t end, bool all_day, bool master, const char *me, rules *cache) {
	event_scan e = {.c = c, .me = me};
	event_props(ical, scan_prop, &e);
	if (master) {
		start = e.dtstart;
		all_day = e.date;
		end = e.has_end ? e.dtend : e.has_duration ? start + e.duration * 1000 : start + (all_day ? 86400000LL : 0);
	}
	const char *rule = S(e.rule);
	if (!*rule && e.has_rid && e.uid) rule = series_rule(c, e.uid, cache);
	dsk_jw w = {0};
	dsk_jw_obj(&w);
	const char *keys[] = {"id", "calendarId", "title", "location", "notes", "url", "rrule"};
	const char *vals[] = {S(e.uid), cal, S(e.title), S(e.loc), S(e.notes), S(e.url), rule};
	jw_strs(&w, keys, vals, AK_LEN(keys));
	dsk_jw_key(&w, "startMs");
	dsk_jw_int(&w, start);
	dsk_jw_key(&w, "endMs");
	dsk_jw_int(&w, end);
	dsk_jw_key(&w, "allDay");
	dsk_jw_bool(&w, all_day);
	dsk_jw_key(&w, "occurrenceMs");
	dsk_jw_int(&w, e.has_rid ? e.rid : start);
	ak_buf list = {0};
	ak_buf_printf(&list, "[%.*s]", (int)e.alarms.len, e.alarms.data ? (const char *)e.alarms.data : "");
	dsk_jw_key(&w, "alarms");
	dsk_jw_json(&w, (const char *)list.data, list.len);
	ak_buf_reset(&list);
	ak_buf_printf(&list, "[%.*s]", (int)e.attendees.len, e.attendees.data ? (const char *)e.attendees.data : "");
	dsk_jw_key(&w, "attendees");
	dsk_jw_json(&w, (const char *)list.data, list.len);
	ak_buf_free(&list);
	dsk_jw_end(&w);
	size_t n;
	char *json = dsk_jw_take(&w, &n);
	scan_free(&e);
	return json;
}

// me_of is the calendar's own address (the attendee who is the user),
// g_malloc'd, or NULL.
static char *me_of(EClient *c) {
	gchar *v = NULL;
	if (!e_client_get_backend_property_sync(c, "cal-email-address", &v, NULL, NULL)) return NULL;
	return v;
}

// ---- Calendars ----

static job *new_job(void (*work)(job *j), reply *r, ak_span args) {
	job *j = calloc(1, sizeof *j);
	if (!j) abort();
	j->work = work;
	j->done = answer_out;
	j->r = r;
	if (args.len) j->args = dsk_json_parse(args.p, args.len);
	return j;
}

static void run_work(void (*work)(job *j), ak_span args, reply *r) { run_job(new_job(work, r, args)); }

static void calendars_work(job *j) {
	sources s = {0};
	if (!list_sources(CALENDARS, &s, &j->err)) return;
	dsk_jw w = {0};
	dsk_jw_arr(&w);
	for (uint32_t i = 0; i < s.len; i++) {
		char *e = NULL;
		EClient *c = client(s.data[i].uid, false, &e);
		bool writable = c && !e_client_is_readonly(c);
		g_free(e);
		dsk_jw_obj(&w);
		const char *keys[] = {"id", "title", "color", "source"};
		const char *vals[] = {s.data[i].uid, S(s.data[i].name), S(s.data[i].color), S(s.data[i].account)};
		jw_strs(&w, keys, vals, AK_LEN(keys));
		dsk_jw_key(&w, "writable");
		dsk_jw_bool(&w, writable);
		dsk_jw_end(&w);
	}
	dsk_jw_aend(&w);
	sources_free(&s);
	size_t n;
	char *json = dsk_jw_take(&w, &n);
	ak_buf_put(&j->out, json, n);
	free(json);
}

static void k_calendars(ak_span args, reply *r) { run_work(calendars_work, args, r); }

// An occurrence generate_instances gave: its times, its component.
typedef struct {
	int64_t start, end;
	bool all_day;
	char *ical;
} inst_t;
typedef AK_VEC(inst_t) insts;

static gboolean on_instance(ICalComponent *comp, ICalTime *start, ICalTime *end, gpointer data, GCancellable *cancellable, GError **error) {
	(void)cancellable;
	(void)error;
	bool ignore;
	inst_t in = {0};
	in.start = ical_ms(start, &in.all_day);
	in.end = end ? ical_ms(end, &ignore) : in.start;
	char *ical = i_cal_component_as_ical_string(comp);
	in.ical = str_dup(ak_cstr(S(ical)));
	g_free(ical);
	ak_vec_push((insts *)data, in);
	return 1;  // keep going
}

// instances are a calendar's occurrences from from to to: each master in
// the range expanded with its detached instances (which EDS finds by
// UID: its time index can miss one just detached), and a detached one
// whose master isn't in the range, alone.
static void instances(ECalClient *c, time_t from, time_t to, insts *in) {
	char a[32], b[32];
	struct tm tm;
	gmtime_r(&from, &tm);
	strftime(a, sizeof a, "%Y%m%dT%H%M%SZ", &tm);
	gmtime_r(&to, &tm);
	strftime(b, sizeof b, "%Y%m%dT%H%M%SZ", &tm);
	char *sexp = g_strdup_printf("(occur-in-time-range? (make-time \"%s\") (make-time \"%s\"))", a, b);
	GSList *objs = NULL;
	bool ok = e_cal_client_get_object_list_sync(c, sexp, &objs, NULL, NULL);
	g_free(sexp);
	if (!ok) return;
	GHashTable *masters = g_hash_table_new_full(g_str_hash, g_str_equal, g_free, NULL);
	AK_VEC(char *) detached = {0};
	for (GSList *l = objs; l; l = l->next) {
		char *s = i_cal_component_as_ical_string(l->data);
		event_scan e = {.c = c};
		event_props(S(s), scan_prop, &e);
		if (!e.has_rid) {
			if (e.uid) g_hash_table_add(masters, g_strdup(e.uid));
			e_cal_client_generate_instances_for_object_sync(c, l->data, from, to, NULL, on_instance, in);
		} else if (e.uid) {
			ak_vec_push(&detached, str_dup(ak_cstr(S(s))));
		}
		scan_free(&e);
		g_free(s);
	}
	for (uint32_t i = 0; i < detached.len; i++) {
		event_scan e = {.c = c};
		event_props(detached.data[i], scan_prop, &e);
		if (!g_hash_table_contains(masters, e.uid)) {
			int64_t end = e.has_end ? e.dtend : e.has_duration ? e.dtstart + e.duration * 1000 : e.dtstart + (e.date ? 86400000LL : 0);
			inst_t one = {e.dtstart, end, e.date, detached.data[i]};
			ak_vec_push(in, one);
		} else {
			free(detached.data[i]);
		}
		scan_free(&e);
	}
	ak_vec_free(&detached);
	g_hash_table_unref(masters);
	for (GSList *l = objs; l; l = l->next) g_object_unref(l->data);
	g_slist_free(objs);
}

typedef struct {
	int64_t start;
	char *json;
} event_t;
typedef AK_VEC(event_t) event_list;

static int by_start(const void *a, const void *b) {
	int64_t x = ((const event_t *)a)->start, y = ((const event_t *)b)->start;
	return x < y ? -1 : x > y;
}

// events: {"from", "to" (ms), "calendars" (all: none)}: the occurrences
// sorted by start.
static void events_work(job *j) {
	sources s = {0};
	if (!list_sources(CALENDARS, &s, &j->err)) return;
	const dsk_json *want = dsk_json_get(j->args, "calendars");
	time_t from = (time_t)(dsk_json_num(j->args, "from", 0) / 1000), to = (time_t)(dsk_json_num(j->args, "to", 0) / 1000);
	event_list events = {0};
	char *first = NULL;
	for (uint32_t i = 0; i < s.len; i++) {
		bool wanted = !want || want->type != DSK_JARR || !want->n;
		for (size_t k = 0; !wanted && k < want->n; k++) wanted = want->kids[k].type == DSK_JSTR && !strcmp(want->kids[k].str, s.data[i].uid);
		if (!wanted) continue;
		char *e = NULL;
		EClient *c = client(s.data[i].uid, false, &e);
		if (!c) {
			if (!first)
				first = e;
			else
				g_free(e);
			continue;
		}
		insts in = {0};
		instances((ECalClient *)c, from, to, &in);
		char *me = me_of(c);
		rules cache = {0};
		for (uint32_t k = 0; k < in.len; k++) {
			event_t ev = {in.data[k].start, event_json((ECalClient *)c, s.data[i].uid, in.data[k].ical, in.data[k].start, in.data[k].end, in.data[k].all_day, false, me, &cache)};
			ak_vec_push(&events, ev);
			free(in.data[k].ical);
		}
		ak_vec_free(&in);
		rules_free(&cache);
		g_free(me);
	}
	sources_free(&s);
	if (!events.len && first) {
		j->err = first;
		ak_vec_free(&events);
		return;
	}
	g_free(first);
	if (events.len > 1) qsort(events.data, events.len, sizeof *events.data, by_start);
	ak_buf_u8(&j->out, '[');
	for (uint32_t i = 0; i < events.len; i++) {
		if (i) ak_buf_u8(&j->out, ',');
		ak_buf_put(&j->out, events.data[i].json, strlen(events.data[i].json));
		free(events.data[i].json);
	}
	ak_buf_u8(&j->out, ']');
	ak_vec_free(&events);
}

static void k_events(ak_span args, reply *r) { run_work(events_work, args, r); }

// find_event finds uid's calendar and its master component (as
// iCalendar, malloc'd, in *ical) in the enabled calendars; *cal is the
// calendar's UID (malloc'd).
static ECalClient *find_event(const char *uid, char **ical, char **cal, char **err) {
	sources s = {0};
	*ical = *cal = NULL;
	if (!list_sources(CALENDARS, &s, err)) return NULL;
	ECalClient *found = NULL;
	for (uint32_t i = 0; i < s.len && !found && *uid; i++) {
		char *e = NULL;
		EClient *c = client(s.data[i].uid, false, &e);
		g_free(e);
		if (c && (*ical = object_text((ECalClient *)c, uid, NULL))) {
			found = (ECalClient *)c;
			*cal = str_dup(ak_cstr(s.data[i].uid));
		}
	}
	sources_free(&s);
	if (!found) *err = g_strdup("no such event");
	return found;
}

static void event_work(job *j) {
	char *ical, *cal;
	ECalClient *c = find_event(dsk_json_str(j->args, "id", ""), &ical, &cal, &j->err);
	if (!c) {
		if (j->err && !strcmp(j->err, "no such event")) {
			g_free(j->err);
			j->err = NULL;  // none: empty
		}
		return;
	}
	char *me = me_of((EClient *)c);
	rules cache = {0};
	char *json = event_json(c, cal, ical, 0, 0, false, true, me, &cache);
	ak_buf_put(&j->out, json, strlen(json));
	free(json);
	rules_free(&cache);
	g_free(me);
	free(ical);
	free(cal);
}

static void k_event(ak_span args, reply *r) { run_work(event_work, args, r); }

// new_uid is a new event's UID (malloc'd).
static char *new_uid(void) {
	char uid[48];
	snprintf(uid, sizeof uid, "%08x%08x%08x@asuka", g_random_int(), g_random_int(), g_random_int());
	return str_dup(ak_cstr(uid));
}

// dtstamp appends DTSTAMP: now.
static void dtstamp(ak_buf *b) {
	time_t now = time(NULL);
	struct tm tn;
	gmtime_r(&now, &tn);
	char sn[32];
	strftime(sn, sizeof sn, "%Y%m%dT%H%M%SZ", &tn);
	ak_buf_printf(b, "DTSTAMP:%s\r\n", sn);
}

// save_new saves a new event (the JSON's, from start to end) in c: its
// UID (malloc'd), or NULL and *err.
static char *save_new(ECalClient *c, const dsk_json *e, int64_t start, int64_t end, const char *base, const char *const *drop, size_t ndrop, char **err);

static void add_times(int64_t *start, int64_t *end, bool all_day);

// create: an event's JSON, saved in its calendar (or the default)
// without asking: its UID.
static void create_event_work(job *j) {
	EClient *c = client(dsk_json_str(j->args, "calendarId", ""), false, &j->err);
	if (!c) return;
	if (e_client_is_readonly(c)) {
		j->err = g_strdup("the calendar is read only");
		return;
	}
	bool all_day = dsk_json_bool(j->args, "allDay", false);
	int64_t start = (int64_t)dsk_json_num(j->args, "startMs", 0), end = (int64_t)dsk_json_num(j->args, "endMs", 0);
	add_times(&start, &end, all_day);
	char *uid = save_new((ECalClient *)c, j->args, start, end, NULL, NULL, 0, &j->err);
	if (uid) ak_buf_put(&j->out, uid, strlen(uid));
	free(uid);
}

static void k_create(ak_span args, reply *r) { run_work(create_event_work, args, r); }

// rebuilt is a VEVENT's text (its first) without its VALARMs and its
// properties named in drop, extra's in their place, before its END.
static char *rebuilt(const char *ical, const char *const *drop, size_t ndrop, const char *extra) {
	char *u = unfold(ical);
	ak_buf b = {0};
	bool in = false, skip = false;
	int depth = 0;
	for (char *line = u; *line;) {
		char *nl = strchr(line, '\n');
		size_t n = nl ? (size_t)(nl - line) : strlen(line);
		char name[64];
		size_t k = 0;
		while (k < n && k < sizeof name - 1 && line[k] != ';' && line[k] != ':') {
			name[k] = (char)g_ascii_toupper(line[k]);
			k++;
		}
		name[k] = 0;
		const char *colon = memchr(line, ':', n);
		size_t vn = colon ? n - (size_t)(colon + 1 - line) : 0;
		bool is_event = colon && vn == 6 && !g_ascii_strncasecmp(colon + 1, "VEVENT", 6), is_alarm = colon && vn == 6 && !g_ascii_strncasecmp(colon + 1, "VALARM", 6);
		bool keep = false, last = false;
		if (!in) {
			in = keep = !strcmp(name, "BEGIN") && is_event;
		} else if (!strcmp(name, "BEGIN")) {
			if (!depth++ && is_alarm) skip = true;
			keep = !skip;
		} else if (!strcmp(name, "END")) {
			if (!depth) {
				ak_buf_printf(&b, "%s", extra);
				keep = last = true;
			} else {
				keep = !skip;
				if (!--depth) skip = false;
			}
		} else if (!skip) {
			keep = true;
			for (size_t d = 0; depth == 0 && d < ndrop; d++)
				if (!strcmp(name, drop[d])) keep = false;
		}
		if (keep) {
			ak_buf_put(&b, line, n);
			ak_buf_printf(&b, "\r\n");
		}
		if (last) break;
		line = nl ? nl + 1 : line + n;
	}
	free(u);
	char *out = str_dup(ak_strn(b.data, b.len));
	ak_buf_free(&b);
	return out;
}

// What an update writes again: the times, the text, the rule.
static const char *const managed[] = {"DTSTART", "DTEND", "DURATION", "SUMMARY", "LOCATION", "DESCRIPTION", "URL", "RRULE", "DTSTAMP"};
// And for an occurrence, or a new series made of one: what makes a series.
static const char *const occurrence_drop[] = {"DTSTART", "DTEND", "DURATION", "SUMMARY", "LOCATION", "DESCRIPTION", "URL", "RRULE", "DTSTAMP", "RECURRENCE-ID", "RDATE", "EXDATE", "EXRULE"};
static const char *const series_drop[] = {"DTSTART", "DTEND", "DURATION", "SUMMARY", "LOCATION", "DESCRIPTION", "URL", "RRULE", "DTSTAMP", "RECURRENCE-ID", "RDATE", "EXDATE", "EXRULE", "UID"};

static char *save_new(ECalClient *c, const dsk_json *e, int64_t start, int64_t end, const char *base, const char *const *drop, size_t ndrop, char **err) {
	char *uid = new_uid();
	const char *tz = local_tzid(c);
	ak_buf extra = {0};
	ak_buf_printf(&extra, "UID:%s\r\n", uid);
	dtstamp(&extra);
	lx_vevent_props(&extra, e, start, end, tz, true);
	char *t;
	if (base) {
		t = rebuilt(base, drop, ndrop, lx_buf_cstr(&extra));
	} else {
		ak_buf b = {0};
		ak_buf_printf(&b, "BEGIN:VEVENT\r\n%sEND:VEVENT\r\n", lx_buf_cstr(&extra));
		t = str_dup(ak_strn(b.data, b.len));
		ak_buf_free(&b);
	}
	ak_buf_free(&extra);
	ICalComponent *comp = i_cal_component_new_from_string(t);
	free(t);
	if (!comp) {
		*err = g_strdup("not an event");
		free(uid);
		return NULL;
	}
	gchar *saved = NULL;
	GError *ge = NULL;
	bool ok = e_cal_client_create_object_sync(c, comp, 0, &saved, NULL, &ge);
	g_object_unref(comp);
	if (!ok) {
		*err = error_of(ge, "couldn't save the event");
		free(uid);
		g_free(saved);
		return NULL;
	}
	if (saved && *saved) {
		free(uid);
		uid = str_dup(ak_cstr(saved));
	}
	g_free(saved);
	return uid;
}

// A master's start and what its RECURRENCE-IDs are written as.
typedef struct {
	int64_t start;
	bool date, repeats;
	vprop dtstart;
	char raw[64];
	ECalClient *c;
} master_t;

static bool master_prop(void *ctx, const vprop *p, bool alarm) {
	master_t *m = ctx;
	if (alarm) return true;
	if (!strcmp(p->name, "DTSTART")) {
		m->dtstart = *p;
		snprintf(m->raw, sizeof m->raw, "%s", p->raw);
		m->dtstart.raw = m->raw;
		m->start = prop_ms(m->c, p, &m->date);
	} else if (!strcmp(p->name, "RRULE") || !strcmp(p->name, "RDATE")) {
		m->repeats = true;
	}
	return true;
}

// rid_of writes the occurrence at occ (ms) as the series' RECURRENCE-IDs
// say it: a date, a UTC time, or the wall clock of the master's TZID
// (*tzid; "" for none).
static void rid_of(const master_t *m, int64_t occ, char *out, size_t cap, char *tzid, size_t tcap) {
	time_t t = (time_t)(occ / 1000);
	struct tm tm, ignore;
	bool date, utc;
	tzid[0] = 0;
	stamp(m->raw, &ignore, &date, &utc);
	if (date || utc) {
		gmtime_r(&t, &tm);
		strftime(out, cap, date ? "%Y%m%d" : "%Y%m%dT%H%M%SZ", &tm);
		return;
	}
	if (*param(&m->dtstart, "TZID", tzid, tcap)) {
		ICalTimezone *z = zone_of(m->c, tzid);
		ICalTime *it = z ? i_cal_time_new_from_timet_with_zone(t, 0, z) : NULL;
		if (it) {
			// Its wall clock there (libical's string would say Z).
			int y, mo, d, h, mi, s;
			i_cal_time_get_date(it, &y, &mo, &d);
			i_cal_time_get_time(it, &h, &mi, &s);
			snprintf(out, cap, "%04d%02d%02dT%02d%02d%02d", y, mo, d, h, mi, s);
			g_object_unref(it);
			return;
		}
		tzid[0] = 0;
	}
	localtime_r(&t, &tm);
	strftime(out, cap, "%Y%m%dT%H%M%S", &tm);
}

static bool modify(ECalClient *c, const char *t, int mod, char **err) {
	ICalComponent *comp = i_cal_component_new_from_string(t);
	if (!comp) {
		*err = g_strdup("not an event");
		return false;
	}
	GError *ge = NULL;
	bool ok = e_cal_client_modify_object_sync(c, comp, mod, 0, NULL, &ge);
	g_object_unref(comp);
	if (!ok) *err = error_of(ge, "couldn't save the event");
	return ok;
}

static bool remove_object(ECalClient *c, const char *uid, const char *rid, int mod, char **err) {
	GError *ge = NULL;
	if (e_cal_client_remove_object_sync(c, uid, rid, mod, 0, NULL, &ge)) return true;
	*err = error_of(ge, "couldn't delete the event");
	return false;
}

// update: {"event", "span"}. A series (span "all", or an event that
// doesn't repeat) moves by as much as the event's start moved from its
// occurrence; "this" saves the occurrence detached; "future" cuts the
// series before it and saves the rest as a series of its own.
static void update_work(job *j) {
	const dsk_json *e = dsk_json_get(j->args, "event");
	const char *span = dsk_json_str(j->args, "span", "all");
	if (!e || e->type != DSK_JOBJ) {
		j->err = g_strdup("calendar.update: bad arguments");
		return;
	}
	const char *uid = dsk_json_str(e, "id", "");
	char *ical, *cal;
	ECalClient *c = find_event(uid, &ical, &cal, &j->err);
	if (!c) return;
	master_t m = {.c = c};
	event_props(ical, master_prop, &m);
	int64_t start = (int64_t)dsk_json_num(e, "startMs", 0), end = (int64_t)dsk_json_num(e, "endMs", 0), occ = (int64_t)dsk_json_num(e, "occurrenceMs", 0);
	if (!occ) occ = start;
	if (end < start) end = start;
	const char *tz = local_tzid(c);
	ak_buf extra = {0};
	char rid[64], rtz[256];
	if (!m.repeats || !strcmp(span, "all") || (!strcmp(span, "future") && occ <= m.start)) {
		int64_t ns = m.start + (start - occ);
		dtstamp(&extra);
		lx_vevent_props(&extra, e, ns, ns + (end - start), tz, true);
		char *t = rebuilt(ical, managed, AK_LEN(managed), lx_buf_cstr(&extra));
		modify(c, t, MOD_ALL, &j->err);
		free(t);
	} else if (!strcmp(span, "this")) {
		rid_of(&m, occ, rid, sizeof rid, rtz, sizeof rtz);
		char *detached = object_text(c, uid, rid);
		if (*rtz)
			ak_buf_printf(&extra, "RECURRENCE-ID;TZID=%s:%s\r\n", rtz, rid);
		else
			ak_buf_printf(&extra, "RECURRENCE-ID%s:%s\r\n", m.date ? ";VALUE=DATE" : "", rid);
		dtstamp(&extra);
		lx_vevent_props(&extra, e, start, end, tz, false);
		char *t = rebuilt(detached ? detached : ical, occurrence_drop, AK_LEN(occurrence_drop), lx_buf_cstr(&extra));
		modify(c, t, MOD_THIS, &j->err);
		free(t);
		free(detached);
	} else {
		rid_of(&m, occ, rid, sizeof rid, rtz, sizeof rtz);
		if (remove_object(c, uid, rid, MOD_THIS_AND_FUTURE, &j->err)) {
			char *made = save_new(c, e, start, end, ical, series_drop, AK_LEN(series_drop), &j->err);
			free(made);
		}
	}
	ak_buf_free(&extra);
	free(ical);
	free(cal);
}

static void k_update(ak_span args, reply *r) { run_work(update_work, args, r); }

// delete: {"id", "occurrenceMs", "startMs", "span"}.
static void delete_work(job *j) {
	const char *uid = dsk_json_str(j->args, "id", ""), *span = dsk_json_str(j->args, "span", "all");
	int64_t occ = (int64_t)dsk_json_num(j->args, "occurrenceMs", 0);
	if (!occ) occ = (int64_t)dsk_json_num(j->args, "startMs", 0);
	char *ical, *cal;
	ECalClient *c = find_event(uid, &ical, &cal, &j->err);
	if (!c) return;
	master_t m = {.c = c};
	event_props(ical, master_prop, &m);
	if (!m.repeats || !strcmp(span, "all") || (!strcmp(span, "future") && occ <= m.start)) {
		remove_object(c, uid, NULL, MOD_ALL, &j->err);
	} else {
		char rid[64], rtz[256];
		rid_of(&m, occ, rid, sizeof rid, rtz, sizeof rtz);
		remove_object(c, uid, rid, !strcmp(span, "this") ? MOD_THIS : MOD_THIS_AND_FUTURE, &j->err);
	}
	free(ical);
	free(cal);
}

static void k_delete(ak_span args, reply *r) { run_work(delete_work, args, r); }

// createCalendar: {"title", "color"}: a calendar on this computer (EDS's
// local backend), as platform/calendar's Calendar.
static void create_calendar_work(job *j) {
	ESourceRegistry *r = registry(&j->err);
	if (!r) return;
	GError *ge = NULL;
	ESource *src = e_source_new(NULL, NULL, &ge);
	if (!src) {
		j->err = error_of(ge, "couldn't make the calendar");
		return;
	}
	const char *title = dsk_json_str(j->args, "title", ""), *color = dsk_json_str(j->args, "color", "");
	e_source_set_display_name(src, title);
	e_source_set_parent(src, "local-stub");
	ESourceExtension *x = e_source_get_extension(src, CALENDARS);
	e_source_backend_set_backend_name(x, "local");
	if (*color) e_source_selectable_set_color(x, color);
	if (!e_source_registry_commit_source_sync(r, src, NULL, &ge)) {
		j->err = error_of(ge, "couldn't make the calendar");
		g_object_unref(src);
		return;
	}
	ESource *parent = e_source_registry_ref_source(r, "local-stub");
	char *col = g_ascii_strdown(S(e_source_selectable_get_color(x)), -1);
	dsk_jw w = {0};
	dsk_jw_obj(&w);
	const char *keys[] = {"id", "title", "color", "source"};
	const char *vals[] = {e_source_get_uid(src), title, col, parent ? S(e_source_get_display_name(parent)) : ""};
	jw_strs(&w, keys, vals, AK_LEN(keys));
	dsk_jw_key(&w, "writable");
	dsk_jw_bool(&w, true);
	dsk_jw_end(&w);
	size_t n;
	char *json = dsk_jw_take(&w, &n);
	ak_buf_put(&j->out, json, n);
	free(json);
	g_free(col);
	if (parent) g_object_unref(parent);
	g_object_unref(src);
}

static void k_create_calendar(ak_span args, reply *r) { run_work(create_calendar_work, args, r); }

// deleteCalendar: {"id"}: a calendar EDS lets be removed, and its events.
static void delete_calendar_work(job *j) {
	ESourceRegistry *r = registry(&j->err);
	if (!r) return;
	const char *id = dsk_json_str(j->args, "id", "");
	ESource *src = *id ? e_source_registry_ref_source(r, id) : NULL;
	GError *ge = NULL;
	if (!src || !e_source_has_extension(src, CALENDARS))
		j->err = g_strdup("no such calendar");
	else if (!e_source_get_removable(src))
		j->err = g_strdup("this calendar can't be deleted: its account keeps it");
	else if (!e_source_remove_sync(src, NULL, &ge))
		j->err = error_of(ge, "couldn't delete the calendar");
	else if (cals)
		g_hash_table_remove(cals, id);
	if (src) g_object_unref(src);
}

static void k_delete_calendar(ak_span args, reply *r) { run_work(delete_calendar_work, args, r); }


static void add_event_work(job *j) {
	EClient *c = client(dsk_json_str(j->args, "calendarId", ""), false, &j->err);
	if (!c) return;
	char *uid = save_new((ECalClient *)c, j->args, (int64_t)dsk_json_num(j->args, "startMs", 0), (int64_t)dsk_json_num(j->args, "endMs", 0), NULL, NULL, 0, &j->err);
	if (uid) ak_buf_u8(&j->out, 1);
	free(uid);
}

// event_dates are an event's dates as the user's locale writes them
// (GLib's %x), with its times (the user's clock).
static char *format_ms(int64_t ms, const char *f, bool all_day) {
	GDateTime *dt;
	if (all_day) {  // the days, wherever the user is
		time_t t = (time_t)(ms / 1000);
		struct tm u;
		gmtime_r(&t, &u);
		dt = g_date_time_new_local(u.tm_year + 1900, u.tm_mon + 1, u.tm_mday, 0, 0, 0);
	} else {
		dt = g_date_time_new_from_unix_local(ms / 1000);
	}
	char *s = g_date_time_format(dt, f);
	g_date_time_unref(dt);
	return g_strstrip(s ? s : g_strdup(""));
}

static char *event_dates(int64_t start, int64_t end, bool all_day) {
	const char *clock = H.hour_cycle == 12 ? "%l:%M %p" : "%H:%M";
	char *out;
	if (all_day) {
		int64_t last = end - 24 * 3600 * 1000LL;
		char *a = format_ms(start, "%x", true);
		if (last <= start) return a;
		char *b = format_ms(last, "%x", true);
		out = g_strdup_printf("%s – %s", a, b);
		g_free(a);
		g_free(b);
		return out;
	}
	char *s = format_ms(start, "%x", false), *e = format_ms(end, "%x", false), *st = format_ms(start, clock, false), *et = format_ms(end, clock, false);
	if (!strcmp(s, e))
		out = g_strdup_printf("%s, %s – %s", s, st, et);
	else
		out = g_strdup_printf("%s, %s – %s, %s", s, st, e, et);
	g_free(s);
	g_free(e);
	g_free(st);
	g_free(et);
	return out;
}

// add_times are "add"'s start and end (ms) as the event is saved: no
// start, the next hour (all day: today); an end not after the start an
// hour after it (all day: the day after).
static void add_times(int64_t *start, int64_t *end, bool all_day) {
	const int64_t hour = 3600 * 1000LL, day = 24 * hour;
	time_t now = time(NULL);
	if (*start <= 0) {
		if (all_day) {
			struct tm l;
			localtime_r(&now, &l);
			struct tm u = {.tm_year = l.tm_year, .tm_mon = l.tm_mon, .tm_mday = l.tm_mday};
			*start = (int64_t)timegm(&u) * 1000;
		} else {
			*start = ((int64_t)now / 3600 + 1) * hour;
		}
		*end = *start;
	}
	if (all_day) {
		*start -= ((*start % day) + day) % day;
		*end -= ((*end % day) + day) % day;
		if (*end <= *start) *end = *start + day;
		return;
	}
	if (*end <= *start) *end = *start + hour;
}


static void k_add(ak_span args, reply *r) {
	dsk_json *e = dsk_json_parse(args.p, args.len);
	if (!e || e->type != DSK_JOBJ) {
		dsk_json_free(e);
		reply_err(r, "calendar.add: bad arguments");
		return;
	}
	bool all_day = dsk_json_bool(e, "allDay", false);
	int64_t start = (int64_t)dsk_json_num(e, "startMs", 0), end = (int64_t)dsk_json_num(e, "endMs", 0);
	add_times(&start, &end, all_day);
	// The times as saved: the event's JSON again, with them.
	dsk_jw w = {0};
	dsk_jw_obj(&w);
	for (size_t i = 0; i < e->n; i++) {
		if (!strcmp(e->keys[i], "startMs") || !strcmp(e->keys[i], "endMs")) continue;
		dsk_jw_key(&w, e->keys[i]);
		dsk_jw_value(&w, &e->kids[i]);
	}
	dsk_jw_key(&w, "startMs");
	dsk_jw_int(&w, start);
	dsk_jw_key(&w, "endMs");
	dsk_jw_int(&w, end);
	dsk_jw_end(&w);
	size_t n;
	char *json = dsk_jw_take(&w, &n);
	dsk_json_free(e);
	e = dsk_json_parse(json, n);
	free(json);
	const char *title = dsk_json_str(e, "title", "");
	char *dates = event_dates(start, end, all_day);
	const char *loc = dsk_json_str(e, "location", "");
	char *body = *loc ? g_strdup_printf("%s\n%s", dates, loc) : g_strdup(dates);
	job *j = new_job(add_event_work, r, ak_strn(NULL, 0));
	j->args = e;
	confirm(*title ? title : lx_word("newEvent"), body, lx_word("addToCalendar"), add_confirmed, j);
	g_free(dates);
	g_free(body);
}

// ---- Contacts: one by its UID, written ----

// find_contact finds uid's address book and its vCard (malloc'd, in
// *card) in the enabled address books: NULL if none has it (*err only if
// the books can't be listed).
static EBookClient *find_contact(const char *uid, char **card, char **err) {
	sources s = {0};
	*card = NULL;
	if (!list_sources(BOOKS, &s, err)) return NULL;
	EBookClient *found = NULL;
	for (uint32_t i = 0; i < s.len && !found && *uid; i++) {
		char *e = NULL;
		EClient *c = client(s.data[i].uid, true, &e);
		g_free(e);
		EContact *contact = NULL;
		if (!c || !e_book_client_get_contact_sync((EBookClient *)c, uid, &contact, NULL, NULL) || !contact) continue;
		char *v = e_vcard_to_string((EVCard *)contact, 1);  // EVC_FORMAT_VCARD_30
		*card = str_dup(ak_cstr(S(v)));
		g_free(v);
		g_object_unref(contact);
		found = (EBookClient *)c;
	}
	sources_free(&s);
	return found;
}

static EBookClient *must_find_contact(job *j, char **card) {
	EBookClient *c = find_contact(dsk_json_str(j->args, "id", ""), card, &j->err);
	if (!c && !j->err) j->err = g_strdup("no such contact");
	return c;
}

// vcard_rebuilt is a vCard without its properties named in drop (a group's
// too: item1.TEL), extra's in their place.
static char *vcard_rebuilt(const char *card, const char *const *drop, size_t ndrop, const char *extra) {
	char *u = unfold(card);
	ak_buf b = {0};
	ak_buf_printf(&b, "BEGIN:VCARD\r\nVERSION:3.0\r\n");
	for (char *line = u; *line;) {
		char *nl = strchr(line, '\n');
		size_t n = nl ? (size_t)(nl - line) : strlen(line);
		size_t k = 0, from = 0;
		while (k < n && line[k] != ';' && line[k] != ':') {
			if (line[k] == '.') from = k + 1;
			k++;
		}
		char name[64];
		size_t len = k - from < sizeof name - 1 ? k - from : sizeof name - 1;
		for (size_t i = 0; i < len; i++) name[i] = (char)g_ascii_toupper(line[from + i]);
		name[len] = 0;
		bool keep = n && strcmp(name, "BEGIN") && strcmp(name, "END") && strcmp(name, "VERSION");
		for (size_t d = 0; keep && d < ndrop; d++)
			if (!strcmp(name, drop[d])) keep = false;
		if (keep) {
			ak_buf_put(&b, line, n);
			ak_buf_printf(&b, "\r\n");
		}
		line = nl ? nl + 1 : line + n;
	}
	free(u);
	ak_buf_printf(&b, "%sEND:VCARD\r\n", extra);
	char *out = str_dup(ak_strn(b.data, b.len));
	ak_buf_free(&b);
	return out;
}

static bool save_card(EBookClient *c, const char *card, char **err) {
	EContact *contact = e_contact_new_from_vcard(card);
	if (!contact) {
		*err = g_strdup("not a vCard");
		return false;
	}
	GError *ge = NULL;
	bool ok = e_book_client_modify_contact_sync(c, contact, 0, NULL, &ge);
	g_object_unref(contact);
	if (!ok) *err = error_of(ge, "couldn't save the contact");
	return ok;
}

static void contact_work(job *j) {
	char *card;
	if (!find_contact(dsk_json_str(j->args, "id", ""), &card, &j->err)) return;  // none: empty
	contact_t c = contact_of(card);
	ak_buf_put(&j->out, c.json, strlen(c.json));
	contact_free(&c);
	free(card);
}

static void c_contact(ak_span args, reply *r) { run_work(contact_work, args, r); }

// create: a contact's JSON, saved in the default address book without
// asking: its UID.
static void create_contact_work(job *j) {
	EClient *c = client(NULL, true, &j->err);
	if (!c) return;
	ak_buf card = {0};
	lx_vcard(&card, j->args);
	EContact *contact = e_contact_new_from_vcard(lx_buf_cstr(&card));
	ak_buf_free(&card);
	if (!contact) {
		j->err = g_strdup("not a vCard");
		return;
	}
	char *uid = NULL;
	GError *e = NULL;
	if (!e_book_client_add_contact_sync((EBookClient *)c, contact, 0, &uid, NULL, &e))
		j->err = error_of(e, "couldn't save the contact");
	else
		ak_buf_put(&j->out, S(uid), strlen(S(uid)));
	g_free(uid);
	g_object_unref(contact);
}

static void c_create(ak_span args, reply *r) { run_work(create_contact_work, args, r); }

// update: the contact of the JSON's id, its names, organization, title,
// phones, emails, addresses, birthday and note the JSON's (its PHOTO and
// the rest of its vCard kept).
static void update_contact_work(job *j) {
	char *card;
	EBookClient *c = must_find_contact(j, &card);
	if (!c) return;
	static const char *const drop[] = {"N", "FN", "NICKNAME", "ORG", "TITLE", "TEL", "EMAIL", "ADR", "BDAY", "NOTE", "X-EVOLUTION-FILE-AS"};
	ak_buf props = {0};
	lx_vcard_props(&props, j->args);
	char *t = vcard_rebuilt(card, drop, AK_LEN(drop), lx_buf_cstr(&props));
	save_card(c, t, &j->err);
	free(t);
	ak_buf_free(&props);
	free(card);
}

static void c_update(ak_span args, reply *r) { run_work(update_contact_work, args, r); }

static void delete_contact_work(job *j) {
	char *card;
	EBookClient *c = must_find_contact(j, &card);
	if (!c) return;
	GError *ge = NULL;
	if (!e_book_client_remove_contact_by_uid_sync(c, dsk_json_str(j->args, "id", ""), 0, NULL, &ge)) j->err = error_of(ge, "couldn't delete the contact");
	free(card);
}

static void c_delete(ak_span args, reply *r) { run_work(delete_contact_work, args, r); }

// image_type is a picture's type by its first bytes (JPEG when unknown).
static const char *image_type(const uint8_t *p, size_t n) {
	if (n >= 8 && !memcmp(p, "\x89PNG", 4)) return "PNG";
	if (n >= 6 && !memcmp(p, "GIF8", 4)) return "GIF";
	if (n >= 12 && !memcmp(p + 4, "ftyp", 4) && (!memcmp(p + 8, "heic", 4) || !memcmp(p + 8, "heix", 4) || !memcmp(p + 8, "mif1", 4))) return "HEIC";
	if (n >= 12 && !memcmp(p, "RIFF", 4) && !memcmp(p + 8, "WEBP", 4)) return "WEBP";
	return "JPEG";
}

typedef struct {
	uint8_t *data;
	size_t len;
	bool gfree;  // g_free'd, else free'd
} photo_t;

static bool photo_prop(void *ctx, const vprop *p) {
	photo_t *ph = ctx;
	char enc[32], value[32];
	param(p, "ENCODING", enc, sizeof enc);
	param(p, "VALUE", value, sizeof value);
	gsize n = 0;
	if (!g_ascii_strcasecmp(enc, "b") || !g_ascii_strcasecmp(enc, "BASE64")) {
		ph->data = g_base64_decode(p->raw, &n);
		ph->gfree = true;
	} else if (!g_ascii_strncasecmp(p->raw, "data:", 5)) {
		const char *b = strstr(p->raw, ";base64,");
		if (b) {
			ph->data = g_base64_decode(b + 8, &n);
			ph->gfree = true;
		}
	} else if (!g_ascii_strncasecmp(p->raw, "file:", 5)) {
		char *path = g_filename_from_uri(p->raw, NULL, NULL);
		if (path) {
			size_t len = 0;
			ph->data = (uint8_t *)dsk_read_file(path, &len);
			n = len;
			g_free(path);
		}
	}
	ph->len = ph->data ? n : 0;
	return false;
}

// photo_of is a vCard's PHOTO's bytes: inline (base64, a data: URI) or the
// file a file: URI names.
static photo_t photo_of(const char *card) {
	photo_t ph = {0};
	char *u = unfold(card), *at = u;
	vprop p;
	while (next_prop(&at, &p))
		if (!strcmp(p.name, "PHOTO") && *p.raw) {
			photo_prop(&ph, &p);
			break;
		}
	free(u);
	return ph;
}

static void photo_free(photo_t *ph) {
	if (ph->gfree)
		g_free(ph->data);
	else
		free(ph->data);
}

// image: {"id", "thumbnail"}: the contact's picture as a file in the
// caches' folder j->text names ("" if it has none). EDS keeps one size.
static void image_work(job *j) {
	char *card;
	EBookClient *c = must_find_contact(j, &card);
	if (!c) return;
	photo_t ph = photo_of(card);
	free(card);
	if (!ph.len) {
		photo_free(&ph);
		return;  // none: ""
	}
	const char *type = image_type(ph.data, ph.len);
	char *uid = g_strdup(dsk_json_str(j->args, "id", ""));
	for (char *s = uid; *s; s++)
		if (!((*s >= 'a' && *s <= 'z') || (*s >= 'A' && *s <= 'Z') || (*s >= '0' && *s <= '9') || *s == '-')) *s = '_';
	char *name = g_strdup_printf("%s.%s", uid, !strcmp(type, "JPEG") ? "jpg" : type);
	char *lower = g_ascii_strdown(name, -1);
	char *path = dsk_join(j->text, lower);
	if (!dsk_mkdirs(j->text) || !dsk_write_file(path, ph.data, ph.len))
		j->err = g_strdup_printf("couldn't write %s", path);
	else
		ak_buf_put(&j->out, path, strlen(path));
	free(path);
	g_free(lower);
	g_free(name);
	g_free(uid);
	photo_free(&ph);
}

static void c_image(ak_span args, reply *r) {
	job *j = new_job(image_work, r, args);
	j->text = dsk_join(lx_cache_dir(), "asuka-contacts");
	run_job(j);
}

// setImage: {"id", "path"}: the file's bytes the contact's inline PHOTO;
// "" takes it away.
static void set_image_work(job *j) {
	char *card;
	EBookClient *c = must_find_contact(j, &card);
	if (!c) return;
	const char *path = dsk_json_str(j->args, "path", "");
	ak_buf extra = {0};
	if (*path) {
		size_t n = 0;
		char *data = dsk_read_file(path, &n);
		if (!data) {
			j->err = g_strdup_printf("couldn't read %s", path);
			free(card);
			return;
		}
		gchar *b64 = g_base64_encode((const guchar *)data, n);
		ak_buf_printf(&extra, "PHOTO;ENCODING=b;TYPE=%s:%s\r\n", image_type((const uint8_t *)data, n), b64);
		g_free(b64);
		free(data);
	}
	static const char *const drop[] = {"PHOTO"};
	char *t = vcard_rebuilt(card, drop, AK_LEN(drop), lx_buf_cstr(&extra));
	save_card(c, t, &j->err);
	free(t);
	ak_buf_free(&extra);
	free(card);
}

static void c_set_image(ak_span args, reply *r) { run_work(set_image_work, args, r); }

// ---- Changes ----

// Each kind's waiting call (main thread): [0] the address books', [1] the
// calendars'.
typedef struct {
	reply *waiting;
	bool pending, watching;
} watch_t;

static watch_t watches[2];
static GHashTable *viewed;  // "b:"/"c:" and a source's UID, of the views made (EDS's thread)
static AK_VEC(gpointer) views;  // kept while the app runs (EDS's thread)
static bool registry_watched;

static void changed(int k) {
	watch_t *w = &watches[k];
	reply *r = w->waiting;
	if (!r) {
		w->pending = true;
		return;
	}
	w->waiting = NULL;
	reply_ok(r, NULL, 0);
}

static gboolean changed_later(gpointer data) {
	changed(GPOINTER_TO_INT(data));
	return 0;
}

// A view's objects-added, -modified, -removed, on whichever thread its
// client's context is: told on the main one.
static void on_objects(gpointer view, gpointer objects, gpointer data) {
	(void)view;
	(void)objects;
	g_idle_add_full(G_PRIORITY_DEFAULT, changed_later, data, NULL);
}

static void watch(int k);

static gboolean sources_later(gpointer data) {
	(void)data;
	for (int k = 0; k < 2; k++)
		if (watches[k].watching) {
			changed(k);
			watch(k);  // a view of a source that came
		}
	return 0;
}

static void on_source(gpointer registry, gpointer source, gpointer data) {
	(void)registry;
	(void)source;
	(void)data;
	g_idle_add_full(G_PRIORITY_DEFAULT, sources_later, NULL, NULL);
}

// watch_work makes a view of each enabled source of the kind that has
// none, telling only what changes from now on.
static void watch_work(job *j) {
	int k = j->book ? 0 : 1;
	sources s = {0};
	if (!list_sources(j->book ? BOOKS : CALENDARS, &s, &j->err)) return;
	if (!registry_watched && reg) {
		registry_watched = true;
		static const char *const sigs[] = {"source-added", "source-removed", "source-enabled", "source-disabled"};
		for (size_t i = 0; i < AK_LEN(sigs); i++) g_signal_connect(reg, sigs[i], on_source, NULL);
	}
	if (!viewed) viewed = g_hash_table_new_full(g_str_hash, g_str_equal, g_free, NULL);
	for (uint32_t i = 0; i < s.len; i++) {
		char *key = g_strdup_printf("%c:%s", j->book ? 'b' : 'c', s.data[i].uid);
		char *e = NULL;
		EClient *c = g_hash_table_contains(viewed, key) ? NULL : client(s.data[i].uid, j->book, &e);
		g_free(e);
		gpointer view = NULL;
		GError *ge = NULL;
		bool ok = c && (j->book ? e_book_client_get_view_sync((EBookClient *)c, "(contains \"x-evolution-any-field\" \"\")", (EBookClientView **)&view, NULL, &ge)
		                        : e_cal_client_get_view_sync((ECalClient *)c, "#t", (ECalClientView **)&view, NULL, &ge));
		if (ge) g_error_free(ge);
		if (!ok || !view) {
			g_free(key);
			continue;
		}
		// Not what's there now: what changes.
		if (j->book)
			e_book_client_view_set_flags(view, 0, NULL);
		else
			e_cal_client_view_set_flags(view, 0, NULL);
		static const char *const sigs[] = {"objects-added", "objects-modified", "objects-removed"};
		for (size_t n = 0; n < AK_LEN(sigs); n++) g_signal_connect(view, sigs[n], on_objects, GINT_TO_POINTER(k));
		if (j->book)
			e_book_client_view_start(view, NULL);
		else
			e_cal_client_view_start(view, NULL);
		ak_vec_push(&views, view);
		g_hash_table_add(viewed, key);
	}
	sources_free(&s);
}

static void watch_done(job *j) {
	if (j->err) watches[j->book ? 0 : 1].watching = false;  // asked again: tried again
	job_free(j);
}

static void watch(int k) {
	job *j = new_job(watch_work, NULL, ak_strn(NULL, 0));
	j->done = watch_done;
	j->book = k == 0;
	run_job(j);
}

static void next_change(int k, reply *r) {
	watch_t *w = &watches[k];
	if (w->pending) {
		w->pending = false;
		reply_ok(r, NULL, 0);
	} else {
		if (w->waiting) reply_err(w->waiting, "stopped");  // one at a time
		w->waiting = r;
	}
	if (!w->watching && (k == 0 ? load_book() : load_cal())) {
		w->watching = true;
		watch(k);
	}
}

static void stop_changes(int k, ak_span args, reply *r) {
	watch_t *w = &watches[k];
	if (args.len == strlen("nextChange") && !memcmp(args.p, "nextChange", args.len) && w->waiting) {
		reply *old = w->waiting;
		w->waiting = NULL;
		reply_err(old, "stopped");
	}
	reply_ok(r, NULL, 0);
}

static void contacts_next(ak_span args, reply *r) {
	(void)args;
	next_change(0, r);
}

static void contacts_stop(ak_span args, reply *r) { stop_changes(0, args, r); }

static void calendar_next(ak_span args, reply *r) {
	(void)args;
	next_change(1, r);
}

static void calendar_stop(ak_span args, reply *r) { stop_changes(1, args, r); }

// ---- The methods: EDS's or system.c's ----

#define EITHER(fn, book, eds, fallback) \
	static void fn(ak_span args, reply *r) { either(book, eds, fallback, args, r); }

EITHER(contacts_request, true, c_request, lx_contacts_request)
EITHER(contacts_list, true, c_list, lx_contacts_list)
EITHER(contacts_contact, true, c_contact, lx_contacts_list)
EITHER(contacts_pick, true, c_pick, lx_contacts_pick)
EITHER(contacts_add, true, c_add, lx_contacts_add)
EITHER(contacts_create, true, c_create, lx_contacts_list)
EITHER(contacts_update, true, c_update, lx_contacts_list)
EITHER(contacts_delete, true, c_delete, lx_contacts_list)
EITHER(contacts_image, true, c_image, lx_contacts_list)
EITHER(contacts_set_image, true, c_set_image, lx_contacts_list)
EITHER(calendar_request, false, c_request, lx_calendar_request)
EITHER(calendar_calendars, false, k_calendars, lx_calendar_not_allowed)
EITHER(calendar_events, false, k_events, lx_calendar_not_allowed)
EITHER(calendar_event, false, k_event, lx_calendar_not_allowed)
EITHER(calendar_add, false, k_add, lx_calendar_add)
EITHER(calendar_create, false, k_create, lx_calendar_not_allowed)
EITHER(calendar_update, false, k_update, lx_calendar_not_allowed)
EITHER(calendar_delete, false, k_delete, lx_calendar_not_allowed)
EITHER(calendar_create_calendar, false, k_create_calendar, lx_calendar_not_allowed)
EITHER(calendar_delete_calendar, false, k_delete_calendar, lx_calendar_not_allowed)

static const method_t methods[] = {
	{"contacts", "request", contacts_request},
	{"contacts", "list", contacts_list},
	{"contacts", "contact", contacts_contact},
	{"contacts", "pick", contacts_pick},
	{"contacts", "add", contacts_add},
	{"contacts", "create", contacts_create},
	{"contacts", "update", contacts_update},
	{"contacts", "delete", contacts_delete},
	{"contacts", "image", contacts_image},
	{"contacts", "setImage", contacts_set_image},
	{"contacts", "nextChange", contacts_next},
	{"contacts", "stop", contacts_stop},
	{"calendar", "request", calendar_request},
	{"calendar", "calendars", calendar_calendars},
	{"calendar", "events", calendar_events},
	{"calendar", "event", calendar_event},
	{"calendar", "add", calendar_add},
	{"calendar", "create", calendar_create},
	{"calendar", "update", calendar_update},
	{"calendar", "delete", calendar_delete},
	{"calendar", "createCalendar", calendar_create_calendar},
	{"calendar", "deleteCalendar", calendar_delete_calendar},
	{"calendar", "nextChange", calendar_next},
	{"calendar", "stop", calendar_stop},
};

void lx_eds_modules(void) { lx_register_methods(methods, AK_LEN(methods)); }
