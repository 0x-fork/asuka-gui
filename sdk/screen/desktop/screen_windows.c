// platform/screen on Windows: the monitors attached to the desktop
// (EnumDisplayMonitors, GetMonitorInfo), each at its effective DPI, named
// by its EDID (QueryDisplayConfig) and at its current mode's refresh
// rate. A change is WM_DISPLAYCHANGE, WM_SETTINGCHANGE (the work area) or
// WM_DPICHANGED, which the system window hears; the displays are read
// again then, and again a moment later, as some changes settle after the
// message. Capture is kept out with WDA_EXCLUDEFROMCAPTURE on the app's
// windows, those that show later too. A capture copies the monitor's
// pixels from the screen (BitBlt with CAPTUREBLT, so layered windows are
// in it), in physical pixels, and writes them as a PNG (WIC) on a thread
// of its own. The windows are those Alt+Tab shows; a window's picture
// and the recordings are Windows.Graphics.Capture's frames (the system's
// picker when the app names no window), a recording's encoded by Media
// Foundation's sink writer. Main thread, but the captures' work.
#include "asuka_windows.h"
#include <d3d11.h>
#include "screen.asuka.h"

#include <stdatomic.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#ifndef WM_DPICHANGED
#define WM_DPICHANGED 0x02E0
#endif

typedef struct {
	wchar_t device[32];
	RECT bounds, work;
	int dpi;
	bool primary;
	char *name;
	double hz;
} monitor;

typedef struct {
	monitor *m;
	size_t n, cap;
} monitors;

static int monitor_dpi(HMONITOR h) {
	static HRESULT(WINAPI * get)(HMONITOR, int, UINT *, UINT *);
	static bool loaded;
	if (!loaded) {
		loaded = true;
		HMODULE shcore = LoadLibraryExW(L"shcore.dll", NULL, LOAD_LIBRARY_SEARCH_SYSTEM32);
		if (shcore) *(FARPROC *)&get = GetProcAddress(shcore, "GetDpiForMonitor");
	}
	UINT x = 0, y = 0;
	if (get && get(h, 0, &x, &y) == S_OK && x) return (int)x;  // MDT_EFFECTIVE_DPI
	HDC dc = GetDC(NULL);
	int d = GetDeviceCaps(dc, LOGPIXELSX);
	ReleaseDC(NULL, dc);
	return d ? d : 96;
}

static BOOL CALLBACK each(HMONITOR h, HDC dc, LPRECT r, LPARAM p) {
	monitors *ms = (monitors *)p;
	MONITORINFOEXW mi;
	memset(&mi, 0, sizeof mi);
	mi.cbSize = sizeof mi;
	if (!GetMonitorInfoW(h, (MONITORINFO *)&mi)) return TRUE;
	if (ms->n == ms->cap) {
		ms->cap = ms->cap ? ms->cap * 2 : 4;
		ms->m = realloc(ms->m, ms->cap * sizeof *ms->m);
	}
	monitor *m = &ms->m[ms->n++];
	memset(m, 0, sizeof *m);
	wcsncpy(m->device, mi.szDevice, 31);
	m->bounds = mi.rcMonitor;
	m->work = mi.rcWork;
	m->dpi = monitor_dpi(h);
	m->primary = (mi.dwFlags & MONITORINFOF_PRIMARY) != 0;
	return TRUE;
}

// names fills the monitors' names and refresh rates from the active
// display paths (QueryDisplayConfig), by their sources' GDI names.
static void names(monitors *ms) {
	UINT32 np = 0, nm = 0;
	DISPLAYCONFIG_PATH_INFO *paths = NULL;
	DISPLAYCONFIG_MODE_INFO *modes = NULL;
	LONG r = ERROR_INSUFFICIENT_BUFFER;
	for (int i = 0; i < 3 && r == ERROR_INSUFFICIENT_BUFFER; i++) {  // the configuration can change between the calls
		if (GetDisplayConfigBufferSizes(QDC_ONLY_ACTIVE_PATHS, &np, &nm) != ERROR_SUCCESS || np == 0) return;
		free(paths);
		free(modes);
		paths = calloc(np, sizeof *paths);
		modes = calloc(nm ? nm : 1, sizeof *modes);
		r = QueryDisplayConfig(QDC_ONLY_ACTIVE_PATHS, &np, paths, &nm, modes, NULL);
	}
	for (UINT32 i = 0; r == ERROR_SUCCESS && i < np; i++) {
		DISPLAYCONFIG_SOURCE_DEVICE_NAME src;
		memset(&src, 0, sizeof src);
		src.header.type = DISPLAYCONFIG_DEVICE_INFO_GET_SOURCE_NAME;
		src.header.size = sizeof src;
		src.header.adapterId = paths[i].sourceInfo.adapterId;
		src.header.id = paths[i].sourceInfo.id;
		if (DisplayConfigGetDeviceInfo(&src.header) != ERROR_SUCCESS) continue;
		DISPLAYCONFIG_TARGET_DEVICE_NAME tgt;
		memset(&tgt, 0, sizeof tgt);
		tgt.header.type = DISPLAYCONFIG_DEVICE_INFO_GET_TARGET_NAME;
		tgt.header.size = sizeof tgt;
		tgt.header.adapterId = paths[i].targetInfo.adapterId;
		tgt.header.id = paths[i].targetInfo.id;
		bool named = DisplayConfigGetDeviceInfo(&tgt.header) == ERROR_SUCCESS && tgt.monitorFriendlyDeviceName[0];
		bool internal = paths[i].targetInfo.outputTechnology == DISPLAYCONFIG_OUTPUT_TECHNOLOGY_INTERNAL;
		DISPLAYCONFIG_RATIONAL rate = paths[i].targetInfo.refreshRate;
		for (size_t k = 0; k < ms->n; k++) {
			monitor *m = &ms->m[k];
			if (m->name || wcscmp(m->device, src.viewGdiDeviceName) != 0) continue;  // a clone's second target: the first's
			if (named) m->name = asuka_narrow(tgt.monitorFriendlyDeviceName, -1);
			else if (internal) m->name = asuka_strdup("Built-in Display");
			if (rate.Denominator) m->hz = (int)((double)rate.Numerator / rate.Denominator * 100 + 0.5) / 100.0;
		}
	}
	free(paths);
	free(modes);
}

static int cmp(const void *a, const void *b) {
	const monitor *x = a, *y = b;
	if (x->primary != y->primary) return x->primary ? -1 : 1;
	return wcscmp(x->device, y->device);
}

// read_displays places the monitors in points: each one's origin is its
// top left corner in pixels over the smallest scale of the monitors, and
// it goes on in its own scale (its size, its work area's place in it), so
// monitors never overlap.
static screen_list_Display read_displays(void) {
	monitors ms = {0};
	EnumDisplayMonitors(NULL, NULL, each, (LPARAM)&ms);
	names(&ms);
	qsort(ms.m, ms.n, sizeof *ms.m, cmp);
	screen_list_Display out = {calloc(ms.n ? ms.n : 1, sizeof *out.data), ms.n};
	double least = 0;
	for (size_t i = 0; i < ms.n; i++) {
		double s = ms.m[i].dpi / 96.0;
		if (least == 0 || s < least) least = s;
	}
	for (size_t i = 0; i < ms.n; i++) {
		monitor *m = &ms.m[i];
		if (!m->name) {
			DISPLAY_DEVICEW dd;
			memset(&dd, 0, sizeof dd);
			dd.cb = sizeof dd;
			m->name = EnumDisplayDevicesW(m->device, 0, &dd, 0) ? asuka_narrow(dd.DeviceString, -1) : asuka_strdup("");
		}
		if (m->hz == 0) {
			DEVMODEW dm;
			memset(&dm, 0, sizeof dm);
			dm.dmSize = sizeof dm;
			if (EnumDisplaySettingsW(m->device, ENUM_CURRENT_SETTINGS, &dm) && dm.dmDisplayFrequency > 1) m->hz = dm.dmDisplayFrequency;
		}
		double k = m->dpi / 96.0;
		double x = m->bounds.left / least, y = m->bounds.top / least;
		screen_Display *d = &out.data[i];
		d->id = asuka_narrow(m->device, -1);
		d->name = m->name;
		d->bounds = (screen_Rect){x, y, (m->bounds.right - m->bounds.left) / k, (m->bounds.bottom - m->bounds.top) / k};
		d->workArea = (screen_Rect){x + (m->work.left - m->bounds.left) / k, y + (m->work.top - m->bounds.top) / k, (m->work.right - m->work.left) / k,
		                            (m->work.bottom - m->work.top) / k};
		d->scale = k;
		d->refreshRate = m->hz;
		d->primary = m->primary;
	}
	free(ms.m);
	return out;
}

static screen_list_Display s_displays(screen_Screens *self, asuka_error *err) { return read_displays(); }

typedef struct {
	screen_fn_list_Display changed;
	asuka_call *call;
	int id;
	UINT_PTR timer;
	screen_list_Display last;
	bool first;
} watcher;

static bool same(const screen_list_Display *a, const screen_list_Display *b) {
	if (a->len != b->len) return false;
	for (size_t i = 0; i < a->len; i++) {
		const screen_Display *x = &a->data[i], *y = &b->data[i];
		if (strcmp(x->id, y->id) || strcmp(x->name, y->name) || memcmp(&x->bounds, &y->bounds, sizeof x->bounds) ||
		    memcmp(&x->workArea, &y->workArea, sizeof x->workArea) || x->scale != y->scale || x->refreshRate != y->refreshRate || x->primary != y->primary)
			return false;
	}
	return true;
}

static void report(watcher *w) {
	screen_list_Display ds = read_displays();
	if (!w->first && same(&ds, &w->last)) {
		screen_list_Display_free(&ds);
		return;
	}
	w->first = false;
	screen_list_Display_free(&w->last);
	w->last = ds;
	screen_fn_list_Display_call(w->changed, ds);
}

static watcher *settling;  // the watcher the timer reads again for (one timer per change, the last)

static void CALLBACK again(HWND hwnd, UINT m, UINT_PTR id, DWORD t) {
	KillTimer(NULL, id);
	if (settling && settling->timer == id) {
		settling->timer = 0;
		report(settling);
	}
}

static void on_message(void *ctx, UINT m, WPARAM wp, LPARAM lp) {
	watcher *w = ctx;
	if (m != WM_DISPLAYCHANGE && m != WM_SETTINGCHANGE && m != WM_DPICHANGED) return;
	report(w);
	if (w->timer) KillTimer(NULL, w->timer);
	w->timer = SetTimer(NULL, 0, 250, again);
	settling = w;
}

static void stop(void *p) {
	watcher *w = p;
	asuka_win_system_message_stop(w->id);
	if (w->timer) KillTimer(NULL, w->timer);
	if (settling == w) settling = NULL;
	screen_list_Display_free(&w->last);
	asuka_error e = {0};
	asuka_error_cancelled(&e);
	asuka_call_fail(w->call, &e);
	free(w);
}

static void s_watch(screen_Screens *self, screen_fn_list_Display f, asuka_call *call) {
	watcher *w = calloc(1, sizeof *w);
	w->changed = f;
	w->call = call;
	w->first = true;
	w->id = asuka_win_system_message(on_message, w);
	report(w);
	asuka_call_on_cancel(call, stop, w);
}

static void s_lock(screen_Screens *self, screen_Orientation o, asuka_error *err) {}
static void s_bars(screen_Screens *self, screen_BarStyle s, bool a, bool b, asuka_error *err) {}

static struct {
	bool on;
	HWINEVENTHOOK hook;
} capture;

static void exclude(HWND hwnd, bool on) {
	static BOOL(WINAPI * set)(HWND, DWORD);
	static bool loaded;
	if (!loaded) {
		loaded = true;
		*(FARPROC *)&set = GetProcAddress(GetModuleHandleW(L"user32.dll"), "SetWindowDisplayAffinity");
	}
	if (!set) return;
	DWORD a = 0;  // WDA_NONE
	if (on) {
		OSVERSIONINFOW v = {sizeof v};
		RTL_OSVERSIONINFOW rv = {sizeof rv};
		LONG(WINAPI * rtl)(RTL_OSVERSIONINFOW *) = NULL;
		*(FARPROC *)&rtl = GetProcAddress(GetModuleHandleW(L"ntdll.dll"), "RtlGetVersion");
		DWORD build = rtl && rtl(&rv) == 0 ? rv.dwBuildNumber : 0;
		(void)v;
		a = build >= 19041 ? 0x11 : 0x01;  // WDA_EXCLUDEFROMCAPTURE, else WDA_MONITOR
	}
	set(hwnd, a);
}

static BOOL CALLBACK each_window(HWND hwnd, LPARAM on) {
	if (IsWindowVisible(hwnd)) exclude(hwnd, on != 0);
	return TRUE;
}

// shown: the windows that show later too (a sheet, a Window).
static void CALLBACK shown(HWINEVENTHOOK h, DWORD ev, HWND hwnd, LONG obj, LONG child, DWORD thread, DWORD t) {
	if (obj != OBJID_WINDOW || child != CHILDID_SELF) return;
	if (capture.on && GetAncestor(hwnd, GA_ROOT) == hwnd) exclude(hwnd, true);
}

static void s_capture(screen_Screens *self, bool on, asuka_error *err) {
	capture.on = on;
	EnumThreadWindows(GetCurrentThreadId(), each_window, on);
	if (on && !capture.hook) {
		capture.hook = SetWinEventHook(EVENT_OBJECT_SHOW, EVENT_OBJECT_SHOW, NULL, shown, GetCurrentProcessId(), 0, WINEVENT_OUTOFCONTEXT);
	} else if (!on && capture.hook) {
		UnhookWinEvent(capture.hook);
		capture.hook = NULL;
	}
}

static void stop_shots(void *call) {
	asuka_error e = {0};
	asuka_error_cancelled(&e);
	asuka_call_fail(call, &e);
}

// A desktop doesn't tell an app of its screenshots: it waits for the end.
static void s_shots(screen_Screens *self, screen_fn_int taken, asuka_call *call) { asuka_call_on_cancel(call, stop_shots, call); }

// The display's brightness is the user's to set on a desktop: the app
// neither sets nor reads it.
static void s_set_brightness(screen_Screens *self, double level, asuka_error *err) { (void)self, (void)level, (void)err; }
static double s_brightness(screen_Screens *self, asuka_error *err) { (void)self, (void)err; return -1; }

// ---- Capture ----

// physical has the calling thread see the monitors in physical pixels
// (per-monitor aware, as the host makes the process), returning what it
// saw them in before, for unphysical: NULL where Windows can't (before
// 10's 1607, where a process that's aware is so on every thread).
typedef DPI_AWARENESS_CONTEXT(WINAPI *set_thread_dpi)(DPI_AWARENESS_CONTEXT);
static set_thread_dpi thread_dpi(void) {
	static set_thread_dpi set;
	static atomic_bool loaded;
	if (!atomic_load(&loaded)) {
		*(FARPROC *)&set = GetProcAddress(GetModuleHandleW(L"user32.dll"), "SetThreadDpiAwarenessContext");
		atomic_store(&loaded, true);
	}
	return set;
}
static DPI_AWARENESS_CONTEXT physical(void) {
	set_thread_dpi set = thread_dpi();
	return set ? set(DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2) : NULL;
}
static void unphysical(DPI_AWARENESS_CONTEXT was) {
	set_thread_dpi set = thread_dpi();
	if (set && was) set(was);
}

typedef struct {
	const wchar_t *device;  // NULL: the primary
	RECT r;
	bool found;
} finding;

static BOOL CALLBACK find_each(HMONITOR h, HDC dc, LPRECT r, LPARAM p) {
	finding *f = (finding *)p;
	MONITORINFOEXW mi;
	memset(&mi, 0, sizeof mi);
	mi.cbSize = sizeof mi;
	if (!GetMonitorInfoW(h, (MONITORINFO *)&mi)) return TRUE;
	if (f->device ? wcscmp(mi.szDevice, f->device) != 0 : !(mi.dwFlags & MONITORINFOF_PRIMARY)) return TRUE;
	f->r = mi.rcMonitor;
	f->found = true;
	return FALSE;
}

// find_monitor is the rectangle of the monitor whose device name is
// display ("": the primary), in physical pixels, in the virtual screen's
// coordinates: false if none is.
static bool find_monitor(const char *display, RECT *r) {
	finding f = {0};
	wchar_t *w = display && *display ? asuka_wide(display) : NULL;
	f.device = w;
	DPI_AWARENESS_CONTEXT was = physical();
	EnumDisplayMonitors(NULL, NULL, find_each, (LPARAM)&f);
	unphysical(was);
	free(w);
	*r = f.r;
	return f.found && f.r.right > f.r.left && f.r.bottom > f.r.top;
}

// shot_path is a new file's name in the app's caches (dir), made unique
// by the time, the process and a count.
static char *shot_path(const char *dir) {
	static atomic_uint count;
	char *sub = asuka_sprintf("%s\\asuka-screen", dir);
	wchar_t *w = asuka_wide(sub);
	CreateDirectoryW(w, NULL);  // there already, or made
	free(w);
	FILETIME ft;
	GetSystemTimeAsFileTime(&ft);
	unsigned long long t = ((unsigned long long)ft.dwHighDateTime << 32) | ft.dwLowDateTime;
	char *path = asuka_sprintf("%s\\capture-%llx-%lx-%x.png", sub, t, (unsigned long)GetCurrentProcessId(), atomic_fetch_add(&count, 1) + 1);
	free(sub);
	return path;
}

// shoot captures the display ("": the primary) as a PNG in dir: its path
// (malloc's), or NULL with err set (CaptureError.notAvailable when
// there's no such display). Any thread; *width and *height its pixels.
static char *shoot(const char *display, const char *dir, int *width, int *height, asuka_error *err) {
	RECT r;
	if (!find_monitor(display, &r)) {
		asuka_error_declared(err, screen_CaptureError_notAvailable);
		return NULL;
	}
	int w = r.right - r.left, h = r.bottom - r.top;
	DPI_AWARENESS_CONTEXT was = physical();  // the screen's DC in physical pixels too
	HDC screen = GetDC(NULL);
	HDC mem = screen ? CreateCompatibleDC(screen) : NULL;
	BITMAPINFO bi;
	memset(&bi, 0, sizeof bi);
	bi.bmiHeader.biSize = sizeof bi.bmiHeader;
	bi.bmiHeader.biWidth = w;
	bi.bmiHeader.biHeight = -h;  // top down
	bi.bmiHeader.biPlanes = 1;
	bi.bmiHeader.biBitCount = 32;
	bi.bmiHeader.biCompression = BI_RGB;
	void *bits = NULL;
	HBITMAP bmp = mem ? CreateDIBSection(screen, &bi, DIB_RGB_COLORS, &bits, NULL, 0) : NULL;
	bool copied = false;
	if (bmp && bits) {
		HGDIOBJ old = SelectObject(mem, bmp);
		copied = BitBlt(mem, 0, 0, w, h, screen, r.left, r.top, SRCCOPY | CAPTUREBLT) != 0;
		GdiFlush();
		SelectObject(mem, old);
	}
	DWORD why = copied ? 0 : GetLastError();
	if (mem) DeleteDC(mem);
	if (screen) ReleaseDC(NULL, screen);
	unphysical(was);
	if (!copied) {
		if (bmp) DeleteObject(bmp);
		asuka_win_fail(err, HRESULT_FROM_WIN32(why ? why : ERROR_ACCESS_DENIED), "screen: can't copy the screen");
		return NULL;
	}
	uint8_t *px = bits;
	for (size_t i = 0, n = (size_t)w * h * 4; i < n; i += 4) px[i + 3] = 255;  // GDI leaves alpha 0: opaque
	asuka_bytes png = {0};
	bool encoded = asuka_win_png((UINT)w, (UINT)h, px, &png);
	DeleteObject(bmp);
	if (!encoded) {
		asuka_error_failed(err, "screen", 0, "screen: can't encode the capture as a PNG");
		return NULL;
	}
	char *path = shot_path(dir);
	wchar_t *wp = asuka_wide(path);
	FILE *f = _wfopen(wp, L"wb");
	free(wp);
	bool ok = f && fwrite(png.data, 1, png.len, f) == png.len;
	if (f && fclose(f) != 0) ok = false;
	free(png.data);
	if (!ok) {
		asuka_error_failed(err, "screen", 0, "screen: can't write %s", path);
		free(path);
		return NULL;
	}
	*width = w;
	*height = h;
	return path;
}

typedef struct {
	asuka_call *call;
	char *display, *dir;
} shot;

static void shoot_off_main(void *p) {
	shot *s = p;
	asuka_error err = {0};
	int w, h;
	char *path = shoot(s->display, s->dir, &w, &h, &err);
	if (path) screen_Screens_capture_done(s->call, path);  // takes path
	else asuka_call_fail(s->call, &err);
	free(s->display);
	free(s->dir);
	free(s);
}

// A display that isn't there fails at once; the copy and its PNG are a
// worker's (a 4K screen's PNG takes a while).
static void s_shoot(screen_Screens *self, const char *display, asuka_call *call) {
	RECT r;
	if (!find_monitor(display, &r)) {
		asuka_error err = {0};
		asuka_error_declared(&err, screen_CaptureError_notAvailable);
		asuka_call_fail(call, &err);
		return;
	}
	shot *s = calloc(1, sizeof *s);
	s->call = call;
	s->display = asuka_strdup(display ? display : "");
	s->dir = asuka_strdup(asuka_desktop_cache_dir());
	if (!asuka_desktop_spawn(shoot_off_main, s)) shoot_off_main(s);
}


// ---- Windows: the windows on the desktop ----
//
// Those Alt+Tab shows: top-level, visible, not minimized, not cloaked
// (another virtual desktop's, a suspended app's), not a tool window
// (unless it says it's an app's), unowned, with a title; front to back
// (EnumWindows' order). Each one's app is its executable's file
// description ("Microsoft Edge"), else its name. Bounds are DWM's frame
// (without the invisible resize borders), in the displays' points.

static HRESULT dwm_attribute(HWND hwnd, DWORD what, void *out, DWORD n) {
	static HRESULT(WINAPI * get)(HWND, DWORD, PVOID, DWORD);
	static INIT_ONCE once = INIT_ONCE_STATIC_INIT;
	BOOL pending;
	if (InitOnceBeginInitialize(&once, 0, &pending, NULL) && pending) {
		HMODULE dwm = LoadLibraryExW(L"dwmapi.dll", NULL, LOAD_LIBRARY_SEARCH_SYSTEM32);
		if (dwm) *(FARPROC *)&get = GetProcAddress(dwm, "DwmGetWindowAttribute");
		InitOnceComplete(&once, 0, NULL);
	}
	return get ? get(hwnd, what, out, n) : E_NOTIMPL;
}

// app_name is the executable's file description, else its file name
// without .exe: malloc's.
static char *app_name(DWORD pid) {
	HANDLE p = OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, FALSE, pid);
	wchar_t path[MAX_PATH * 2];
	DWORD n = sizeof path / sizeof *path;
	bool ok = p && QueryFullProcessImageNameW(p, 0, path, &n);
	if (p) CloseHandle(p);
	if (!ok) return asuka_strdup("");
	static DWORD(WINAPI * size)(LPCWSTR, LPDWORD);
	static BOOL(WINAPI * info)(LPCWSTR, DWORD, DWORD, LPVOID);
	static BOOL(WINAPI * query)(LPCVOID, LPCWSTR, LPVOID *, PUINT);
	static INIT_ONCE once = INIT_ONCE_STATIC_INIT;
	BOOL pending;
	if (InitOnceBeginInitialize(&once, 0, &pending, NULL) && pending) {
		HMODULE v = LoadLibraryExW(L"version.dll", NULL, LOAD_LIBRARY_SEARCH_SYSTEM32);
		if (v) {
			*(FARPROC *)&size = GetProcAddress(v, "GetFileVersionInfoSizeW");
			*(FARPROC *)&info = GetProcAddress(v, "GetFileVersionInfoW");
			*(FARPROC *)&query = GetProcAddress(v, "VerQueryValueW");
		}
		InitOnceComplete(&once, 0, NULL);
	}
	char *name = NULL;
	DWORD vn = size && info && query ? size(path, NULL) : 0;
	void *ver = vn ? malloc(vn) : NULL;
	if (ver && info(path, 0, vn, ver)) {
		struct {
			WORD lang, cp;
		} *tr = NULL;
		UINT tn = 0;
		if (query(ver, L"\\VarFileInfo\\Translation", (void **)&tr, &tn) && tn >= sizeof *tr) {
			wchar_t key[64];
			swprintf(key, 64, L"\\StringFileInfo\\%04x%04x\\FileDescription", tr->lang, tr->cp);
			wchar_t *d = NULL;
			UINT dn = 0;
			if (query(ver, key, (void **)&d, &dn) && d && dn > 1 && *d) name = asuka_narrow(d, -1);
		}
	}
	free(ver);
	if (name) return name;
	wchar_t *base = wcsrchr(path, L'\\');
	base = base ? base + 1 : path;
	size_t bl = wcslen(base);
	if (bl > 4 && _wcsicmp(base + bl - 4, L".exe") == 0) base[bl - 4] = 0;
	return asuka_narrow(base, -1);
}

typedef struct {
	screen_list_Window out;
	size_t cap;
	monitors ms;
	double least;
} listing;

// points is a rectangle of physical pixels in the displays' points: its
// monitor's origin over the least scale, then its own scale.
static screen_Rect points(const listing *l, RECT r) {
	const monitor *m = NULL;
	POINT c = {(r.left + r.right) / 2, (r.top + r.bottom) / 2};
	for (size_t i = 0; i < l->ms.n && !m; i++)
		if (PtInRect(&l->ms.m[i].bounds, c)) m = &l->ms.m[i];
	if (!m && l->ms.n) m = &l->ms.m[0];
	double k = m ? m->dpi / 96.0 : 1, least = l->least > 0 ? l->least : 1;
	double ox = m ? m->bounds.left : 0, oy = m ? m->bounds.top : 0;
	return (screen_Rect){ox / least + (r.left - ox) / k, oy / least + (r.top - oy) / k, (r.right - r.left) / k, (r.bottom - r.top) / k};
}

// listed reports whether a top-level window is one Alt+Tab shows.
static bool listed(HWND hwnd) {
	if (!IsWindowVisible(hwnd) || IsIconic(hwnd) || hwnd == GetShellWindow()) return false;
	LONG_PTR ex = GetWindowLongPtrW(hwnd, GWL_EXSTYLE);
	bool app = (ex & WS_EX_APPWINDOW) != 0;
	if (!app && ((ex & WS_EX_TOOLWINDOW) || GetWindow(hwnd, GW_OWNER))) return false;
	if (ex & WS_EX_NOACTIVATE && !app) return false;
	DWORD cloaked = 0;
	if (SUCCEEDED(dwm_attribute(hwnd, 14, &cloaked, sizeof cloaked)) && cloaked) return false;  // DWMWA_CLOAKED
	return GetWindowTextLengthW(hwnd) > 0;
}

static BOOL CALLBACK each_top(HWND hwnd, LPARAM p) {
	listing *l = (listing *)p;
	if (!listed(hwnd)) return TRUE;
	RECT r;
	if (FAILED(dwm_attribute(hwnd, 9, &r, sizeof r)) && !GetWindowRect(hwnd, &r)) return TRUE;  // DWMWA_EXTENDED_FRAME_BOUNDS
	if (r.right - r.left < 1 || r.bottom - r.top < 1) return TRUE;
	int tn = GetWindowTextLengthW(hwnd);
	wchar_t *t = calloc((size_t)tn + 1, sizeof *t);
	GetWindowTextW(hwnd, t, tn + 1);
	DWORD pid = 0;
	GetWindowThreadProcessId(hwnd, &pid);
	if (l->out.len == l->cap) {
		l->cap = l->cap ? l->cap * 2 : 16;
		l->out.data = realloc(l->out.data, l->cap * sizeof *l->out.data);
	}
	screen_Window *w = &l->out.data[l->out.len++];
	w->id = asuka_sprintf("%llu", (unsigned long long)(uintptr_t)hwnd);
	w->title = asuka_narrow(t, -1);
	w->app = app_name(pid);
	w->bounds = points(l, r);
	free(t);
	return TRUE;
}

// list_windows lists them in physical pixels (per-monitor aware).
static screen_list_Window list_windows(void) {
	listing l = {0};
	DPI_AWARENESS_CONTEXT was = physical();
	EnumDisplayMonitors(NULL, NULL, each, (LPARAM)&l.ms);
	for (size_t i = 0; i < l.ms.n; i++) {
		double s = l.ms.m[i].dpi / 96.0;
		if (l.least == 0 || s < l.least) l.least = s;
	}
	EnumWindows(each_top, (LPARAM)&l);
	unphysical(was);
	for (size_t i = 0; i < l.ms.n; i++) free(l.ms.m[i].name);
	free(l.ms.m);
	return l.out;
}

static void s_windows(screen_Screens *self, asuka_call *call) { screen_Screens_windows_done(call, list_windows()); }

// window_of is the window an id names, if it's still there.
static HWND window_of(const char *id) {
	if (!id || !*id) return NULL;
	char *end = NULL;
	unsigned long long v = strtoull(id, &end, 10);
	if (!end || *end || !v) return NULL;
	HWND hwnd = (HWND)(uintptr_t)v;
	return IsWindow(hwnd) ? hwnd : NULL;
}

// ---- Graphics Capture: a window's or a monitor's frames ----
//
// Windows.Graphics.Capture (Windows 10 1903 and later) through its COM
// interfaces: an item for the window or the monitor (its interop), a
// free-threaded frame pool of BGRA textures on a Direct3D 11 device (the
// GPU's, else WARP), a session started on it; each frame copied to a
// staging texture and read. The window is drawn whole, even under others,
// without the yellow border where Windows lets an app leave it out.

static const GUID IID_GraphicsCaptureItemInterop = {0x3628e81b, 0x3cac, 0x4c60, {0xb7, 0xf4, 0x23, 0xce, 0x0e, 0x0c, 0x33, 0x56}};
static const GUID IID_GraphicsCaptureItem = {0x79c3f95b, 0x31f7, 0x4ec2, {0xa4, 0x64, 0x63, 0x2e, 0xf5, 0xd3, 0x07, 0x60}};
static const GUID IID_FramePoolStatics2 = {0x589b103f, 0x6bbc, 0x5df5, {0xa9, 0x91, 0x02, 0xe2, 0x8b, 0x3b, 0x66, 0xd5}};
static const GUID IID_CaptureSessionStatics = {0x2224a540, 0x5974, 0x49aa, {0xb2, 0x32, 0x08, 0x82, 0x53, 0x6f, 0x4c, 0xb5}};
static const GUID IID_CaptureSession2 = {0x2c39ae40, 0x7d2e, 0x5044, {0x80, 0x4e, 0x8b, 0x67, 0x99, 0xd4, 0xcf, 0x9e}};
static const GUID IID_CaptureSession3 = {0xf2cdd966, 0x22ae, 0x5ea1, {0x95, 0x96, 0x3a, 0x28, 0x93, 0x44, 0xc3, 0xbe}};
static const GUID IID_CapturePicker = {0x5a1711b3, 0xad79, 0x4b4a, {0x93, 0x36, 0x13, 0x18, 0xfd, 0xde, 0x35, 0x39}};
static const GUID IID_InitializeWithWindow = {0x3e68d4bd, 0x7135, 0x4d10, {0x80, 0x18, 0x9f, 0xb6, 0xd9, 0xf3, 0x3f, 0xa1}};
static const GUID IID_DxgiInterfaceAccess = {0xa9b3d012, 0x3df2, 0x4ee3, {0xb8, 0xd1, 0x86, 0x95, 0xf4, 0x57, 0xd3, 0xc1}};
static const GUID IID_Closable = {0x30d5a829, 0x7fa4, 0x4026, {0x83, 0xbb, 0xd7, 0x5b, 0xae, 0x4e, 0xa9, 0x9e}};
static const GUID IID_Texture2D = {0x6f15aaf2, 0xd208, 0x4e89, {0x9a, 0xb4, 0x48, 0x95, 0x35, 0xd3, 0x4f, 0x9c}};
static const GUID IID_DXGIDevice = {0x54ec77fa, 0x1377, 0x44e6, {0x8c, 0x32, 0x88, 0xfd, 0x5f, 0x44, 0xc8, 0x4c}};
#define CAPTURE_ITEM "rc(Windows.Graphics.Capture.GraphicsCaptureItem;{79c3f95b-31f7-4ec2-a464-632ef5d30760})"

typedef struct {
	int32_t w, h;
} size_i32;

typedef HRESULT(WINAPI *d3d11_create)(void *, int, HMODULE, UINT, const void *, UINT, UINT, ID3D11Device **, void *, ID3D11DeviceContext **);
typedef HRESULT(WINAPI *rt_device_create)(IDXGIDevice *, void **);

static struct {
	d3d11_create create;
	rt_device_create rt_device;
} d3d;

static BOOL CALLBACK d3d_load(PINIT_ONCE once, PVOID p, PVOID *c) {
	HMODULE m = LoadLibraryExW(L"d3d11.dll", NULL, LOAD_LIBRARY_SEARCH_SYSTEM32);
	if (m) {
		*(FARPROC *)&d3d.create = GetProcAddress(m, "D3D11CreateDevice");
		*(FARPROC *)&d3d.rt_device = GetProcAddress(m, "CreateDirect3D11DeviceFromDXGIDevice");
	}
	return TRUE;
}

static void closable_close(void *obj) {
	void *c = obj ? asuka_com_query(obj, &IID_Closable) : NULL;
	if (c) {
		ASUKA_SLOT(c, 6, HRESULT(STDMETHODCALLTYPE *)(void *))(c);  // Close
		asuka_com_release(c);
	}
}

// capture_supported reports whether Graphics Capture is on this Windows.
static bool capture_supported(void) {
	void *statics = NULL;
	if (FAILED(asuka_winrt_factory("Windows.Graphics.Capture.GraphicsCaptureSession", &IID_CaptureSessionStatics, &statics))) return false;
	boolean ok = 0;
	ASUKA_SLOT(statics, 6, HRESULT(STDMETHODCALLTYPE *)(void *, boolean *))(statics, &ok);  // IsSupported
	asuka_com_release(statics);
	return ok != 0;
}

typedef struct {
	ID3D11Device *dev;
	ID3D11DeviceContext *ctx;
	void *rt_device;  // its IDirect3DDevice
	void *item, *pool, *session;
	ID3D11Texture2D *staging;
	D3D11_TEXTURE2D_DESC staged;
	size_i32 size;  // the item's, as the pool was made
} grabber;

static void grabber_close(grabber *g) {
	if (g->session) closable_close(g->session), asuka_com_release(g->session);
	if (g->pool) closable_close(g->pool), asuka_com_release(g->pool);
	asuka_com_release(g->item);
	asuka_com_release(g->rt_device);
	if (g->staging) ID3D11Texture2D_Release(g->staging);
	if (g->ctx) ID3D11DeviceContext_Release(g->ctx);
	if (g->dev) ID3D11Device_Release(g->dev);
	memset(g, 0, sizeof *g);
}

static INIT_ONCE d3d_once = INIT_ONCE_STATIC_INIT;

// grabber_open starts capturing item (taken), the pointer drawn in it or
// not. Any thread in the multithreaded apartment.
static HRESULT grabber_open(grabber *g, void *item, bool cursor) {
	memset(g, 0, sizeof *g);
	g->item = item;
	InitOnceExecuteOnce(&d3d_once, d3d_load, NULL, NULL);
	if (!d3d.create || !d3d.rt_device) return E_NOTIMPL;
	enum { HARDWARE = 1, WARP = 5, BGRA = 0x20, SDK = 7 };
	HRESULT hr = d3d.create(NULL, HARDWARE, NULL, BGRA, NULL, 0, SDK, &g->dev, NULL, &g->ctx);
	if (FAILED(hr)) hr = d3d.create(NULL, WARP, NULL, BGRA, NULL, 0, SDK, &g->dev, NULL, &g->ctx);
	if (FAILED(hr)) return hr;
	IDXGIDevice *dxgi = asuka_com_query(g->dev, &IID_DXGIDevice);
	if (!dxgi) return E_NOINTERFACE;
	hr = d3d.rt_device(dxgi, &g->rt_device);
	IDXGIDevice_Release(dxgi);
	if (FAILED(hr)) return hr;
	ASUKA_SLOT(item, 7, HRESULT(STDMETHODCALLTYPE *)(void *, size_i32 *))(item, &g->size);  // get_Size
	if (g->size.w < 1 || g->size.h < 1) return E_FAIL;
	void *statics = NULL;
	hr = asuka_winrt_factory("Windows.Graphics.Capture.Direct3D11CaptureFramePool", &IID_FramePoolStatics2, &statics);
	if (FAILED(hr)) return hr;
	// CreateFreeThreaded(device, B8G8R8A8UIntNormalized, 2 buffers, size).
	hr = ASUKA_SLOT(statics, 6, HRESULT(STDMETHODCALLTYPE *)(void *, void *, int, int32_t, size_i32, void **))(statics, g->rt_device, 87, 2, g->size,
	                                                                                                             &g->pool);
	asuka_com_release(statics);
	if (FAILED(hr)) return hr;
	hr = ASUKA_SLOT(g->pool, 10, HRESULT(STDMETHODCALLTYPE *)(void *, void *, void **))(g->pool, item, &g->session);  // CreateCaptureSession
	if (FAILED(hr)) return hr;
	void *s2 = asuka_com_query(g->session, &IID_CaptureSession2);
	if (s2) {
		ASUKA_SLOT(s2, 7, HRESULT(STDMETHODCALLTYPE *)(void *, boolean))(s2, cursor);  // put_IsCursorCaptureEnabled
		asuka_com_release(s2);
	}
	void *s3 = asuka_com_query(g->session, &IID_CaptureSession3);
	if (s3) {
		ASUKA_SLOT(s3, 7, HRESULT(STDMETHODCALLTYPE *)(void *, boolean))(s3, 0);  // put_IsBorderRequired: where Windows lets it go
		asuka_com_release(s3);
	}
	return ASUKA_SLOT(g->session, 6, HRESULT(STDMETHODCALLTYPE *)(void *))(g->session);  // StartCapture
}

// grabber_next reads the next frame, if one has come, into px (w by h
// BGRA, top row first, as allocated: the frame's content drawn at its
// top left, cut or padded black to w by h): false when none has.
// *time is its system-relative time (100 ns).
static bool grabber_next(grabber *g, uint8_t *px, int w, int h, int64_t *time, HRESULT *hr) {
	void *frame = NULL;
	*hr = ASUKA_SLOT(g->pool, 7, HRESULT(STDMETHODCALLTYPE *)(void *, void **))(g->pool, &frame);  // TryGetNextFrame
	if (FAILED(*hr) || !frame) return false;
	void *surface = NULL;
	size_i32 content = {0, 0};
	ASUKA_SLOT(frame, 7, HRESULT(STDMETHODCALLTYPE *)(void *, int64_t *))(frame, time);           // get_SystemRelativeTime
	ASUKA_SLOT(frame, 8, HRESULT(STDMETHODCALLTYPE *)(void *, size_i32 *))(frame, &content);      // get_ContentSize
	*hr = ASUKA_SLOT(frame, 6, HRESULT(STDMETHODCALLTYPE *)(void *, void **))(frame, &surface);  // get_Surface
	void *access = surface ? asuka_com_query(surface, &IID_DxgiInterfaceAccess) : NULL;
	ID3D11Texture2D *tex = NULL;
	if (access) *hr = ASUKA_SLOT(access, 3, HRESULT(STDMETHODCALLTYPE *)(void *, const GUID *, void **))(access, &IID_Texture2D, (void **)&tex);
	bool ok = false;
	if (tex) {
		D3D11_TEXTURE2D_DESC d;
		ID3D11Texture2D_GetDesc(tex, &d);
		if (!g->staging || g->staged.Width != d.Width || g->staged.Height != d.Height) {
			if (g->staging) ID3D11Texture2D_Release(g->staging), g->staging = NULL;
			D3D11_TEXTURE2D_DESC s = d;
			s.Usage = D3D11_USAGE_STAGING;
			s.BindFlags = 0;
			s.CPUAccessFlags = D3D11_CPU_ACCESS_READ;
			s.MiscFlags = 0;
			s.MipLevels = 1;
			s.ArraySize = 1;
			*hr = ID3D11Device_CreateTexture2D(g->dev, &s, NULL, &g->staging);
			g->staged = d;
		}
		if (g->staging) {
			ID3D11DeviceContext_CopyResource(g->ctx, (ID3D11Resource *)g->staging, (ID3D11Resource *)tex);
			D3D11_MAPPED_SUBRESOURCE m;
			*hr = ID3D11DeviceContext_Map(g->ctx, (ID3D11Resource *)g->staging, 0, D3D11_MAP_READ, 0, &m);
			if (SUCCEEDED(*hr)) {
				int cw = content.w > 0 && content.w < (int)d.Width ? content.w : (int)d.Width;
				int ch = content.h > 0 && content.h < (int)d.Height ? content.h : (int)d.Height;
				if (cw > w) cw = w;
				if (ch > h) ch = h;
				memset(px, 0, (size_t)w * h * 4);
				for (int y = 0; y < ch; y++) memcpy(px + (size_t)y * w * 4, (const uint8_t *)m.pData + (size_t)y * m.RowPitch, (size_t)cw * 4);
				for (size_t i = 3, n = (size_t)w * h * 4; i < n; i += 4) px[i] = 255;
				ID3D11DeviceContext_Unmap(g->ctx, (ID3D11Resource *)g->staging, 0);
				ok = true;
			}
		}
		ID3D11Texture2D_Release(tex);
	}
	asuka_com_release(access);
	asuka_com_release(surface);
	closable_close(frame);
	asuka_com_release(frame);
	// A window resized: the pool's buffers made again at its size (the
	// frames read go on at the first's).
	if (ok && (content.w != g->size.w || content.h != g->size.h) && content.w > 0 && content.h > 0) {
		g->size = content;
		ASUKA_SLOT(g->pool, 6, HRESULT(STDMETHODCALLTYPE *)(void *, void *, int, int32_t, size_i32))(g->pool, g->rt_device, 87, 2, content);  // Recreate
	}
	return ok;
}

// capture_item is the Graphics Capture item of a window or a monitor.
static HRESULT capture_item(HWND hwnd, HMONITOR mon, void **item) {
	*item = NULL;
	void *interop = NULL;
	HRESULT hr = asuka_winrt_factory("Windows.Graphics.Capture.GraphicsCaptureItem", &IID_GraphicsCaptureItemInterop, &interop);
	if (FAILED(hr)) return hr;
	if (hwnd)
		hr = ASUKA_SLOT(interop, 3, HRESULT(STDMETHODCALLTYPE *)(void *, HWND, const GUID *, void **))(interop, hwnd, &IID_GraphicsCaptureItem, item);
	else
		hr = ASUKA_SLOT(interop, 4, HRESULT(STDMETHODCALLTYPE *)(void *, HMONITOR, const GUID *, void **))(interop, mon, &IID_GraphicsCaptureItem, item);
	asuka_com_release(interop);
	return hr;
}

// ---- The system's picker (GraphicsCapturePicker), over the main window ----

typedef struct {
	void *op;  // PickSingleItemAsync's, asked on the main thread
	HRESULT hr;
	HANDLE asked;
} picking;

static void pick_ask(void *p) {
	picking *k = p;
	void *picker = NULL;
	k->hr = asuka_winrt_activate("Windows.Graphics.Capture.GraphicsCapturePicker", &picker);
	if (SUCCEEDED(k->hr)) {
		void *init = asuka_com_query(picker, &IID_InitializeWithWindow);
		HWND owner = (HWND)asuka_desktop_window(0);
		if (init && owner) ASUKA_SLOT(init, 3, HRESULT(STDMETHODCALLTYPE *)(void *, HWND))(init, owner);  // Initialize
		asuka_com_release(init);
		void *p2 = asuka_com_query(picker, &IID_CapturePicker);
		k->hr = p2 ? ASUKA_SLOT(p2, 6, HRESULT(STDMETHODCALLTYPE *)(void *, void **))(p2, &k->op) : E_NOINTERFACE;  // PickSingleItemAsync
		asuka_com_release(p2);
		asuka_com_release(picker);
	}
	SetEvent(k->asked);
}

// pick_item shows the picker and waits for the user's choice (a worker's):
// its item, NULL when cancelled (S_FALSE) or failed.
static HRESULT pick_item(void **item, asuka_call *cancel) {
	*item = NULL;
	picking k = {0};
	k.asked = CreateEventW(NULL, TRUE, FALSE, NULL);
	asuka_desktop_post(pick_ask, &k);
	WaitForSingleObject(k.asked, INFINITE);
	CloseHandle(k.asked);
	if (FAILED(k.hr) || !k.op) return FAILED(k.hr) ? k.hr : E_FAIL;
	GUID h = asuka_winrt_iid("pinterface(" ASUKA_WINRT_ASYNC_HANDLER ";" CAPTURE_ITEM ")");
	HRESULT hr = asuka_winrt_wait(k.op, &h, cancel);
	if (hr == S_OK) hr = ASUKA_SLOT(k.op, 8, HRESULT(STDMETHODCALLTYPE *)(void *, void **))(k.op, item);  // GetResults
	asuka_com_release(k.op);
	if (SUCCEEDED(hr) && !*item) hr = S_FALSE;
	return hr;
}

// ---- A window's picture ----

// print_window is a window's picture by PrintWindow, where Graphics
// Capture isn't (before Windows 10 1903): its pixels, malloc's.
static uint8_t *print_window(HWND hwnd, int *w, int *h) {
	RECT r;
	DPI_AWARENESS_CONTEXT was = physical();
	if (FAILED(dwm_attribute(hwnd, 9, &r, sizeof r))) GetWindowRect(hwnd, &r);
	RECT wr;
	GetWindowRect(hwnd, &wr);
	int ww = wr.right - wr.left, wh = wr.bottom - wr.top;
	HDC screen = GetDC(NULL), mem = CreateCompatibleDC(screen);
	BITMAPINFO bi = {{sizeof bi.bmiHeader, ww, -wh, 1, 32, BI_RGB, 0, 0, 0, 0, 0}, {{0, 0, 0, 0}}};
	void *bits = NULL;
	HBITMAP bmp = CreateDIBSection(screen, &bi, DIB_RGB_COLORS, &bits, NULL, 0);
	uint8_t *out = NULL;
	if (bmp && bits) {
		HGDIOBJ old = SelectObject(mem, bmp);
		if (PrintWindow(hwnd, mem, 2)) {  // PW_RENDERFULLCONTENT
			GdiFlush();
			// The frame DWM draws, without the resize borders around it.
			int x0 = r.left - wr.left, y0 = r.top - wr.top, cw = r.right - r.left, ch = r.bottom - r.top;
			if (x0 < 0 || y0 < 0 || x0 + cw > ww || y0 + ch > wh) x0 = y0 = 0, cw = ww, ch = wh;
			out = malloc((size_t)cw * ch * 4);
			for (int y = 0; y < ch; y++) memcpy(out + (size_t)y * cw * 4, (uint8_t *)bits + ((size_t)(y0 + y) * ww + x0) * 4, (size_t)cw * 4);
			for (size_t i = 3, n = (size_t)cw * ch * 4; i < n; i += 4) out[i] = 255;
			*w = cw, *h = ch;
		}
		SelectObject(mem, old);
	}
	if (bmp) DeleteObject(bmp);
	DeleteDC(mem);
	ReleaseDC(NULL, screen);
	unphysical(was);
	return out;
}

// write_png writes w by h BGRA pixels as a PNG in dir: its path, or NULL
// with err set.
static char *write_png(const char *dir, int w, int h, const uint8_t *px, asuka_error *err) {
	asuka_bytes png = {0};
	if (!asuka_win_png((UINT)w, (UINT)h, px, &png)) {
		asuka_error_failed(err, "screen", 0, "screen: can't encode the capture as a PNG");
		return NULL;
	}
	char *path = shot_path(dir);
	wchar_t *wp = asuka_wide(path);
	FILE *f = _wfopen(wp, L"wb");
	free(wp);
	bool ok = f && fwrite(png.data, 1, png.len, f) == png.len;
	if (f && fclose(f) != 0) ok = false;
	free(png.data);
	if (!ok) {
		asuka_error_failed(err, "screen", 0, "screen: can't write %s", path);
		free(path);
		return NULL;
	}
	return path;
}

// shoot_window captures a window (its id; "": one the user picks) as a
// PNG in dir: its path, or NULL with err set. A worker's (it waits for
// the frame, and for the picker's answer).
static char *shoot_window(const char *id, const char *dir, asuka_call *cancel, int *width, int *height, asuka_error *err) {
	asuka_winrt();
	HWND hwnd = NULL;
	if (id && *id && !(hwnd = window_of(id))) {
		asuka_error_declared(err, screen_CaptureError_notAvailable);
		return NULL;
	}
	if (!capture_supported()) {
		int w = 0, h = 0;
		uint8_t *px = hwnd ? print_window(hwnd, &w, &h) : NULL;
		if (!px) {
			asuka_error_declared(err, screen_CaptureError_notAvailable);
			return NULL;
		}
		char *path = write_png(dir, w, h, px, err);
		free(px);
		*width = w, *height = h;
		return path;
	}
	void *item = NULL;
	HRESULT hr = hwnd ? capture_item(hwnd, NULL, &item) : pick_item(&item, cancel);
	if (hr == S_FALSE || hr == E_ABORT || (SUCCEEDED(hr) && !item)) {
		asuka_error_declared(err, screen_CaptureError_notAllowed);  // the picker cancelled
		return NULL;
	}
	if (FAILED(hr)) {
		asuka_win_fail(err, hr, "screen: the window can't be captured");
		return NULL;
	}
	grabber g;
	hr = grabber_open(&g, item, false);
	char *path = NULL;
	if (SUCCEEDED(hr)) {
		int w = g.size.w, h = g.size.h;
		uint8_t *px = malloc((size_t)w * h * 4);
		int64_t t = 0;
		bool got = false;
		// Its first frame comes once DWM has composed it (a moment).
		for (int tries = 0; tries < 1000 && !got && SUCCEEDED(hr); tries++) {
			got = grabber_next(&g, px, w, h, &t, &hr);
			if (!got) Sleep(5);
		}
		if (got) {
			path = write_png(dir, w, h, px, err);
			*width = w, *height = h;
		} else {
			asuka_win_fail(err, FAILED(hr) ? hr : HRESULT_FROM_WIN32(ERROR_TIMEOUT), "screen: the window gave no picture");
		}
		free(px);
	} else {
		asuka_win_fail(err, hr, "screen: the window can't be captured");
	}
	grabber_close(&g);
	return path;
}

typedef struct {
	asuka_call *call;
	char *id, *dir;
} window_shot;

static void shoot_window_off_main(void *p) {
	window_shot *s = p;
	asuka_error err = {0};
	int w, h;
	char *path = shoot_window(s->id, s->dir, s->call, &w, &h, &err);
	if (path) screen_Screens_captureWindow_done(s->call, path);  // takes path
	else asuka_call_fail(s->call, &err);
	free(s->id);
	free(s->dir);
	free(s);
}

static void s_window(screen_Screens *self, const char *window, asuka_call *call) {
	if (window && *window && !window_of(window)) {
		asuka_error err = {0};
		asuka_error_declared(&err, screen_CaptureError_notAvailable);
		asuka_call_fail(call, &err);
		return;
	}
	window_shot *s = calloc(1, sizeof *s);
	s->call = call;
	s->id = asuka_strdup(window ? window : "");
	s->dir = asuka_strdup(asuka_desktop_cache_dir());
	if (!asuka_desktop_spawn(shoot_window_off_main, s)) shoot_window_off_main(s);
}

// ---- Recordings: Graphics Capture's frames into Media Foundation's sink writer ----
//
// H.264 in an MPEG-4 file, at the size the window or the monitor had as
// it began (even, as H.264's are), its frames timed as they came (a still
// screen sends none between: the last is written again as it stops, so
// the movie lasts until then). On a worker in the multithreaded
// apartment; stopRecording, maxDuration, the task's cancel (its file
// deleted) and the window closing end it.

static const GUID MF_MT_MAJOR_TYPE_ = {0x48eba18e, 0xf8c9, 0x4687, {0xbf, 0x11, 0x0a, 0x74, 0xc9, 0xf9, 0x6a, 0x8f}};
static const GUID MF_MT_SUBTYPE_ = {0xf7e34c9a, 0x42e8, 0x4714, {0xb7, 0x4b, 0xcb, 0x29, 0xd7, 0x2c, 0x35, 0xe5}};
static const GUID MF_MT_FRAME_SIZE_ = {0x1652c33d, 0xd6b2, 0x4012, {0xb8, 0x34, 0x72, 0x03, 0x08, 0x49, 0xa3, 0x7d}};
static const GUID MF_MT_FRAME_RATE_ = {0xc459a2e8, 0x3d2c, 0x4e44, {0xb1, 0x32, 0xfe, 0xe5, 0x15, 0x6c, 0x7b, 0xb0}};
static const GUID MF_MT_PIXEL_ASPECT_RATIO_ = {0xc6376a1e, 0x8d0a, 0x4027, {0xbe, 0x45, 0x6d, 0x9a, 0x0a, 0xd3, 0x9b, 0xb6}};
static const GUID MF_MT_INTERLACE_MODE_ = {0xe2724bb8, 0xe676, 0x4806, {0xb4, 0xb2, 0xa8, 0xd6, 0xef, 0xb4, 0x4c, 0xcd}};
static const GUID MF_MT_AVG_BITRATE_ = {0x20332624, 0xfb0d, 0x4d9e, {0xbd, 0x0d, 0xcb, 0xf6, 0x78, 0x6c, 0x10, 0x2e}};
static const GUID MF_MT_DEFAULT_STRIDE_ = {0x644b4e48, 0x1e02, 0x4516, {0xb0, 0xeb, 0xc0, 0x1c, 0xa9, 0xd4, 0x9a, 0xc6}};
static const GUID MF_READWRITE_ENABLE_HARDWARE_TRANSFORMS_ = {0xa634a91c, 0x822b, 0x41b9, {0xa4, 0x94, 0x4d, 0xe4, 0x64, 0x36, 0x12, 0xb0}};
static const GUID MFMediaType_Video_ = {0x73646976, 0x0000, 0x0010, {0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}};
static const GUID MFVideoFormat_H264_ = {0x34363248, 0x0000, 0x0010, {0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}};
static const GUID MFVideoFormat_RGB32_ = {0x00000016, 0x0000, 0x0010, {0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}};

// IMFAttributes' (IMFMediaType's, IMFSample's) slots, IMFSample's,
// IMFMediaBuffer's and IMFSinkWriter's.
enum {
	mf_set_u32 = 21,
	mf_set_u64 = 22,
	mf_set_guid = 24,
	mf_sample_time = 36,
	mf_sample_duration = 38,
	mf_add_buffer = 42,
	mf_lock = 3,
	mf_unlock = 4,
	mf_set_length = 6,
	mf_add_stream = 3,
	mf_set_input = 4,
	mf_begin = 5,
	mf_write = 6,
	mf_finalize = 11,
};

typedef HRESULT(STDMETHODCALLTYPE *mf_u32_fn)(void *, const GUID *, UINT32);
typedef HRESULT(STDMETHODCALLTYPE *mf_u64_fn)(void *, const GUID *, UINT64);
typedef HRESULT(STDMETHODCALLTYPE *mf_guid_fn)(void *, const GUID *, const GUID *);

static struct {
	HRESULT(WINAPI *startup)(ULONG, DWORD);
	HRESULT(WINAPI *media_type)(void **);
	HRESULT(WINAPI *attributes)(void **, UINT32);
	HRESULT(WINAPI *memory_buffer)(DWORD, void **);
	HRESULT(WINAPI *sample)(void **);
	HRESULT(WINAPI *sink_writer)(LPCWSTR, void *, void *, void **);
	bool started;
	HRESULT hr;
} mf;

static INIT_ONCE mf_once = INIT_ONCE_STATIC_INIT;

static BOOL CALLBACK mf_load(PINIT_ONCE once, PVOID p, PVOID *ctx) {
	HMODULE plat = LoadLibraryExW(L"mfplat.dll", NULL, LOAD_LIBRARY_SEARCH_SYSTEM32);
	HMODULE rw = LoadLibraryExW(L"mfreadwrite.dll", NULL, LOAD_LIBRARY_SEARCH_SYSTEM32);
	if (plat) {
		*(FARPROC *)&mf.startup = GetProcAddress(plat, "MFStartup");
		*(FARPROC *)&mf.media_type = GetProcAddress(plat, "MFCreateMediaType");
		*(FARPROC *)&mf.attributes = GetProcAddress(plat, "MFCreateAttributes");
		*(FARPROC *)&mf.memory_buffer = GetProcAddress(plat, "MFCreateMemoryBuffer");
		*(FARPROC *)&mf.sample = GetProcAddress(plat, "MFCreateSample");
	}
	if (rw) *(FARPROC *)&mf.sink_writer = GetProcAddress(rw, "MFCreateSinkWriterFromURL");
	if (mf.startup && mf.media_type && mf.attributes && mf.memory_buffer && mf.sample && mf.sink_writer) {
		mf.hr = mf.startup(0x00020070, 0);  // MF_VERSION, MFSTARTUP_FULL
		mf.started = SUCCEEDED(mf.hr);
	}
	return TRUE;
}

static bool mf_start(asuka_error *err) {
	InitOnceExecuteOnce(&mf_once, mf_load, NULL, NULL);
	if (mf.started) return true;
	if (!mf.startup || !mf.sink_writer)
		asuka_error_unsupported(err, "Media Foundation isn't on this Windows (an N edition without its Media Feature Pack)");
	else
		asuka_win_fail(err, mf.hr, "Media Foundation");
	return false;
}

enum { FPS = 30 };

// video_type is H.264 (h264) or BGRA (RGB32, top row first) of w by h.
static void *video_type(bool h264, int w, int h) {
	void *t = NULL;
	if (FAILED(mf.media_type(&t))) return NULL;
	ASUKA_SLOT(t, mf_set_guid, mf_guid_fn)(t, &MF_MT_MAJOR_TYPE_, &MFMediaType_Video_);
	ASUKA_SLOT(t, mf_set_guid, mf_guid_fn)(t, &MF_MT_SUBTYPE_, h264 ? &MFVideoFormat_H264_ : &MFVideoFormat_RGB32_);
	ASUKA_SLOT(t, mf_set_u64, mf_u64_fn)(t, &MF_MT_FRAME_SIZE_, (UINT64)w << 32 | (UINT32)h);
	ASUKA_SLOT(t, mf_set_u64, mf_u64_fn)(t, &MF_MT_FRAME_RATE_, (UINT64)FPS << 32 | 1);
	ASUKA_SLOT(t, mf_set_u64, mf_u64_fn)(t, &MF_MT_PIXEL_ASPECT_RATIO_, (UINT64)1 << 32 | 1);
	ASUKA_SLOT(t, mf_set_u32, mf_u32_fn)(t, &MF_MT_INTERLACE_MODE_, 2);  // progressive
	if (h264) {
		double bps = (double)w * h * FPS * 0.15;  // about 9 Mbit/s at 1080p
		if (bps < 1e6) bps = 1e6;
		if (bps > 40e6) bps = 40e6;
		ASUKA_SLOT(t, mf_set_u32, mf_u32_fn)(t, &MF_MT_AVG_BITRATE_, (UINT32)bps);
	} else {
		ASUKA_SLOT(t, mf_set_u32, mf_u32_fn)(t, &MF_MT_DEFAULT_STRIDE_, (UINT32)(w * 4));  // positive: top down
	}
	return t;
}

typedef struct {
	void *w;  // IMFSinkWriter
	DWORD stream;
	int width, height;
} movie_writer;

static HRESULT movie_open(movie_writer *m, const wchar_t *path, int w, int h) {
	*m = (movie_writer){.width = w, .height = h};
	void *attrs = NULL;
	HRESULT hr = mf.attributes(&attrs, 1);
	if (SUCCEEDED(hr)) ASUKA_SLOT(attrs, mf_set_u32, mf_u32_fn)(attrs, &MF_READWRITE_ENABLE_HARDWARE_TRANSFORMS_, 1);
	if (SUCCEEDED(hr)) hr = mf.sink_writer(path, NULL, attrs, &m->w);
	asuka_com_release(attrs);
	void *out = SUCCEEDED(hr) ? video_type(true, w, h) : NULL, *in = SUCCEEDED(hr) ? video_type(false, w, h) : NULL;
	if (SUCCEEDED(hr) && (!out || !in)) hr = E_OUTOFMEMORY;
	if (SUCCEEDED(hr)) hr = ASUKA_SLOT(m->w, mf_add_stream, HRESULT(STDMETHODCALLTYPE *)(void *, void *, DWORD *))(m->w, out, &m->stream);
	if (SUCCEEDED(hr)) hr = ASUKA_SLOT(m->w, mf_set_input, HRESULT(STDMETHODCALLTYPE *)(void *, DWORD, void *, void *))(m->w, m->stream, in, NULL);
	if (SUCCEEDED(hr)) hr = ASUKA_SLOT(m->w, mf_begin, HRESULT(STDMETHODCALLTYPE *)(void *))(m->w);
	asuka_com_release(out);
	asuka_com_release(in);
	if (FAILED(hr)) {
		asuka_com_release(m->w);
		m->w = NULL;
	}
	return hr;
}

// movie_frame writes a frame of BGRA pixels (top row first) at time (100
// ns from the movie's start).
static HRESULT movie_frame(movie_writer *m, const uint8_t *px, int64_t time, int64_t duration) {
	DWORD n = (DWORD)m->width * m->height * 4;
	void *buf = NULL, *s = NULL;
	HRESULT hr = mf.memory_buffer(n, &buf);
	BYTE *dst = NULL;
	if (SUCCEEDED(hr)) hr = ASUKA_SLOT(buf, mf_lock, HRESULT(STDMETHODCALLTYPE *)(void *, BYTE **, DWORD *, DWORD *))(buf, &dst, NULL, NULL);
	if (SUCCEEDED(hr)) {
		memcpy(dst, px, n);
		ASUKA_SLOT(buf, mf_unlock, HRESULT(STDMETHODCALLTYPE *)(void *))(buf);
		ASUKA_SLOT(buf, mf_set_length, HRESULT(STDMETHODCALLTYPE *)(void *, DWORD))(buf, n);
		hr = mf.sample(&s);
	}
	if (SUCCEEDED(hr)) hr = ASUKA_SLOT(s, mf_add_buffer, HRESULT(STDMETHODCALLTYPE *)(void *, void *))(s, buf);
	if (SUCCEEDED(hr)) hr = ASUKA_SLOT(s, mf_sample_time, HRESULT(STDMETHODCALLTYPE *)(void *, LONGLONG))(s, time);
	if (SUCCEEDED(hr)) hr = ASUKA_SLOT(s, mf_sample_duration, HRESULT(STDMETHODCALLTYPE *)(void *, LONGLONG))(s, duration);
	if (SUCCEEDED(hr)) hr = ASUKA_SLOT(m->w, mf_write, HRESULT(STDMETHODCALLTYPE *)(void *, DWORD, void *))(m->w, m->stream, s);
	asuka_com_release(s);
	asuka_com_release(buf);
	return hr;
}

typedef struct {
	asuka_call *call;
	bool window;
	char *id;
	int64_t max_ms;
	bool cursor;
	char *dir;
} screen_rec;

// The recording under way (one at a time), whether stopRecording asked
// it to stop, and the frames it has written.
static atomic_bool rec_busy, rec_stop;
static atomic_int rec_frames;

// rec_path is a new movie's name in the app's caches.
static char *rec_path(const char *dir) {
	static atomic_uint count;
	char *sub = asuka_sprintf("%s\\asuka-screen", dir);
	wchar_t *w = asuka_wide(sub);
	CreateDirectoryW(w, NULL);
	free(w);
	FILETIME ft;
	GetSystemTimeAsFileTime(&ft);
	unsigned long long t = ((unsigned long long)ft.dwHighDateTime << 32) | ft.dwLowDateTime;
	char *path = asuka_sprintf("%s\\recording-%llx-%lx-%x.mp4", sub, t, (unsigned long)GetCurrentProcessId(), atomic_fetch_add(&count, 1) + 1);
	free(sub);
	return path;
}

// monitor_of is the monitor a display's id names ("": the primary).
typedef struct {
	const wchar_t *device;
	HMONITOR found;
} monitor_finding;

static BOOL CALLBACK find_handle(HMONITOR h, HDC dc, LPRECT r, LPARAM p) {
	monitor_finding *f = (monitor_finding *)p;
	MONITORINFOEXW mi;
	memset(&mi, 0, sizeof mi);
	mi.cbSize = sizeof mi;
	if (!GetMonitorInfoW(h, (MONITORINFO *)&mi)) return TRUE;
	if (f->device ? wcscmp(mi.szDevice, f->device) != 0 : !(mi.dwFlags & MONITORINFOF_PRIMARY)) return TRUE;
	f->found = h;
	return FALSE;
}

static HMONITOR monitor_of(const char *display) {
	wchar_t *w = display && *display ? asuka_wide(display) : NULL;
	monitor_finding f = {w, NULL};
	EnumDisplayMonitors(NULL, NULL, find_handle, (LPARAM)&f);
	free(w);
	return f.found;
}

// record_run records until it's stopped (a worker's): the movie's path,
// or NULL with err set.
static char *record_run(screen_rec *r, asuka_error *err) {
	asuka_winrt();
	if (!capture_supported()) {
		asuka_error_declared(err, screen_CaptureError_notAvailable);
		return NULL;
	}
	if (!mf_start(err)) return NULL;
	HWND hwnd = NULL;
	void *item = NULL;
	HRESULT hr;
	if (r->window && *r->id) {
		if (!(hwnd = window_of(r->id))) {
			asuka_error_declared(err, screen_CaptureError_notAvailable);
			return NULL;
		}
		hr = capture_item(hwnd, NULL, &item);
	} else if (r->window) {
		hr = pick_item(&item, r->call);
	} else {
		HMONITOR mon = monitor_of(r->id);
		if (!mon) {
			asuka_error_declared(err, screen_CaptureError_notAvailable);
			return NULL;
		}
		hr = capture_item(NULL, mon, &item);
	}
	if (hr == S_FALSE || hr == E_ABORT || (SUCCEEDED(hr) && !item)) {
		asuka_error_declared(err, screen_CaptureError_notAllowed);
		return NULL;
	}
	if (FAILED(hr)) {
		asuka_win_fail(err, hr, "screen: it can't be captured");
		return NULL;
	}
	grabber g;
	hr = grabber_open(&g, item, r->cursor);
	if (FAILED(hr)) {
		grabber_close(&g);
		asuka_win_fail(err, hr, "screen: it can't be captured");
		return NULL;
	}
	int w = g.size.w & ~1, h = g.size.h & ~1;
	if (w < 2 || h < 2) {
		grabber_close(&g);
		asuka_error_declared(err, screen_CaptureError_notAvailable);
		return NULL;
	}
	char *path = rec_path(r->dir);
	wchar_t *wp = asuka_wide(path);
	movie_writer m;
	hr = movie_open(&m, wp, w, h);
	if (FAILED(hr)) {
		grabber_close(&g);
		free(wp);
		free(path);
		asuka_win_fail(err, hr, "screen: the movie can't be written");
		return NULL;
	}
	uint8_t *px = malloc((size_t)w * h * 4);
	int64_t first = -1, last = 0, t = 0;
	ULONGLONG began = GetTickCount64();
	bool any = false, gone = false;
	while (SUCCEEDED(hr) && !atomic_load(&rec_stop) && !(r->call && asuka_call_cancelled(r->call))) {
		if (r->max_ms > 0 && (int64_t)(GetTickCount64() - began) >= r->max_ms) break;
		if (hwnd && !IsWindow(hwnd)) {
			gone = true;  // the window closed: the movie ends there
			break;
		}
		HRESULT fh = S_OK;
		if (grabber_next(&g, px, w, h, &t, &fh)) {
			if (first < 0) first = t;
			last = t - first;
			hr = movie_frame(&m, px, last, 10000000 / FPS);
			any = true;
			atomic_fetch_add(&rec_frames, 1);
		} else {
			if (FAILED(fh)) hr = fh;
			Sleep(4);
		}
	}
	bool cancelled = r->call && asuka_call_cancelled(r->call);
	// The last frame again as it stops: the movie lasts until then.
	if (SUCCEEDED(hr) && any && !cancelled && !gone) {
		int64_t end = (int64_t)(GetTickCount64() - began) * 10000;
		if (end > last + 10000000 / FPS) movie_frame(&m, px, end, 10000000 / FPS);
	}
	if (SUCCEEDED(hr) && any) hr = ASUKA_SLOT(m.w, mf_finalize, HRESULT(STDMETHODCALLTYPE *)(void *))(m.w);
	asuka_com_release(m.w);
	grabber_close(&g);
	free(px);
	if (cancelled || FAILED(hr) || !any) {
		DeleteFileW(wp);
		free(wp);
		free(path);
		if (cancelled) asuka_error_cancelled(err);
		else if (!any) asuka_error_declared(err, screen_CaptureError_notAvailable);  // nothing was shown
		else asuka_win_fail(err, hr, "screen: the recording failed");
		return NULL;
	}
	free(wp);
	return path;
}

static void record_off_main(void *p) {
	screen_rec *r = p;
	asuka_error err = {0};
	char *path = record_run(r, &err);
	atomic_store(&rec_busy, false);
	if (path) screen_Screens_record_done(r->call, path);  // takes path
	else asuka_call_fail(r->call, &err);
	free(r->id);
	free(r->dir);
	free(r);
}

static void s_record(screen_Screens *self, bool window, const char *id, int64_t max, bool cursor, asuka_call *call) {
	bool idle = false;
	if (!atomic_compare_exchange_strong(&rec_busy, &idle, true)) {
		asuka_error err = {0};
		asuka_error_declared(&err, screen_CaptureError_busy);
		asuka_call_fail(call, &err);
		return;
	}
	atomic_store(&rec_stop, false);
	atomic_store(&rec_frames, 0);
	screen_rec *r = calloc(1, sizeof *r);
	r->call = call;
	r->window = window;
	r->id = asuka_strdup(id ? id : "");
	r->max_ms = max > 0 ? (max / 1000000 > 0 ? max / 1000000 : 1) : 0;
	r->cursor = cursor;
	r->dir = asuka_strdup(asuka_desktop_cache_dir());
	if (!asuka_desktop_spawn(record_off_main, r)) {
		atomic_store(&rec_busy, false);
		free(r->id);
		free(r->dir);
		free(r);
		asuka_error err = {0};
		asuka_error_failed(&err, "screen", 0, "screen: no thread to record on");
		asuka_call_fail(call, &err);
	}
}

static void s_stop_recording(screen_Screens *self, asuka_error *err) {
	if (atomic_load(&rec_busy)) atomic_store(&rec_stop, true);
}

static const screen_Screens_vtable vt = {.displays = s_displays, .watchDisplays = s_watch, .lock = s_lock, .setBars = s_bars, .preventCapture = s_capture,
	.setBrightness = s_set_brightness, .brightness = s_brightness, .watchScreenshots = s_shots, .capture = s_shoot, .windows = s_windows,
	.captureWindow = s_window, .record = s_record, .stopRecording = s_stop_recording};

screen_Screens *screen_make_Screens(asuka_error *err) {
	screen_Screens *s = malloc(sizeof *s);
	s->vt = &vt;
	return s;
}
