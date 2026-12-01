// consts.c: values made at build time, written as bytes by their
// descriptors and read back (consts.h).
#include "rt/consts.h"

extern const char *ak_json_field_desc(const ak_shape *s, int i);
extern const char *ak_json_case_desc(const ak_shape *s, int c, int i);

// A tuple's descriptor, "(", doesn't name its shape (JSON never reads
// one): its bytes start with the shape's name, which reading looks up.

static ak_kind kind_of(const char *d) {
	switch (*d) {
	case 'i':
	case 'n':
	case 'e':
	case 'r':
		return AK_K_INT;
	case 'f':
		return AK_K_FLOAT;
	case 'b':
		return AK_K_BOOL;
	default:
		return AK_K_REF;
	}
}

static const char *end_of(const char *d) {
	for (;;) {
		switch (*d) {
		case '?':
		case '[':
		case '{':
		case '<':
			d++;
			continue;
		case 'S':
		case 'E':
		case 'J':
		case 'e': {
			const char *q = strchr(d, ';');
			return q ? q + 1 : d + strlen(d);
		}
		case 'm':
			return end_of(end_of(d + 1));
		case 'n':
			return d[1] ? d + 2 : d + 1;
		case '\0':
			return d;
		default:
			return d + 1;
		}
	}
}

static const ak_shape *named(const ak_json_types *t, const char *name, size_t n) {
	return t && t->shape ? t->shape(t->ctx, name, n) : NULL;
}

// The shape a descriptor names (S, E, J: up to its ';').
static const ak_shape *desc_shape(const ak_json_types *t, const char *d) {
	const char *q = strchr(d + 1, ';');
	return q ? named(t, d + 1, (size_t)(q - d - 1)) : NULL;
}

static bool same_shape(const ak_shape *a, const ak_shape *b) {
	return a == b || (a && b && strcmp(a->name, b->name) == 0);
}

// ---- Writing ----

typedef struct {
	ak_buf *out;
	const ak_json_types *t;
	int depth;
} enc;

static bool put(enc *e, ak_val v, const char *d);

static void put_str(ak_buf *b, const void *p, uint32_t n) {
	ak_buf_u32(b, n);
	ak_buf_put(b, p, n);
}

static bool put_fields(enc *e, const ak_shape *s, const ak_val *f, uint16_t n, int c) {
	for (uint16_t i = 0; i < n; i++) {
		const char *fd = c < 0 ? ak_json_field_desc(s, i) : ak_json_case_desc(s, c, i);
		uint8_t k = c < 0 ? s->kinds[i] : s->cases[c].kinds[i];
		if (kind_of(fd) != (ak_kind)k || !put(e, f[i], fd)) return false;
	}
	return true;
}

static bool put(enc *e, ak_val v, const char *d) {
	if (++e->depth > AK_JSON_MAX_DEPTH) return false;
	bool ok = false;
	const ak_obj *o = v.p;
	switch (*d) {
	case 'i':
	case 'n':
	case 'e':
	case 'r':
		ak_buf_u64(e->out, (uint64_t)v.i);
		ok = true;
		break;
	case 'f':
		ak_buf_f64(e->out, v.f);
		ok = true;
		break;
	case 'b':
		ak_buf_u8(e->out, v.i != 0);
		ok = true;
		break;
	case '?':
		if (!o) {
			ak_buf_u8(e->out, 0);
			ok = true;
			break;
		}
		ak_buf_u8(e->out, 1);
		if (kind_of(d + 1) != AK_K_REF) {
			if (o->tag != AK_TAG_BOX) break;
			v = ((const ak_box *)o)->v;
		}
		ok = put(e, v, d + 1);
		break;
	case 's':
		if (!o || o->tag != AK_TAG_STR) break;
		put_str(e->out, ((const ak_str *)o)->data, ((const ak_str *)o)->len);
		ok = true;
		break;
	case 'y':
		if (!o || o->tag != AK_TAG_BYTES) break;
		put_str(e->out, ((const ak_bytes *)o)->data, ((const ak_bytes *)o)->len);
		ok = true;
		break;
	case '[': {
		if (!o || o->tag != AK_TAG_ARR) break;
		const ak_arr *a = v.p;
		ak_buf_u32(e->out, a->len);
		ok = true;
		for (uint32_t i = 0; ok && i < a->len; i++) ok = put(e, ak_arr_get(a, i), d + 1);
		break;
	}
	case '<':
	case '{':
	case 'm': {
		if (!o || o->tag != AK_TAG_MAP) break;
		const ak_map *m = v.p;
		if (ak_map_is_set(m) != (*d == '<')) break;
		ak_buf_u32(e->out, m->live);
		const char *kd = *d == '{' ? "s" : d + 1, *vd = *d == 'm' ? end_of(d + 1) : d + 1;
		ok = true;
		for (uint32_t i = 0; ok && i < m->len; i++) {
			if (m->dead[i]) continue;
			ok = put(e, m->keys[i], kd) && (*d == '<' || put(e, m->vals[i], vd));
		}
		break;
	}
	case 'S':
	case '(': {
		if (!o || o->tag != AK_TAG_STRUCT) break;
		const ak_struct *s = v.p;
		if (*d == 'S' && !same_shape(s->shape, desc_shape(e->t, d))) break;
		if (*d == '(') put_str(e->out, s->shape->name, (uint32_t)strlen(s->shape->name));
		ok = put_fields(e, s->shape, s->f, s->shape->nfields, -1);
		break;
	}
	case 'E':
	case 'J': {
		if (!o || o->tag != AK_TAG_ENUM) break;
		const ak_enum *en = v.p;
		if (!same_shape(en->shape, desc_shape(e->t, d))) break;
		uint16_t c = ak_enum_case(en);
		ak_buf_u16(e->out, c);
		ok = put_fields(e, en->shape, en->f, en->shape->cases[c].nfields, c);
		break;
	}
	}
	e->depth--;
	return ok;
}

bool ak_consts_encode(ak_buf *out, ak_val v, const char *d, const ak_json_types *t) {
	enc e = {out, t, 0};
	return put(&e, v, d);
}

// ---- Reading ----

typedef struct {
	const uint8_t *p, *end;
	const ak_json_types *t;
	int depth;
} dec;

static bool get(dec *r, const char *d, ak_val *out);

static bool take(dec *r, void *to, size_t n) {
	if ((size_t)(r->end - r->p) < n) return false;
	memcpy(to, r->p, n);
	r->p += n;
	return true;
}

// Little-endian, as ak_buf writes them.
static bool get_u64(dec *r, uint64_t *v) {
	uint8_t b[8];
	if (!take(r, b, 8)) return false;
	*v = 0;
	for (int i = 7; i >= 0; i--) *v = *v << 8 | b[i];
	return true;
}

static bool get_u32(dec *r, uint32_t *v) {
	uint8_t b[4];
	if (!take(r, b, 4)) return false;
	*v = (uint32_t)b[0] | (uint32_t)b[1] << 8 | (uint32_t)b[2] << 16 | (uint32_t)b[3] << 24;
	return true;
}

static bool get_u16(dec *r, uint16_t *v) {
	uint8_t b[2];
	if (!take(r, b, 2)) return false;
	*v = (uint16_t)(b[0] | b[1] << 8);
	return true;
}

// get_bytes is a length and that many bytes, borrowed from the input.
static bool get_bytes(dec *r, const uint8_t **p, uint32_t *n) {
	if (!get_u32(r, n) || (size_t)(r->end - r->p) < *n) return false;
	*p = r->p;
	r->p += *n;
	return true;
}

static bool get_fields(dec *r, const ak_shape *s, ak_val *f, uint16_t n, int c) {
	for (uint16_t i = 0; i < n; i++) {
		const char *fd = c < 0 ? ak_json_field_desc(s, i) : ak_json_case_desc(s, c, i);
		uint8_t k = c < 0 ? s->kinds[i] : s->cases[c].kinds[i];
		if (kind_of(fd) != (ak_kind)k || !get(r, fd, &f[i])) return false;
	}
	return true;
}

static const ak_shape *elem_shape(dec *r, const char *ed) {
	return *ed == 'S' || *ed == 'E' || *ed == 'J' ? desc_shape(r->t, ed) : NULL;
}

static bool get(dec *r, const char *d, ak_val *out) {
	*out = (ak_val){0};
	if (++r->depth > AK_JSON_MAX_DEPTH) return false;
	bool ok = false;
	switch (*d) {
	case 'i':
	case 'n':
	case 'e':
	case 'r': {
		uint64_t u = 0;
		ok = get_u64(r, &u);
		out->i = (int64_t)u;
		break;
	}
	case 'f': {
		uint64_t u = 0;
		ok = get_u64(r, &u);
		memcpy(&out->f, &u, sizeof u);
		break;
	}
	case 'b': {
		uint8_t b = 0;
		ok = take(r, &b, 1) && b <= 1;
		out->i = b;
		break;
	}
	case '?': {
		uint8_t some = 0;
		if (!take(r, &some, 1) || some > 1) break;
		if (!some) {
			ok = true;
			break;
		}
		ak_val v;
		if (!get(r, d + 1, &v)) break;
		ak_kind k = kind_of(d + 1);
		*out = k == AK_K_REF ? v : (ak_val){.p = ak_box_new(k, v)};
		ok = true;
		break;
	}
	case 's':
	case 'y': {
		const uint8_t *p;
		uint32_t n;
		if (!get_bytes(r, &p, &n)) break;
		out->p = *d == 's' ? (void *)ak_str_new((const char *)p, n) : (void *)ak_bytes_new(p, n);
		ok = true;
		break;
	}
	case '[': {
		uint32_t n;
		if (!get_u32(r, &n)) break;
		const char *ed = d + 1;
		ak_arr *a = ak_arr_new(ak_desc_arr_kind(ed, kind_of(ed)), elem_shape(r, ed), n < 4096 ? n : 4096);
		if (*ed == 's') a->h.flags = 1;
		ok = true;
		for (uint32_t i = 0; ok && i < n; i++) {
			ak_val v;
			if ((ok = get(r, ed, &v))) ak_arr_push(&a, v);
		}
		if (ok) out->p = a;
		else ak_release(a);
		break;
	}
	case '<': {
		uint32_t n;
		if (!get_u32(r, &n)) break;
		const char *ed = d + 1;
		ak_map *s = ak_set_new(kind_of(ed), *ed == 's');
		ok = true;
		for (uint32_t i = 0; ok && i < n; i++) {
			ak_val v;
			if ((ok = get(r, ed, &v))) ak_set_insert(&s, v);
		}
		if (ok) out->p = s;
		else ak_release(s);
		break;
	}
	case '{':
	case 'm': {
		uint32_t n;
		if (!get_u32(r, &n)) break;
		const char *kd = *d == '{' ? "s" : d + 1, *vd = *d == 'm' ? end_of(d + 1) : d + 1;
		ak_kind kk = kind_of(kd), vk = kind_of(vd);
		ak_map *m = ak_map_new(kk, *kd == 's', vk, elem_shape(r, vd));
		ok = true;
		for (uint32_t i = 0; ok && i < n; i++) {
			ak_val k, v;
			if (!(ok = get(r, kd, &k))) break;
			if (!(ok = get(r, vd, &v))) {
				ak_release_val(k, kk);
				break;
			}
			ak_map_set(&m, k, v);
		}
		if (ok) out->p = m;
		else ak_release(m);
		break;
	}
	case 'S':
	case '(': {
		const ak_shape *s;
		if (*d == 'S') {
			s = desc_shape(r->t, d);
		} else {
			const uint8_t *p;
			uint32_t n;
			s = get_bytes(r, &p, &n) ? named(r->t, (const char *)p, n) : NULL;
		}
		if (!s || s->ncases) break;
		ak_struct *o = ak_struct_new(s);
		ok = get_fields(r, s, o->f, s->nfields, -1);
		if (ok) out->p = o;
		else ak_release(o);
		break;
	}
	case 'E':
	case 'J': {
		const ak_shape *s = desc_shape(r->t, d);
		uint16_t c;
		if (!s || !get_u16(r, &c) || c >= s->ncases) break;
		uint16_t n = s->cases[c].nfields;
		ak_enum *o = ak_enum_new(s, c);
		if (n == 0) {
			out->p = o;  // a payloadless case: a shared immortal
			ok = true;
			break;
		}
		ok = get_fields(r, s, o->f, n, c);
		if (ok) out->p = o;
		else ak_release(o);
		break;
	}
	}
	r->depth--;
	return ok;
}

bool ak_consts_decode(const uint8_t *p, size_t n, const char *d, const ak_json_types *t, ak_val *out) {
	dec r = {p, p + n, t, 0};
	ak_val v;
	if (!get(&r, d, &v)) return false;
	if (r.p != r.end) {
		ak_release_val(v, kind_of(d));
		return false;
	}
	*out = v;
	return true;
}
