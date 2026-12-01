// consts.h: a value made at build time (rfcs/0018), written as bytes and
// read back as the value. The compiler runs a file's lets whose
// initializers are pure on the VM runner, which writes each value by its
// type's descriptor (json.h's, and T<name>; for a tuple by its shape's
// name); the program it builds reads them back as it starts (const.load)
// instead of computing them.
//
// The bytes follow the descriptor: an int, a sized integer, a char, a
// payloadless enum's case and a float are 8 bytes, little-endian (a
// float's bits); a bool one; a string and bytes a u32 length and the
// bytes; an optional a byte (0 none, 1 some) and its value; an array, a
// set, a map a u32 count and the elements (a map's key then value); a
// struct and a tuple their fields, by the shape's field descriptors; an
// enum with payloads (and std/json's Value) a u16 case and its payload.
// What a descriptor can't say (a closure, a native object, an error) has
// no bytes: the value isn't data, and is made as the program starts.
#ifndef AK_RT_CONSTS_H
#define AK_RT_CONSTS_H

#include "rt/json.h"

// ak_consts_encode writes v (of descriptor d's type, borrowed) onto out:
// false when part of it isn't data (out then holds what was written
// before it, to be dropped).
bool ak_consts_encode(ak_buf *out, ak_val v, const char *d, const ak_json_types *t);

// ak_consts_decode reads a value of descriptor d's type from the n bytes
// at p: true with it (owned) in *out when the bytes are one whole value
// of that type, false (nothing made) otherwise.
bool ak_consts_decode(const uint8_t *p, size_t n, const char *d, const ak_json_types *t, ak_val *out);

#endif
