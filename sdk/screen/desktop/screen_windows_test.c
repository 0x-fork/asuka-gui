// screen_windows_test.c: Screens.capture on Windows (platform/windows'
// TestStdViews, in the signed-in session): screen_windows.c, included,
// captures each monitor as the vtable's capture does on its worker. Each
// PNG is its monitor's mode in pixels; the primary's shows a window of
// one color the test puts on it; a display that isn't there is
// CaptureError.notAvailable.
//
// Windows: a window of the test's own is in windows() (its title, its
// app, its bounds) and its picture is its pixels, its color even under
// another window (Graphics Capture); a window that isn't there is
// notAvailable. Recordings: the window until it's stopped and the primary
// display until its time, each an MPEG-4 movie of its size (its track
// header's), with frames written.
#include "screen_windows.c"

#include <stdio.h>

static int failures;

#define CHECK(c, ...)                                      \
	do {                                                   \
		if (!(c)) {                                        \
			printf("%s:%d: %s: ", __FILE__, __LINE__, #c); \
			printf(__VA_ARGS__);                           \
			printf("\n");                                  \
			failures++;                                    \
		}                                                  \
	} while (0)

static void pump(void) {
	MSG msg;
	while (PeekMessageW(&msg, NULL, 0, 0, PM_REMOVE)) {
		TranslateMessage(&msg);
		DispatchMessageW(&msg);
	}
}

// png_size reads a PNG's IHDR: false if it isn't one.
static bool png_size(const char *path, UINT *w, UINT *h) {
	FILE *f = fopen(path, "rb");
	if (!f) return false;
	unsigned char b[24];
	bool ok = fread(b, 1, sizeof b, f) == sizeof b && memcmp(b, "\x89PNG\r\n\x1a\n", 8) == 0 && memcmp(b + 12, "IHDR", 4) == 0;
	fclose(f);
	if (ok) {
		*w = (UINT)b[16] << 24 | (UINT)b[17] << 16 | (UINT)b[18] << 8 | b[19];
		*h = (UINT)b[20] << 24 | (UINT)b[21] << 16 | (UINT)b[22] << 8 | b[23];
	}
	return ok;
}

static LRESULT CALLBACK solid(HWND hwnd, UINT m, WPARAM wp, LPARAM lp) { return DefWindowProcW(hwnd, m, wp, lp); }

// box_at finds the MPEG-4 box of type t in [p, end): its content.
static const uint8_t *box_at(const uint8_t *p, const uint8_t *end, const char *t, const uint8_t **content_end) {
	while (end - p >= 8) {
		uint32_t n = (uint32_t)p[0] << 24 | (uint32_t)p[1] << 16 | (uint32_t)p[2] << 8 | p[3];
		if (n < 8 || n > (size_t)(end - p)) return NULL;
		if (memcmp(p + 4, t, 4) == 0) {
			*content_end = p + n;
			return p + 8;
		}
		p += n;
	}
	return NULL;
}

// movie_size reads an MPEG-4 movie's video track's size (its tkhd's):
// false if it isn't one.
static bool movie_size(const char *path, int *w, int *h) {
	FILE *f = fopen(path, "rb");
	if (!f) return false;
	fseek(f, 0, SEEK_END);
	long n = ftell(f);
	fseek(f, 0, SEEK_SET);
	uint8_t *b = n > 0 ? malloc((size_t)n) : NULL;
	bool ok = b && fread(b, 1, (size_t)n, f) == (size_t)n;
	fclose(f);
	const uint8_t *e, *moov = NULL, *trak = NULL, *tkhd = NULL;
	if (ok) moov = box_at(b, b + n, "moov", &e);
	if (moov) trak = box_at(moov, e, "trak", &e);
	if (trak) tkhd = box_at(trak, e, "tkhd", &e);
	ok = tkhd && e - tkhd >= 84;
	if (ok) {
		const uint8_t *wh = e - 8;  // width and height, 16.16, last
		*w = (int)((uint32_t)wh[0] << 8 | wh[1]);
		*h = (int)((uint32_t)wh[4] << 8 | wh[5]);
	}
	free(b);
	return ok;
}

static DWORD WINAPI record_thread(LPVOID p) {
	screen_rec *r = p;
	asuka_error err = {0};
	char *path = record_run(r, &err);
	if (!path) printf("record_run: status %d, %s\n", err.status, err.message ? err.message : "");
	asuka_error_free(&err);
	free(r->dir);
	r->dir = path;  // the movie's
	return 0;
}

static void repaint(HWND hwnd, COLORREF c) {
	HBRUSH b = CreateSolidBrush(c);
	SetClassLongPtrW(hwnd, GCLP_HBRBACKGROUND, (LONG_PTR)b);
	InvalidateRect(hwnd, NULL, TRUE);
	UpdateWindow(hwnd);
}

int main(void) {
	setvbuf(stdout, NULL, _IONBF, 0);
	SetProcessDpiAwarenessContext(DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2);  // as the host does
	char dir[MAX_PATH];
	GetFullPathNameA(".", MAX_PATH, dir, NULL);

	// Each display displays() says, at its mode's size.
	screen_list_Display ds = read_displays();
	CHECK(ds.len > 0, "no displays");
	for (size_t i = 0; i < ds.len; i++) {
		asuka_error err = {0};
		int w = 0, h = 0;
		char *path = shoot(ds.data[i].id, dir, &w, &h, &err);
		CHECK(path != NULL, "%s: status %d, %s", ds.data[i].id, err.status, err.message ? err.message : "");
		if (!path) {
			asuka_error_free(&err);
			continue;
		}
		DEVMODEW dm;
		memset(&dm, 0, sizeof dm);
		dm.dmSize = sizeof dm;
		wchar_t *dev = asuka_wide(ds.data[i].id);
		BOOL mode = EnumDisplaySettingsW(dev, ENUM_CURRENT_SETTINGS, &dm);
		free(dev);
		UINT pw = 0, ph = 0;
		CHECK(png_size(path, &pw, &ph), "%s isn't a PNG", path);
		CHECK(pw == (UINT)w && ph == (UINT)h, "%s: %ux%u, said %dx%d", path, pw, ph, w, h);
		if (mode) CHECK(pw == dm.dmPelsWidth && ph == dm.dmPelsHeight, "%s: %ux%u, the mode %lux%lu", ds.data[i].id, pw, ph, dm.dmPelsWidth, dm.dmPelsHeight);
		CHECK(strncmp(path, dir, strlen(dir)) == 0 && strstr(path, "\\asuka-screen\\capture-"), "%s: not in the caches", path);
		printf("%s (%s, scale %.2f): %ux%u, %s\n", ds.data[i].id, ds.data[i].name, ds.data[i].scale, pw, ph, path);
		DeleteFileA(path);
		free(path);
	}
	screen_list_Display_free(&ds);

	// The primary ("") shows what's on it: a magenta window at 100, 100.
	WNDCLASSW wc = {0};
	wc.lpfnWndProc = solid;
	wc.hInstance = GetModuleHandleW(NULL);
	wc.hbrBackground = CreateSolidBrush(RGB(255, 0, 255));
	wc.lpszClassName = L"screen_test_solid";
	RegisterClassW(&wc);
	HWND win = CreateWindowExW(WS_EX_TOPMOST | WS_EX_TOOLWINDOW, wc.lpszClassName, L"", WS_POPUP | WS_VISIBLE, 100, 100, 200, 200, NULL, NULL, wc.hInstance, NULL);
	CHECK(win != NULL, "no window");
	UpdateWindow(win);
	HRESULT(WINAPI * dwm_flush)(void) = NULL;
	HMODULE dwm = LoadLibraryExW(L"dwmapi.dll", NULL, LOAD_LIBRARY_SEARCH_SYSTEM32);
	if (dwm) *(FARPROC *)&dwm_flush = GetProcAddress(dwm, "DwmFlush");
	bool seen = false;
	for (int tries = 0; tries < 100 && !seen; tries++) {  // until DWM has composed it
		pump();
		if (dwm_flush) dwm_flush();  // dwmapi isn't linked for a package
		asuka_error err = {0};
		int w = 0, h = 0;
		char *path = shoot("", dir, &w, &h, &err);
		if (!path) {
			CHECK(path != NULL, "the primary: status %d, %s", err.status, err.message ? err.message : "");
			asuka_error_free(&err);
			break;
		}
		UINT iw = 0, ih = 0;
		uint8_t *px = NULL;
		if (asuka_win_image_load(path, &iw, &ih, &px) && iw > 200 && ih > 200) {
			const uint8_t *p = px + ((size_t)200 * iw + 200) * 4;  // BGRA, the window's middle
			seen = p[0] == 255 && p[1] == 0 && p[2] == 255 && p[3] == 255;
		}
		free(px);
		DeleteFileA(path);
		free(path);
		if (!seen) Sleep(20);
	}
	CHECK(seen, "the primary's capture doesn't show the window");
	DestroyWindow(win);

	// ---- Windows ----
	WNDCLASSW tc = {0};
	tc.lpfnWndProc = solid;
	tc.hInstance = GetModuleHandleW(NULL);
	tc.hbrBackground = CreateSolidBrush(RGB(255, 0, 255));
	tc.lpszClassName = L"screen_test_titled";
	RegisterClassW(&tc);
	HWND titled = CreateWindowExW(0, tc.lpszClassName, L"asuka screen test", WS_OVERLAPPEDWINDOW | WS_VISIBLE, 150, 150, 400, 300, NULL, NULL, tc.hInstance, NULL);
	CHECK(titled != NULL, "no titled window");
	UpdateWindow(titled);
	pump();
	char id[32];
	snprintf(id, sizeof id, "%llu", (unsigned long long)(uintptr_t)titled);
	screen_list_Window ws = list_windows();
	const screen_Window *mine = NULL;
	for (size_t i = 0; i < ws.len; i++) {
		if (strcmp(ws.data[i].id, id) == 0) mine = &ws.data[i];
		CHECK(*ws.data[i].title, "%s: a window without a title listed", ws.data[i].id);
	}
	CHECK(mine != NULL, "the test's window isn't listed (%zu windows)", ws.len);
	if (mine) {
		printf("window %s: \"%s\" of %s, %.0f,%.0f %.0fx%.0f\n", mine->id, mine->title, mine->app, mine->bounds.x, mine->bounds.y, mine->bounds.width,
		       mine->bounds.height);
		CHECK(strcmp(mine->title, "asuka screen test") == 0, "its title: %s", mine->title);
		CHECK(*mine->app, "no app");
		CHECK(mine->bounds.width > 300 && mine->bounds.width < 500 && mine->bounds.height > 200 && mine->bounds.height < 400, "its bounds: %.0fx%.0f",
		      mine->bounds.width, mine->bounds.height);
	}
	screen_list_Window_free(&ws);

	// Its picture, under another window: its own pixels.
	HWND over = CreateWindowExW(WS_EX_TOPMOST | WS_EX_TOOLWINDOW, wc.lpszClassName, L"", WS_POPUP | WS_VISIBLE, 100, 100, 600, 500, NULL, NULL,
	                            wc.hInstance, NULL);
	SetClassLongPtrW(over, GCLP_HBRBACKGROUND, (LONG_PTR)CreateSolidBrush(RGB(0, 200, 0)));
	InvalidateRect(over, NULL, TRUE);
	UpdateWindow(over);
	pump();
	if (dwm_flush) dwm_flush();
	{
		asuka_error e = {0};
		int pw = 0, ph = 0;
		char *path = shoot_window(id, dir, NULL, &pw, &ph, &e);
		CHECK(path != NULL, "the window's picture: status %d, %s", e.status, e.message ? e.message : "");
		if (path) {
			UINT iw = 0, ih = 0;
			uint8_t *px = NULL;
			if (asuka_win_image_load(path, &iw, &ih, &px)) {
				const uint8_t *p = px + ((size_t)(ih / 2) * iw + iw / 2) * 4;  // BGRA, its middle
				CHECK(p[0] > 200 && p[1] < 60 && p[2] > 200, "its middle is %d,%d,%d (BGR), not magenta", p[0], p[1], p[2]);
				CHECK((int)iw == pw && (int)ih == ph && iw > 300 && ih > 200, "%ux%u, said %dx%d", iw, ih, pw, ph);
				free(px);
			} else {
				CHECK(false, "%s isn't a picture", path);
			}
			DeleteFileA(path);
			free(path);
		}
		asuka_error_free(&e);
	}
	DestroyWindow(over);
	{
		asuka_error e = {0};
		int pw, ph;
		char *path = shoot_window("1", dir, NULL, &pw, &ph, &e);
		CHECK(path == NULL && e.status == ASUKA_DECLARED && e.index == screen_CaptureError_notAvailable, "a window that isn't there: status %d", e.status);
		free(path);
		asuka_error_free(&e);
	}

	// ---- Recordings ----
	if (!capture_supported()) {
		printf("no Graphics Capture: the recordings not checked\n");
	} else {
		// The window, until stopped (its color changing: frames to write).
		screen_rec r = {.window = true, .id = id, .cursor = true, .dir = asuka_strdup(dir)};
		atomic_store(&rec_stop, false);
		atomic_store(&rec_frames, 0);
		HANDLE t = CreateThread(NULL, 0, record_thread, &r, 0, NULL);
		for (int i = 0; i < 2000 && atomic_load(&rec_frames) < 5 && WaitForSingleObject(t, 0) == WAIT_TIMEOUT; i++) {
			repaint(titled, i % 2 ? RGB(255, 0, 255) : RGB(0, 0, 255));
			pump();
			Sleep(5);
		}
		CHECK(atomic_load(&rec_frames) >= 5, "%d frames written", atomic_load(&rec_frames));
		atomic_store(&rec_stop, true);
		while (WaitForSingleObject(t, 10) == WAIT_TIMEOUT) pump();
		CloseHandle(t);
		RECT cr;
		DPI_AWARENESS_CONTEXT was = physical();
		if (FAILED(dwm_attribute(titled, 9, &cr, sizeof cr))) GetWindowRect(titled, &cr);
		unphysical(was);
		int mw = 0, mh = 0;
		CHECK(r.dir && movie_size(r.dir, &mw, &mh), "the window's movie: %s", r.dir ? r.dir : "none");
		CHECK(abs(mw - (int)(cr.right - cr.left)) <= 2 && abs(mh - (int)(cr.bottom - cr.top)) <= 2, "the window's movie is %dx%d, the window %ldx%ld", mw, mh,
		      cr.right - cr.left, cr.bottom - cr.top);
		printf("the window's movie: %dx%d, %s\n", mw, mh, r.dir ? r.dir : "");
		if (r.dir) DeleteFileA(r.dir);
		free(r.dir);

		// The primary display, until its time.
		screen_rec d = {.window = false, .id = "", .max_ms = 400, .cursor = true, .dir = asuka_strdup(dir)};
		atomic_store(&rec_stop, false);
		t = CreateThread(NULL, 0, record_thread, &d, 0, NULL);
		for (int i = 0; WaitForSingleObject(t, 10) == WAIT_TIMEOUT; i++) {
			repaint(titled, i % 2 ? RGB(255, 0, 255) : RGB(0, 0, 255));
			pump();
		}
		CloseHandle(t);
		CHECK(d.dir && movie_size(d.dir, &mw, &mh) && mw > 0 && mh > 0, "the display's movie: %s", d.dir ? d.dir : "none");
		printf("the display's movie: %dx%d\n", mw, mh);
		if (d.dir) DeleteFileA(d.dir);
		free(d.dir);
	}
	DestroyWindow(titled);

	// No such display.
	asuka_error err = {0};
	int w, h;
	char *none = shoot("\\\\.\\DISPLAY99", dir, &w, &h, &err);
	CHECK(none == NULL && err.status == ASUKA_DECLARED && err.index == screen_CaptureError_notAvailable, "status %d index %u", err.status, err.index);
	free(none);
	asuka_error_free(&err);

	printf(failures ? "FAIL\n" : "ok\n");
	return failures ? 1 : 0;
}
