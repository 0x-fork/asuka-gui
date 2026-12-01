// The VM's builtin for values made at build time (rfcs/0018): const.load
// reads one back, by its type's descriptor, as the program starts
// (rt/consts.h); lang/ir freezes it into the let's global.
#include "vm/vm_int.h"
#include "rt/consts.h"

static int hexval(char c) {
	if (c >= '0' && c <= '9') return c - '0';
	if (c >= 'a' && c <= 'f') return c - 'a' + 10;
	return -1;
}

// const.load(hex, desc): the value whose bytes hex spells (two lowercase
// digits a byte), of desc's type. The compiler wrote both from what the
// runner made, so a value that doesn't read back is the compiler's bug.
static ak_val load(ak_val *args, uint32_t n) {
	AK_UNUSED(n);
	ak_str *hex = args[0].p, *desc = args[1].p;
	size_t len = hex->len / 2;
	uint8_t few[256];
	uint8_t *bytes = len <= sizeof few ? few : ak_alloc(len);
	bool ok = hex->len % 2 == 0;
	for (size_t i = 0; ok && i < len; i++) {
		int hi = hexval(hex->data[2 * i]), lo = hexval(hex->data[2 * i + 1]);
		ok = hi >= 0 && lo >= 0;
		bytes[i] = (uint8_t)(hi << 4 | lo);
	}
	ak_json_types t;
	ak_vm_json_types(&t);
	ak_val v = {0};
	ok = ok && ak_consts_decode(bytes, len, desc->data, &t, &v);
	if (bytes != few) ak_free(bytes);
	if (!ok) ak_throw_msg("a value made at build time (%s) doesn't read back as its type", desc->data);
	return v;
}

void ak_vm_consts_init(void) { ak_builtin_register("const.load", load); }
