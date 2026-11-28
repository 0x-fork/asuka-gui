// draw.h: what the drawing parts share among themselves (shape.c,
// canvas.c, image.c, shader.c, effect.c, clip.c, picture.c, material.c).
#ifndef ASUKA_WIN_DRAW_H
#define ASUKA_WIN_DRAW_H

#include "host.h"

// shape.c
GpPath *wh_build_path(const uint8_t *b, size_t n, float k);
void wh_style_pen(GpPen *pen, int cap, int join, const float *dash, uint32_t ndash, float phase, float width);

// clip.c
double wh_clip_coverage(int x, int y, int w, int h, double rc);
// wh_clip_coverage4 is wh_clip_coverage's of corners of radii r (top
// left, top right, bottom right, bottom left).
double wh_clip_coverage4(int x, int y, int w, int h, const double r[4]);
void wh_restore_shape(node *n);

// picture.c: a DIB section of w by h pixels (BGRA, top-down) and its
// pixels; whether n's window is shaped to nothing under its picture.
HBITMAP wh_dib(int w, int h, uint8_t **px);
bool wh_picture_shaped(const node *n);
// wh_draw_view draws n's tree into dc, n's top left at dc's origin, as it
// paints, over fill: what's behind a view in it that isn't opaque stops at
// n, whose own drawing is over fill there too (a control's background,
// drawn from its parents', is n's, not what's behind n).
void wh_draw_view(node *n, HDC dc, ARGB fill);
// wh_picture_redraw draws n's picture again.
// wh_coverage is the premultiplied pixels a drawing is, from it over black
// and over white (px pixels each).
void wh_coverage(uint8_t *out, const uint8_t *black, const uint8_t *white, size_t px);
void wh_picture_redraw(node *n);

// shader.c: the GPU (Direct3D 11) the Shader element and effects share. A
// program's code (internal/shadercode's Encode): its HLSL and its lanes.
typedef struct {
	char *hlsl;  // the pixel shader: asuka_ps
	uint32_t lanes, size, scale;
	int32_t time;   // -1: no float Time
	int32_t layer;  // the content image's size's two lanes (an effect's); -1: none
	uint32_t cb_size;
	uint32_t *offsets;  // per lane, in cbuffer b0
} wh_gpu_code;

wh_gpu_code *wh_gpu_decode(const uint8_t *b, size_t n, const char **why);
wh_gpu_code *wh_gpu_code_copy(const wh_gpu_code *c);
void wh_gpu_code_free(wh_gpu_code *c);

// A program's own on the GPU (its textures, its constant buffers), which
// only the render thread touches; wh_gpu_target_release lets it go there,
// after the frames before it.
typedef struct wh_gpu_target wh_gpu_target;
wh_gpu_target *wh_gpu_target_new(void);
void wh_gpu_target_release(wh_gpu_target *t);

// A frame to render on the render thread, w by h pixels, and what it gave;
// done gets it back on the main thread (wh_post), to free with
// wh_gpu_job_free.
typedef struct wh_gpu_job {
	wh_gpu_target *t;
	bool release;  // let the target go instead
	uint32_t id, gen;
	wh_gpu_code *c;  // the render thread's own copy
	uint32_t *in;    // its lanes
	int w, h;
	uint8_t *buf;  // a buffer for the frame, if it's big enough
	size_t buf_cap;
	// An effect's: the view's content, cw by ch pixels of premultiplied
	// BGRA, image 3 (t3); fresh: changed since the target's last frame.
	uint8_t *content;
	int cw, ch;
	bool fresh;
	// What it gave: premultiplied BGRA, pw by ph, or why not.
	uint8_t *pix;
	int pw, ph;
	char *err;
	void (*done)(struct wh_gpu_job *j);
	struct wh_gpu_job *next;
} wh_gpu_job;

void wh_gpu_enqueue(wh_gpu_job *j);
void wh_gpu_job_free(wh_gpu_job *j);
uint32_t wh_f32_bits(float f);

// image.c: RGBA, not premultiplied, as premultiplied BGRA (in place).
void wh_premultiply_rgba(uint8_t *px, size_t n);

#endif
