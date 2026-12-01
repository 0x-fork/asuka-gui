// consts.c: asuka-run -consts, which computes a file's lets at build time
// (rfcs/0018). The compiler lowers a module whose init makes only those
// lets, each in a handler, then calls const.dump with its value (or
// const.fail with what it threw); what isn't pure was replaced by
// const.trap, which stops that let. Each writes a line of JSON to stdout
// as it's done, so a run stopped past its time keeps what it finished:
//
//   {"i":0,"v":"0a00..."}           the value's bytes (rt/consts.h), hex
//   {"i":1,"data":false}            not data (a closure inside): made at run time
//   {"i":2,"error":"…","trace":"…"} it threw: the message, where (a line a frame)
//   {"i":3,"error":"…","panic":true,"trace":"…"}  it panicked (regex.must's bad pattern)
//   {"i":4,"impure":true}           it reached what isn't pure
#include "testing.h"
#include "abi/trace.h"
#include "rt/consts.h"
#include "vm/vm.h"

#include <stdio.h>
#include <string.h>

// trapped: the let running reached what isn't pure. panicked: it
// panicked, with this message, here. Both stop it as a cancellation does,
// which no catch in it takes.
static bool trapped;
static ak_str *panicked;
static char panic_trace[4096];

static void put_json_str(const char *s, size_t n) {
	ak_str *str = ak_str_new(s, n);
	ak_str *j = ak_json_encode((ak_val){.p = str}, "s", NULL, 0);
	fwrite(j->data, 1, j->len, stdout);
	ak_release(j);
	ak_release(str);
}

// const.dump(value, desc, i): let i's value.
static ak_val dump(ak_val *args, uint32_t n) {
	AK_UNUSED(n);
	ak_str *desc = args[1].p;
	int64_t i = args[2].i;
	if (trapped) {
		// It reached what isn't pure, and a catch in it took that: what it
		// made isn't what the program would.
		trapped = false;
		printf("{\"i\":%lld,\"impure\":true}\n", (long long)i);
		fflush(stdout);
		return (ak_val){0};
	}
	ak_json_types t;
	ak_runner_types(&t);
	ak_buf b = {0};
	if (!ak_consts_encode(&b, args[0], desc->data, &t)) {
		printf("{\"i\":%lld,\"data\":false}\n", (long long)i);
	} else {
		static const char digits[] = "0123456789abcdef";
		printf("{\"i\":%lld,\"v\":\"", (long long)i);
		for (size_t k = 0; k < b.len; k++) {
			putchar(digits[b.data[k] >> 4]);
			putchar(digits[b.data[k] & 15]);
		}
		printf("\"}\n");
	}
	ak_buf_free(&b);
	fflush(stdout);
	return (ak_val){0};
}

// const.fail(error, i): let i threw error, or reached what isn't pure.
static ak_val fail(ak_val *args, uint32_t n) {
	AK_UNUSED(n);
	int64_t i = args[1].i;
	if (trapped) {
		trapped = false;
		printf("{\"i\":%lld,\"impure\":true}\n", (long long)i);
	} else if (panicked) {
		printf("{\"i\":%lld,\"error\":", (long long)i);
		put_json_str(panicked->data, panicked->len);
		printf(",\"panic\":true,\"trace\":");
		put_json_str(panic_trace, strlen(panic_trace));
		printf("}\n");
		ak_release(panicked);
		panicked = NULL;
	} else {
		ak_str *msg = ak_error_message(args[0].p);
		const char *c, *vm;
		ak_trace_of(args[0].p, &c, &vm);
		printf("{\"i\":%lld,\"error\":", (long long)i);
		put_json_str(msg->data, msg->len);
		printf(",\"trace\":");
		ak_buf tr = {0};
		ak_buf_put(&tr, c, strlen(c));
		ak_buf_put(&tr, vm, strlen(vm));
		put_json_str((const char *)tr.data, tr.len);
		ak_buf_free(&tr);
		printf("}\n");
	}
	ak_trace_forget();
	fflush(stdout);
	return (ak_val){0};
}

// const.trap(): what a let made at build time reaches that isn't pure (a
// builtin that isn't, a file's var or state): it stops there, and the
// let is made as the program starts.
static ak_val trap(ak_val *args, uint32_t n) {
	AK_UNUSED(args);
	AK_UNUSED(n);
	trapped = true;
	ak_throw_cancel();
	return (ak_val){0};
}

// const.panic(message): panic, which would end the program as it started,
// ends the let instead, said as its error.
static ak_val const_panic(ak_val *args, uint32_t n) {
	AK_UNUSED(n);
	if (!panicked) {
		panicked = ak_retain(args[0].p);
		ak_vm_traceback(panic_trace, sizeof panic_trace);
	}
	ak_throw_cancel();
	return (ak_val){0};
}

void ak_consts_builtins_init(void) {
	ak_builtin_register("const.dump", dump);
	ak_builtin_register("const.fail", fail);
	ak_builtin_register("const.trap", trap);
	ak_builtin_register("const.panic", const_panic);
	ak_trace_start();
}
