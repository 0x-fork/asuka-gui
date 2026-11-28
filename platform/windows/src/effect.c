// effect.c: a view's effect (Style's effect: a shader on what the view
// draws). Its content, the view's tree drawn as it paints (its background,
// border, clip, gradient, material and children) into two DIB sections,
// over black and over white, which tells each pixel's coverage, is read by
// the effect's program as image 3, on the GPU shader.c's Shader element
// renders on (Direct3D 11, the GPU's or WARP, a thread of its own). The
// output shows in the view's picture (picture.c), a window above the view
// in its parent that takes no clicks: it draws what's behind the view (its
// shadow too), then the output, at the view's opacity, turned as the view
// is. The view stays under it, with its children, taking clicks and
// keyboard focus, in UI Automation as it was.
//
// The content is captured again when the picture paints after it went
// stale: a batch applied, the view resized, something inside it drawn
// again (wh_pictures_stale), its effect set. A frame renders whenever the
// content or the uniforms change, and, animated, on a timer (Time running)
// whenever none is rendering, the content's texture kept. Until the first
// frame, and if the program can't run, the view shows as it is.
#include "host.h"
#include "parts.h"
#include "draw.h"

struct wh_fx {
	wh_gpu_code *c;
	bool animated, failed;
	uint32_t *words;  // the core's lanes
	uint32_t nwords;
	int64_t start;   // ns
	bool busy;       // a frame is rendering (it has the content's buffer)
	bool again;      // and the inputs changed since it started
	bool stale;      // the content changed since it was captured
	bool capturing;  // its tree is being drawn: what it draws doesn't make it stale
	uint32_t gen;    // a frame started for an older program is dropped
	wh_gpu_target *t;
	// The capture: the tree over black and over white, cw by ch pixels.
	HDC dc;
	HBITMAP dib[2];
	uint8_t *dpx[2];
	int cw, ch;
	// The content captured last, content_w by content_h (premultiplied
	// BGRA; NULL while a frame has it); fresh: not yet uploaded.
	uint8_t *content;
	int content_w, content_h;
	bool fresh;
	// The output on show, ow by oh, in a DIB selected into out_dc.
	HDC out_dc;
	HBITMAP out, out_old;
	uint8_t *opx;
	int ow, oh;
	uint8_t *spare;  // the buffer the next frame reads back into
	size_t spare_cap;
	wh_gpu_job *job;  // the last frame's, for the next (its program's copy, its lanes)
};

// The views with an effect: every batch makes their content stale.
static node **views;
static uint32_t nviews, capviews;

static void track(node *n) {
	if (nviews == capviews) {
		capviews = capviews ? capviews * 2 : 8;
		views = wh_realloc(views, capviews * sizeof *views);
	}
	views[nviews++] = n;
}

static void untrack(node *n) {
	for (uint32_t i = 0; i < nviews; i++)
		if (views[i] == n) {
			views[i] = views[--nviews];
			return;
		}
}

bool wh_fx_active(const node *n) { return n->fx && n->fx->c && !n->fx->failed && n->hwnd; }

static void fx_clock(node *n) {
	wh_fx *fx = n->fx;
	if (!n->hwnd) return;
	if (fx && wh_fx_active(n) && fx->animated && fx->c->time >= 0) SetTimer(n->hwnd, TIMER_EFFECT, 16, NULL);
	else KillTimer(n->hwnd, TIMER_EFFECT);
}

static void free_capture(wh_fx *fx) {
	for (int i = 0; i < 2; i++) {
		if (fx->dib[i]) DeleteObject(fx->dib[i]);
		fx->dib[i] = NULL, fx->dpx[i] = NULL;
	}
	fx->cw = fx->ch = 0;
}

static void free_output(wh_fx *fx) {
	if (fx->out) {
		SelectObject(fx->out_dc, fx->out_old);
		DeleteObject(fx->out);
	}
	fx->out = NULL, fx->opx = NULL;
	fx->ow = fx->oh = 0;
}

void wh_fx_release(node *n) {
	wh_fx *fx = n->fx;
	if (!fx) return;
	if (n->hwnd) KillTimer(n->hwnd, TIMER_EFFECT);
	untrack(n);
	free_capture(fx);
	if (fx->dc) DeleteDC(fx->dc);
	free_output(fx);
	if (fx->out_dc) DeleteDC(fx->out_dc);
	free(fx->content);
	free(fx->spare);
	if (fx->job) wh_gpu_job_free(fx->job);
	free(fx->words);
	wh_gpu_code_free(fx->c);
	// The target goes on the render thread, after the frames before it (a
	// frame rendering is dropped when it's back).
	wh_gpu_target_release(fx->t);
	free(fx);
	n->fx = NULL;
}

// fail shows the view as it is: its effect doesn't run here.
static void fail(node *n, const char *why) {
	wh_fx *fx = n->fx;
	fx->failed = true;
	wh_log("an effect doesn't run: %s", why);
	fx_clock(n);
	wh_update_picture(n);
	wh_redraw(n);
}

static void start(node *n);

// run renders a frame with the inputs as they are now: once the content is
// captured (the picture's painting does it), after the frame rendering.
static void run(node *n) {
	wh_fx *fx = n->fx;
	if (!wh_fx_active(n)) return;
	if (fx->busy) {
		fx->again = true;
		return;
	}
	if (fx->stale || !fx->content) {
		wh_picture_redraw(n);
		return;
	}
	start(n);
}

void wh_fx_stale(node *n) {
	wh_fx *fx = n->fx;
	if (!fx || fx->capturing || !wh_fx_active(n)) return;
	fx->stale = true;
	wh_picture_redraw(n);
}

void wh_effects_batch_done(void) {
	for (uint32_t i = 0; i < nviews; i++) wh_fx_stale(views[i]);
}

void wh_fx_tick(node *n) {
	if (n->hwnd && IsWindowVisible(n->hwnd)) run(n);
}

static void rendered(wh_gpu_job *j);

static void start(node *n) {
	wh_fx *fx = n->fx;
	wh_gpu_code *c = fx->c;
	if (fx->nwords != c->lanes || !fx->content) return;  // its uniforms come after it
	int w = fx->content_w, h = fx->content_h;
	float k = wh_scale_of(n);
	// The last frame's job again while the program stays: nothing made
	// for a frame of an animation.
	wh_gpu_job *j = fx->job;
	fx->job = NULL;
	if (j && j->gen != fx->gen) {
		wh_gpu_job_free(j);
		j = NULL;
	}
	if (!j) {
		j = wh_alloc(sizeof *j);
		j->c = wh_gpu_code_copy(c);
		j->in = wh_alloc((c->lanes ? c->lanes : 1) * sizeof *j->in);
	}
	uint32_t *in = j->in;
	memcpy(in, fx->words, c->lanes * sizeof *in);
	in[c->size] = wh_f32_bits((float)w / k);
	in[c->size + 1] = wh_f32_bits((float)h / k);
	in[c->scale] = wh_f32_bits(k);
	if (c->time >= 0) in[c->time] = wh_f32_bits((float)((double)(wh_now_ns() - fx->start) / 1e9));
	in[c->layer] = wh_f32_bits((float)w);
	in[c->layer + 1] = wh_f32_bits((float)h);
	j->t = fx->t, j->id = n->id, j->gen = fx->gen, j->w = w, j->h = h;
	j->content = fx->content, j->cw = w, j->ch = h, j->fresh = fx->fresh;
	j->buf = fx->spare, j->buf_cap = fx->spare_cap;
	j->done = rendered;
	fx->content = NULL, fx->fresh = false;
	fx->spare = NULL, fx->spare_cap = 0;
	fx->busy = true, fx->again = false;
	wh_gpu_enqueue(j);
}

static void show(wh_fx *fx, wh_gpu_job *j) {
	if (fx->ow != j->pw || fx->oh != j->ph || !fx->out) {
		free_output(fx);
		if (!fx->out_dc) fx->out_dc = CreateCompatibleDC(NULL);
		fx->out = wh_dib(j->pw, j->ph, &fx->opx);
		if (!fx->out) return;
		fx->out_old = SelectObject(fx->out_dc, fx->out);
		fx->ow = j->pw, fx->oh = j->ph;
	}
	GdiFlush();
	memcpy(fx->opx, j->pix, (size_t)j->pw * (size_t)j->ph * 4);
	free(fx->spare);
	fx->spare = j->pix, fx->spare_cap = (size_t)j->pw * (size_t)j->ph * 4;
	j->pix = NULL;
}

static void rendered(wh_gpu_job *j) {
	node *n = wh_node(j->id);
	wh_fx *fx = n ? n->fx : NULL;
	if (!fx || fx->t != j->t) {
		wh_gpu_job_free(j);
		return;
	}
	fx->busy = false;
	if (!fx->content) {
		// Its content back, for the frames after it.
		fx->content = j->content;
		j->content = NULL;
		if (j->err) fx->fresh = true;
	}
	if (fx->gen == j->gen && !fx->failed) {
		if (j->err) {
			char *why = j->err;
			j->err = NULL;
			wh_gpu_job_free(j);
			fail(n, why);
			free(why);
			return;
		}
		if (j->pix) {
			show(fx, j);
			wh_picture_redraw(n);
		}
	}
	bool again = fx->again || fx->gen != j->gen;
	// Kept for the next frame, its buffers let go of.
	free(j->content);
	free(j->pix);
	j->content = NULL, j->pix = NULL;
	if (j->buf && !fx->spare) fx->spare = j->buf, fx->spare_cap = j->buf_cap;
	else free(j->buf);
	j->buf = NULL, j->buf_cap = 0;
	if (fx->job) wh_gpu_job_free(fx->job);
	fx->job = j;
	fx->again = false;
	if (again) run(n);
	else if (fx->stale) wh_picture_redraw(n);
}

// capture draws the view's tree into the content's buffer.
static bool capture(node *n, wh_fx *fx) {
	RECT r;
	GetClientRect(n->hwnd, &r);
	int w = r.right - r.left, h = r.bottom - r.top;
	if (w <= 0 || h <= 0) return false;
	if (w != fx->cw || h != fx->ch) {
		free_capture(fx);
		for (int i = 0; i < 2; i++)
			if (!(fx->dib[i] = wh_dib(w, h, &fx->dpx[i]))) {
				free_capture(fx);
				return false;
			}
		fx->cw = w, fx->ch = h;
	}
	if (!fx->dc) fx->dc = CreateCompatibleDC(NULL);
	size_t size = (size_t)w * (size_t)h * 4;
	fx->capturing = true;
	for (int i = 0; i < 2; i++) {
		HGDIOBJ old = SelectObject(fx->dc, fx->dib[i]);
		memset(fx->dpx[i], i ? 255 : 0, size);
		wh_draw_view(n, fx->dc, i ? 0xFFFFFFFF : 0xFF000000);
		GdiFlush();
		SelectObject(fx->dc, old);
	}
	fx->capturing = false;
	if (!fx->content || fx->content_w != w || fx->content_h != h) {
		free(fx->content);
		fx->content = wh_alloc(size);
		fx->content_w = w, fx->content_h = h;
	}
	wh_coverage(fx->content, fx->dpx[0], fx->dpx[1], (size_t)w * (size_t)h);
	fx->fresh = true;
	fx->stale = false;
	return true;
}

bool wh_fx_paint(node *n, HDC dc, int x, int y, int w, int h, float deg) {
	wh_fx *fx = n->fx;
	if (!fx || !wh_fx_active(n)) return false;
	if (fx->stale && !fx->busy && capture(n, fx)) start(n);
	if (!fx->out) return false;
	BYTE alpha = (BYTE)lroundf(wh_clampf(n->opacity, 0, 1) * 255);
	if (deg == 0) {
		BLENDFUNCTION bf = {AC_SRC_OVER, 0, alpha, AC_SRC_ALPHA};
		AlphaBlend(dc, x, y, w, h, fx->out_dc, 0, 0, fx->ow, fx->oh, bf);
		return true;
	}
	GpBitmap *b = NULL;
	GdiFlush();
	GdipCreateBitmapFromScan0(fx->ow, fx->oh, fx->ow * 4, PixelFormat32bppPARGB, fx->opx, &b);
	if (!b) return true;
	gfx g = g_new(dc);
	GdipTranslateWorldTransform(g, x + w / 2.0f, y + h / 2.0f, MatrixOrderPrepend);
	GdipRotateWorldTransform(g, deg, MatrixOrderPrepend);
	g_draw_image(g, b, alpha / 255.0f, -w / 2.0f, -h / 2.0f, (float)w, (float)h, 0, 0, (float)fx->ow, (float)fx->oh);
	g_close(g);
	GdipDisposeImage((GpImage *)b);
	return true;
}

static void set_words(wh_fx *fx, uint32_t n) {
	if (fx->nwords == n) return;
	free(fx->words);
	fx->words = wh_alloc((n ? n : 1) * sizeof *fx->words);
	fx->nwords = n;
}

void wh_set_effect_prop(node *n, uint16_t p, const ak_value *v) {
	if (p == AK_PROP_EFFECT) {
		if (!v->s.len) {
			// None: the view as it is.
			if (!n->fx) return;
			wh_fx_release(n);
			wh_update_picture(n);
			wh_redraw(n);
			return;
		}
		wh_fx *fx = n->fx;
		if (!fx) {
			fx = n->fx = wh_alloc(sizeof *fx);
			fx->t = wh_gpu_target_new();
			fx->start = wh_now_ns();
			track(n);
		}
		wh_gpu_code_free(fx->c);
		fx->c = NULL;
		fx->failed = false;
		fx->gen++;
		const uint8_t *b = (const uint8_t *)v->s.p;
		fx->animated = (b[0] & 1) != 0;
		const char *why = NULL;
		fx->c = wh_gpu_decode(b + 1, v->s.len - 1, &why);
		if (fx->c && fx->c->layer < 0) {
			wh_gpu_code_free(fx->c);
			fx->c = NULL;
			why = "its code reads no content: build the app again";
		}
		if (!fx->c) {
			fx->failed = true;
			wh_log("an effect doesn't run: %s", why);
			fx_clock(n);
			wh_update_picture(n);
			wh_redraw(n);
			return;
		}
		set_words(fx, fx->c->lanes);
		fx->stale = true;
		fx_clock(n);
		wh_update_picture(n);
		run(n);
		return;
	}
	if (p == AK_PROP_EFFECT_UNIFORMS) {
		wh_fx *fx = n->fx;
		if (!fx) return;
		uint32_t nw = (uint32_t)(v->s.len / 4);
		set_words(fx, nw);
		for (uint32_t i = 0; i < nw; i++) fx->words[i] = wh_u32((const uint8_t *)v->s.p + 4 * i);
		run(n);
	}
}
