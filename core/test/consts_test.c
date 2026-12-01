#include "t.h"
#include "rt/consts.h"

// Values made at build time (rt/consts.h): written by their descriptors
// and read back whole, or refused.

// struct Point { x: int; label: string?; tags: [string] }
static const uint8_t point_kinds[] = {AK_K_INT, AK_K_REF, AK_K_REF};
static const char *const point_names[] = {"x\0i", "label\0?s", "tags\0[s"};
static const ak_shape point = {.name = "Point", .nfields = 3, .kinds = point_kinds, .names = point_names};

// A tuple (int, float?): its fields named by place.
static const uint8_t pair_kinds[] = {AK_K_INT, AK_K_REF};
static const char *const pair_names[] = {"0\0i", "1\0?f"};
static const ak_shape pair = {.name = "(int,float?)", .nfields = 2, .kinds = pair_kinds, .names = pair_names};

// enum Shape { circle(radius: float, at: Point), dot }
static const uint8_t circle_kinds[] = {AK_K_FLOAT, AK_K_REF};
static const char *const circle_names[] = {"radius\0f", "at\0SPoint;"};
static const ak_case shape_cases[] = {
	{.name = "circle", .nfields = 2, .kinds = circle_kinds, .names = circle_names},
	{.name = "dot"},
};
static ak_shape shape_enum = {.name = "Shape", .ncases = 2, .cases = shape_cases};

// struct Handler { run: fn() }: a closure's field, which isn't data.
static const uint8_t handler_kinds[] = {AK_K_REF};
static const char *const handler_names[] = {"run\0-"};
static const ak_shape handler = {.name = "Handler", .nfields = 1, .kinds = handler_kinds, .names = handler_names};

static const ak_shape *shape(void *ctx, const char *name, size_t n) {
	AK_UNUSED(ctx);
	const ak_shape *all[] = {&point, &pair, &shape_enum, &handler};
	for (size_t i = 0; i < sizeof all / sizeof all[0]; i++)
		if (strlen(all[i]->name) == n && memcmp(all[i]->name, name, n) == 0) return all[i];
	return NULL;
}

static const ak_json_types types = {shape, NULL, NULL};

// roundtrip writes v by d, reads it back and checks that it's written as
// JSON (by jd, print's descriptor where JSON can't say it) as before.
static void roundtrip(ak_val v, const char *d, const char *jd) {
	ak_buf b = {0};
	REQUIRE(ak_consts_encode(&b, v, d, &types));
	ak_val back;
	REQUIRE(ak_consts_decode(b.data, b.len, d, &types, &back));
	ak_str *was = ak_json_encode(v, jd, &types, 0), *is = ak_json_encode(back, jd, &types, 0);
	CHECK_EQ_STR(is->data, was->data);
	// A byte short, or one too many, isn't a value.
	ak_val no;
	CHECK(!ak_consts_decode(b.data, b.len - 1, d, &types, &no));
	ak_buf_u8(&b, 0);
	CHECK(!ak_consts_decode(b.data, b.len, d, &types, &no));
	ak_release(was);
	ak_release(is);
	ak_release_val(back, d[0] == 'i' || d[0] == 'f' || d[0] == 'b' ? AK_K_INT : AK_K_REF);
	ak_buf_free(&b);
}

static ak_val json(const char *src, const char *d) {
	ak_val v = ak_json_decode(src, strlen(src), d, &types);
	CHECK(!ak_error_pending());
	return v;
}

TEST(scalars_and_strings) {
	roundtrip((ak_val){.i = -9223372036854775807LL - 1}, "i", "i");
	roundtrip((ak_val){.f = 0.1}, "f", "f");
	roundtrip((ak_val){.i = 1}, "b", "b");
	ak_val s = json("\"héllo \\u0000 there\"", "s");
	roundtrip(s, "s", "s");
	ak_release(s.p);
}

TEST(collections) {
	int64_t live = ak_obj_live;
	ak_val a = json("[[1,2],[],[3]]", "[[i");
	roundtrip(a, "[[i", "[[i");
	ak_release(a.p);
	ak_val sized = json("[0,255,7]", "[n4");  // [u8]: packed bytes
	roundtrip(sized, "[n4", "[n4");
	ak_release(sized.p);
	ak_val bools = json("[true,false,true]", "[b");
	roundtrip(bools, "[b", "[b");
	ak_release(bools.p);
	ak_val set = json("[\"b\",\"a\"]", "<s");
	roundtrip(set, "<s", "<s");
	ak_release(set.p);
	ak_val m = json("{\"z\":[1],\"a\":[]}", "{[i");
	roundtrip(m, "{[i", "{[i");
	ak_release(m.p);
	ak_val opt = json("[1,null,3]", "[?i");
	roundtrip(opt, "[?i", "[?i");
	ak_release(opt.p);
	ak_val by = json("\"AAEC/w==\"", "y");
	roundtrip(by, "y", "y");
	ak_release(by.p);
	CHECK_EQ_INT(ak_obj_live, live);  // what reading made, and refused, is freed
}

TEST(int_keyed_maps) {
	ak_map *m = ak_map_new(AK_K_INT, false, AK_K_REF, NULL);
	ak_map_set(&m, (ak_val){.i = 7}, (ak_val){.p = ak_str_c("seven")});
	ak_map_set(&m, (ak_val){.i = -1}, (ak_val){.p = ak_str_c("less")});
	roundtrip((ak_val){.p = m}, "mis", "mis");
	ak_release(m);
}

TEST(structs_tuples_enums) {
	int64_t live = ak_obj_live;
	ak_val p = json("{\"x\":3,\"label\":null,\"tags\":[\"a\"]}", "SPoint;");
	roundtrip(p, "SPoint;", "SPoint;");
	ak_val e = json("[{\"circle\":[1.5,{\"x\":1,\"label\":\"c\",\"tags\":[]}]},\"dot\"]", "[EShape;");
	roundtrip(e, "[EShape;", "[EShape;");
	ak_release(e.p);
	ak_struct *t = ak_struct_new(&pair);
	t->f[0].i = 4;
	t->f[1].p = ak_box_new(AK_K_FLOAT, (ak_val){.f = 2.5});
	ak_arr *ts = ak_arr_new(AK_K_REF, NULL, 1);
	ak_arr_push(&ts, (ak_val){.p = t});
	roundtrip((ak_val){.p = ts}, "[(", "[(");
	ak_release(ts);
	ak_release(p.p);
	CHECK_EQ_INT(ak_obj_live, live);
}

TEST(what_isnt_data) {
	// A closure's field: no bytes.
	ak_struct *h = ak_struct_new(&handler);
	ak_buf b = {0};
	CHECK(!ak_consts_encode(&b, (ak_val){.p = h}, "SHandler;", &types));
	ak_release(h);
	// A value that isn't what its descriptor says: refused, not misread.
	ak_str *s = ak_str_c("x");
	ak_buf_reset(&b);
	CHECK(!ak_consts_encode(&b, (ak_val){.p = s}, "[i", &types));
	ak_buf_reset(&b);
	CHECK(!ak_consts_encode(&b, (ak_val){.p = s}, "SPoint;", &types));
	ak_release(s);
	ak_buf_free(&b);
	// A shape the program doesn't have.
	uint8_t bytes[] = {0, 0};
	ak_val v;
	CHECK(!ak_consts_decode(bytes, sizeof bytes, "ENope;", &types, &v));
}

T_MAIN()
